// Package api is the transport layer between HTTP requests and the quiz
// domain: it decodes request bodies, runs them through internal/quiz and turns
// domain errors into HTTP errors (US-11).
//
// It depends only on the standard library, internal/quiz and
// internal/session, so it can be tested without AWS. Handler is a plain
// http.Handler over a session.Service; cmd/api runs it in Lambda with the
// DynamoDB store.
package api

import (
	"errors"
	"net/http"

	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
)

// Error codes the client can rely on. The frontend picks its friendly text
// by Code, so a code must never change meaning once released.
const (
	CodeInvalidRequest     = "invalid_request"
	CodeInvalidOption      = "invalid_option"
	CodeUnknownLanguage    = "unknown_language"
	CodeNotCurrentQuestion = "not_current_question"
	CodeAnswerConflict     = "answer_conflict"
	CodeNotAnswered        = "not_answered"
	CodeQuizFinished       = "quiz_finished"
	CodeQuizNotFinished    = "quiz_not_finished"
	CodeResultUnavailable  = "result_unavailable"
	CodeSessionNotFound    = "session_not_found"
	CodeNotFound           = "not_found"
	CodeInternal           = "internal_error"
)

// Error is an error the client is told about. Status is the HTTP status;
// Code and Message are the JSON body. Message is a short, fixed sentence: it
// never echoes the client's input or internal error text, so it is safe to
// show and to log.
type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
	// cause is the underlying error, for server logs only.
	cause error
}

func (e *Error) Error() string {
	if e.cause != nil {
		return e.Code + ": " + e.cause.Error()
	}
	return e.Code + ": " + e.Message
}

// Unwrap returns the underlying error, so errors.Is still finds domain errors.
func (e *Error) Unwrap() error { return e.cause }

// ErrorBody is the JSON body of every error response:
// {"error":{"code":"...","message":"..."}}.
type ErrorBody struct {
	Error *Error `json:"error"`
}

// rejection maps one domain error to what the client is told.
type rejection struct {
	err     error
	status  int
	code    string
	message string
}

// rejections lists every domain error of package quiz, and the session errors
// a client can cause. A rejected request leaves the session unchanged, so
// every one of them is a 4xx: the client can fix its request (or reload the
// session state) and retry, or start a new quiz.
//
// An answer to a question other than the current one is a 409, not a 400:
// the request is well formed, but the client's view of the session is out of
// date (for example a second tab). An identical repeat of an earlier answer
// is not an error at all (US-12, session.Service.Answer); a different answer
// to an answered question is 409 answer_conflict.
var rejections = []rejection{
	{quiz.ErrInvalidOption, http.StatusBadRequest, CodeInvalidOption,
		"That answer is not one of the options for this question."},
	// A start in a language the quiz is not in (US-20). No session is
	// created; the client starts again in one of quiz.Languages.
	{quiz.ErrUnknownLanguage, http.StatusBadRequest, CodeUnknownLanguage,
		"That language is not available. Choose English (en) or Slovenian (sl)."},
	{quiz.ErrNotCurrentQuestion, http.StatusConflict, CodeNotCurrentQuestion,
		"That question is not the current one. Reload to see where you are."},
	// The question was already answered with something else (US-12): the
	// first answer stands. The client reloads the session state to see it.
	{quiz.ErrAnswerConflict, http.StatusConflict, CodeAnswerConflict,
		"That question was already answered differently. Reload to see where you are."},
	// Going back or changing an answer (US-18) to a question that has no
	// answer: still to be asked, off the path, or dropped by another change.
	// The client's view is out of date, as with not_current_question.
	{quiz.ErrNotAnswered, http.StatusConflict, CodeNotAnswered,
		"That question has no answer to change. Reload to see where you are."},
	{quiz.ErrFinished, http.StatusConflict, CodeQuizFinished,
		"This quiz is already finished."},
	{quiz.ErrNotFinished, http.StatusConflict, CodeQuizNotFinished,
		"This quiz is not finished yet. Answer the remaining questions first."},
	// The session's scoring rules are no longer computed (US-13). Scoring it
	// with today's rules would silently change a result the user has seen,
	// so the result is gone for good: 410, not a retryable error.
	{quiz.ErrUnsupportedScoringVersion, http.StatusGone, CodeResultUnavailable,
		"This result was calculated with rules that are no longer available. Please take the quiz again."},
	// Unknown, malformed and expired session IDs look the same (US-04): the
	// client starts a new quiz with a short notice, whichever it was.
	{session.ErrNotFound, http.StatusNotFound, CodeSessionNotFound,
		"This quiz session has expired or does not exist. Please start a new quiz."},
}

// ErrorFor turns err into what the client is told. A known domain error (even
// wrapped) becomes its 4xx; an *Error is returned as is; anything else is a
// 500 with a generic message, so internal details never reach the client.
// ErrorFor(nil) is nil.
func ErrorFor(err error) *Error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	for _, r := range rejections {
		if errors.Is(err, r.err) {
			return &Error{Status: r.status, Code: r.code, Message: r.message, cause: err}
		}
	}
	return &Error{
		Status:  http.StatusInternalServerError,
		Code:    CodeInternal,
		Message: "Something went wrong on our side. Please try again.",
		cause:   err,
	}
}

// invalidRequest is a 400 for a body that cannot be read: a start, an answer
// or a change. Its message names none of them, so it fits all three.
func invalidRequest(cause error) *Error {
	return &Error{
		Status:  http.StatusBadRequest,
		Code:    CodeInvalidRequest,
		Message: "The request body is not valid.",
		cause:   cause,
	}
}
