package api

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"recoveryquiz/internal/session"
)

// Handler serves the quiz API:
//
//	POST /sessions       start an anonymous session → 201 State
//	GET  /sessions/{id}  the session's current step  → 200 State, or 404 session_not_found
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
	h.mux.HandleFunc("/", h.notFound)
	return h
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) startSession(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.Start(r.Context())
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
