package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"recoveryquiz/internal/quiz"
)

// MaxAnswerBytes is the largest answer body accepted. A real answer is well
// under 200 bytes; anything bigger is refused before it is parsed.
const MaxAnswerBytes = 1024

// AnswerRequest is the body of POST /sessions/{id}/answers.
type AnswerRequest struct {
	QuestionID string `json:"questionId"`
	Value      string `json:"value"`
}

// answerFields are the only keys an answer body may have.
var answerFields = []string{"questionId", "value"}

// DecodeAnswer reads an answer body strictly. It refuses, with a 400
// invalid_request *Error, a body that is empty, too large, not a single JSON
// object, has a key other than questionId and value (keys are case
// sensitive), lacks one of them, or has one that is not a non-empty string.
//
// It does not check that the question or the value exist: that depends on
// the session, and Run.Submit decides it.
func DecodeAnswer(body []byte) (AnswerRequest, error) {
	fields, err := decodeObject(body)
	if err != nil {
		return AnswerRequest{}, err
	}
	if len(fields) != len(answerFields) {
		return AnswerRequest{}, invalidRequest(fmt.Errorf("body has %d keys, want exactly %v", len(fields), answerFields))
	}
	var out [2]string
	for i, key := range answerFields {
		if out[i], err = stringField(fields, key); err != nil {
			return AnswerRequest{}, err
		}
	}
	return AnswerRequest{QuestionID: out[0], Value: out[1]}, nil
}

// decodeObject reads body as exactly one JSON object of at most
// MaxAnswerBytes, or refuses it with a 400 invalid_request *Error.
func decodeObject(body []byte) (map[string]json.RawMessage, error) {
	if len(body) > MaxAnswerBytes {
		return nil, invalidRequest(fmt.Errorf("body is %d bytes, limit %d", len(body), MaxAnswerBytes))
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	var fields map[string]json.RawMessage
	if err := dec.Decode(&fields); err != nil {
		return nil, invalidRequest(fmt.Errorf("decoding body: %w", err))
	}
	if fields == nil {
		return nil, invalidRequest(errors.New("body is not a JSON object"))
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, invalidRequest(errors.New("data after the JSON object"))
	}
	return fields, nil
}

// stringField returns fields[key], which must be a non-empty JSON string
// (keys are case sensitive), or refuses it with a 400 invalid_request.
func stringField(fields map[string]json.RawMessage, key string) (string, error) {
	raw, ok := fields[key]
	if !ok {
		return "", invalidRequest(fmt.Errorf("missing key %q", key))
	}
	// A JSON null unmarshals into a string without error, so look for a
	// string token explicitly.
	if len(raw) == 0 || raw[0] != '"' {
		return "", invalidRequest(fmt.Errorf("%q is not a string", key))
	}
	var out string
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", invalidRequest(fmt.Errorf("%q: %w", key, err))
	}
	if out == "" {
		return "", invalidRequest(fmt.Errorf("%q is empty", key))
	}
	return out, nil
}

// StartRequest is the body of POST /sessions (US-20): the language the
// session is shown in. The body is optional: no body, or {}, is
// quiz.DefaultLanguage. It is the only thing a start may say; the language
// is never taken from a request header (US-09).
type StartRequest struct {
	Language quiz.Language `json:"language"`
}

// DecodeStart reads a start body. An empty body or {} is the default
// language. Otherwise it is as strict as DecodeAnswer: one JSON object with
// at most the key language, a non-empty string; anything else, personal
// data included, is a 400 invalid_request *Error. A language that is not
// one of quiz.Languages is quiz.ErrUnknownLanguage (400 unknown_language).
func DecodeStart(body []byte) (StartRequest, error) {
	if len(body) == 0 {
		return StartRequest{Language: quiz.DefaultLanguage}, nil
	}
	fields, err := decodeObject(body)
	if err != nil {
		return StartRequest{}, err
	}
	if len(fields) == 0 {
		return StartRequest{Language: quiz.DefaultLanguage}, nil
	}
	if len(fields) != 1 {
		return StartRequest{}, invalidRequest(fmt.Errorf("body has %d keys, want at most [language]", len(fields)))
	}
	code, err := stringField(fields, "language")
	if err != nil {
		return StartRequest{}, err
	}
	l, err := quiz.ParseLanguage(code)
	if err != nil {
		return StartRequest{}, err
	}
	return StartRequest{Language: l}, nil
}

// ChangeRequest is the body of PUT /sessions/{id}/answers/{questionId}
// (US-18): the new value. The question is in the path.
type ChangeRequest struct {
	Value string `json:"value"`
}

// DecodeChange reads a change body as strictly as DecodeAnswer reads an
// answer: exactly one key, value, a non-empty string, nothing else. A
// refusal is a 400 invalid_request *Error.
func DecodeChange(body []byte) (ChangeRequest, error) {
	fields, err := decodeObject(body)
	if err != nil {
		return ChangeRequest{}, err
	}
	if len(fields) != 1 {
		return ChangeRequest{}, invalidRequest(fmt.Errorf("body has %d keys, want exactly [value]", len(fields)))
	}
	v, err := stringField(fields, "value")
	if err != nil {
		return ChangeRequest{}, err
	}
	return ChangeRequest{Value: v}, nil
}

// SubmitAnswer decodes body and submits it to r. On success it returns the
// step the client should see next. On failure it returns an *Error with a 4xx
// status and leaves r unchanged: a body that cannot be decoded never reaches
// the run, and Run.Submit changes nothing when it refuses an answer.
func SubmitAnswer(r *quiz.Run, body []byte) (quiz.Step, *Error) {
	req, err := DecodeAnswer(body)
	if err != nil {
		return quiz.Step{}, ErrorFor(err)
	}
	if err := r.Submit(req.QuestionID, req.Value); err != nil {
		return quiz.Step{}, ErrorFor(err)
	}
	return r.Step(), nil
}
