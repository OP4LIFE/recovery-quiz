package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"

	"recoveryquiz/internal/session"
)

// Handler serves the quiz API:
//
//	POST /sessions                start an anonymous session → 201 State
//	                              (optional body {"language":"sl"}, US-20)
//	GET  /sessions/{id}           the session's current step  → 200 State
//	POST /sessions/{id}/answers   answer the current question → 200 State (the next step)
//	GET  /sessions/{id}/answers/{questionId}  an answered question again → 200 State (US-18)
//	PUT  /sessions/{id}/answers/{questionId}  change that answer → 200 State (the step after it)
//	GET  /sessions/{id}/result    the finished quiz's result  → 200 quiz.Result
//
// An unknown, malformed or expired session is 404 session_not_found on every
// route that takes an ID.
//
// POST /answers is idempotent per question (US-12): sending an answer that
// is already stored returns the response the first request got, without
// storing anything; a different answer to an answered question is 409
// answer_conflict. Concurrent requests are serialised by a conditional
// write in storage, so the quiz never moves twice.
//
// Changing an answer is its own request (US-18): PUT with {"value":"..."}.
// It drops answers to questions that no longer apply and returns the step
// after the changed question. The same change twice gets the same response;
// a question without an answer is 409 not_answered.
//
// A session is shown in the language chosen at its start (US-20): every
// State and result after it is in that language. The language is only ever
// taken from the start's body, never from a request header (US-09).
//
// Every response is JSON and marked Cache-Control: no-store, so a refresh
// always asks the server for the current state (US-04). Any other path or
// method is a 404 not_found with the usual error body.
type Handler struct {
	svc *session.Service
	log *slog.Logger
	mux *http.ServeMux
}

// NewHandler returns the API over svc. Internal errors are logged to log
// (slog.Default() if nil); clients only ever see a generic message.
func NewHandler(svc *session.Service, log *slog.Logger) *Handler {
	if log == nil {
		log = slog.Default()
	}
	h := &Handler{svc: svc, log: log, mux: http.NewServeMux()}
	h.mux.HandleFunc("POST /sessions", h.startSession)
	h.mux.HandleFunc("GET /sessions/{id}", h.getSession)
	h.mux.HandleFunc("POST /sessions/{id}/answers", h.postAnswer)
	h.mux.HandleFunc("GET /sessions/{id}/answers/{questionId}", h.getAnswer)
	h.mux.HandleFunc("PUT /sessions/{id}/answers/{questionId}", h.putAnswer)
	h.mux.HandleFunc("GET /sessions/{id}/result", h.getResult)
	h.mux.HandleFunc("/", h.notFound)
	return h
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) startSession(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, MaxAnswerBytes+1))
	if err != nil {
		h.fail(w, r, invalidRequest(err))
		return
	}
	req, err := DecodeStart(body)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	st, err := h.svc.Start(r.Context(), req.Language)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.write(w, http.StatusCreated, st)
}

func (h *Handler) getSession(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.State(r.Context(), r.PathValue("id"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.write(w, http.StatusOK, st)
}

func (h *Handler) postAnswer(w http.ResponseWriter, r *http.Request) {
	// Read one byte past the limit, so DecodeAnswer sees an oversized body
	// as too large without the whole of it ever being read.
	body, err := io.ReadAll(io.LimitReader(r.Body, MaxAnswerBytes+1))
	if err != nil {
		h.fail(w, r, invalidRequest(err))
		return
	}
	req, err := DecodeAnswer(body)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	st, err := h.svc.Answer(r.Context(), r.PathValue("id"), req.QuestionID, req.Value)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.write(w, http.StatusOK, st)
}

func (h *Handler) getAnswer(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.Review(r.Context(), r.PathValue("id"), r.PathValue("questionId"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.write(w, http.StatusOK, st)
}

func (h *Handler) putAnswer(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, MaxAnswerBytes+1))
	if err != nil {
		h.fail(w, r, invalidRequest(err))
		return
	}
	req, err := DecodeChange(body)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	st, err := h.svc.Change(r.Context(), r.PathValue("id"), r.PathValue("questionId"), req.Value)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.write(w, http.StatusOK, st)
}

func (h *Handler) getResult(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.Result(r.Context(), r.PathValue("id"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.write(w, http.StatusOK, res)
}

func (h *Handler) notFound(w http.ResponseWriter, r *http.Request) {
	h.fail(w, r, &Error{
		Status:  http.StatusNotFound,
		Code:    CodeNotFound,
		Message: "There is nothing at this address.",
	})
}

// fail writes err as an error response. 5xx errors are logged with their
// cause; the client gets only the code and the fixed message.
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	e := ErrorFor(err)
	if e.Status >= 500 {
		h.log.ErrorContext(r.Context(), "request failed",
			"method", r.Method, "route", r.Pattern, "status", e.Status, "error", e.Error())
	}
	h.write(w, e.Status, ErrorBody{Error: e})
}

func (h *Handler) write(w http.ResponseWriter, status int, body any) {
	raw, err := json.Marshal(body)
	if err != nil {
		// Only our own types are written, so this is a programming error.
		h.log.Error("encoding response", "error", err)
		status = http.StatusInternalServerError
		raw = []byte(`{"error":{"code":"` + CodeInternal + `","message":"Something went wrong on our side. Please try again."}}`)
	}
	hd := w.Header()
	hd.Set("Content-Type", "application/json; charset=utf-8")
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	w.Write(raw)
}
