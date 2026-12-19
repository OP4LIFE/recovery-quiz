package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
)

// server is a Handler over a memory store, with a clock the test moves and a
// buffer for the logs.
type server struct {
	h     *Handler
	svc   *session.Service
	store *session.MemoryStore
	now   time.Time
	logs  bytes.Buffer
}

func newServer(t *testing.T) *server {
	t.Helper()
	s := &server{store: session.NewMemoryStore(), now: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)}
	s.svc = session.NewService(s.store, quiz.DefaultBank())
	s.svc.Now = func() time.Time { return s.now }
	s.h = NewHandler(s.svc, slog.New(slog.NewTextHandler(&s.logs, nil)))
	return s
}

// do sends a request and returns the response, checking the headers every
// response must have.
func (s *server) do(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	for name, want := range map[string]string{
		"Content-Type":           "application/json; charset=utf-8",
		"Cache-Control":          "no-store",
		"X-Content-Type-Options": "nosniff",
	} {
		if got := w.Header().Get(name); got != want {
			t.Errorf("%s %s: %s = %q, want %q", method, path, name, got, want)
		}
	}
	return w
}

// state decodes a success body strictly: no fields beyond State's.
func state(t *testing.T, w *httptest.ResponseRecorder) session.State {
	t.Helper()
	dec := json.NewDecoder(w.Body)
	dec.DisallowUnknownFields()
	var st session.State
	if err := dec.Decode(&st); err != nil {
		t.Fatalf("decoding state: %v", err)
	}
	return st
}

// errorCode decodes an error body and returns its code, checking its shape.
func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var body map[string]map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("error body %q: %v", w.Body, err)
	}
	if len(body) != 1 || len(body["error"]) != 2 || body["error"]["message"] == "" {
		t.Fatalf("error body = %s, want {\"error\":{\"code\",\"message\"}}", w.Body)
	}
	return body["error"]["code"]
}

func TestHandlerStart(t *testing.T) {
	s := newServer(t)
	w := s.do(t, http.MethodPost, "/sessions", "")
	if w.Code != http.StatusCreated {
		t.Fatalf("status %d, want 201: %s", w.Code, w.Body)
	}
	st := state(t, w)
	if !session.ValidID(st.SessionID) {
		t.Errorf("sessionId %q", st.SessionID)
	}
	if want := quiz.NewRun(quiz.DefaultBank()).Step(); !reflect.DeepEqual(st.Step, want) {
		t.Errorf("step = %+v, want %+v", st.Step, want)
	}
	if st.Language != quiz.English {
		t.Errorf("language = %q, want en without a body", st.Language)
	}
	// The language is the only thing a start may say (US-20): no personal
	// data is accepted, and nothing is stored for a refused body.
	w = s.do(t, http.MethodPost, "/sessions", `{"name":"Ana","email":"a@example.com"}`)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), CodeInvalidRequest) {
		t.Fatalf("with personal data: %d %s, want 400 invalid_request", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "Ana") || s.store.Len() != 1 {
		t.Errorf("body leaked into a session: %s", w.Body)
	}
}

func TestHandlerStartJSONShape(t *testing.T) {
	s := newServer(t)
	w := s.do(t, http.MethodPost, "/sessions", "")
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range raw {
		keys = append(keys, k)
	}
	if want := []string{"done", "language", "progress", "question", "sessionId"}; !sameKeys(keys, want) {
		t.Errorf("keys %v, want %v", keys, want)
	}
}

func sameKeys(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	set := make(map[string]bool)
	for _, k := range got {
		set[k] = true
	}
	for _, k := range want {
		if !set[k] {
			return false
		}
	}
	return true
}

func TestHandlerGet(t *testing.T) {
	s := newServer(t)
	started := state(t, s.do(t, http.MethodPost, "/sessions", ""))
	w := s.do(t, http.MethodGet, "/sessions/"+started.SessionID, "")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if got := state(t, w); !reflect.DeepEqual(got, started) {
		t.Errorf("GET = %+v, want what POST returned %+v", got, started)
	}
	// Reading is safe: it changes nothing.
	stored, _ := s.store.Get(context.Background(), started.SessionID)
	s.do(t, http.MethodGet, "/sessions/"+started.SessionID, "")
	if again, _ := s.store.Get(context.Background(), started.SessionID); !reflect.DeepEqual(again, stored) {
		t.Errorf("GET changed the session: %+v → %+v", stored, again)
	}
}

func TestHandlerRoutes(t *testing.T) {
	s := newServer(t)
	id := state(t, s.do(t, http.MethodPost, "/sessions", "")).SessionID
	tests := []struct {
		method, path string
		status       int
		code         string
	}{
		{http.MethodGet, "/sessions/3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d", 404, CodeSessionNotFound},
		{http.MethodGet, "/sessions/" + strings.ToUpper(id), 404, CodeSessionNotFound},
		{http.MethodGet, "/sessions/not-an-id", 404, CodeSessionNotFound},
		{http.MethodGet, "/sessions/%00", 404, CodeSessionNotFound},
		{http.MethodGet, "/sessions/" + id + "/", 404, CodeNotFound},
		{http.MethodGet, "/sessions/" + id + "/x", 404, CodeNotFound},
		{http.MethodGet, "/sessions", 404, CodeNotFound},
		{http.MethodGet, "/sessions/", 404, CodeNotFound},
		{http.MethodGet, "/", 404, CodeNotFound},
		{http.MethodGet, "/session/" + id, 404, CodeNotFound},
		{http.MethodPut, "/sessions/" + id, 404, CodeNotFound},
		{http.MethodDelete, "/sessions/" + id, 404, CodeNotFound},
		{http.MethodPost, "/sessions/" + id, 404, CodeNotFound},
		{http.MethodPut, "/sessions", 404, CodeNotFound},
		{http.MethodGet, "/sessions/" + id + "/answers", 404, CodeNotFound},
		{http.MethodPut, "/sessions/" + id + "/answers", 404, CodeNotFound},
		{http.MethodPost, "/sessions/" + id + "/answers/", 404, CodeNotFound},
		{http.MethodPost, "/sessions/" + id + "/result", 404, CodeNotFound},
		{http.MethodGet, "/sessions/" + id + "/results", 404, CodeNotFound},
		{http.MethodGet, "/sessions/3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d/result", 404, CodeSessionNotFound},
		{http.MethodGet, "/sessions/not-an-id/result", 404, CodeSessionNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			w := s.do(t, tt.method, tt.path, "")
			if w.Code != tt.status {
				t.Fatalf("status %d, want %d: %s", w.Code, tt.status, w.Body)
			}
			if got := errorCode(t, w); got != tt.code {
				t.Errorf("code %q, want %q", got, tt.code)
			}
		})
	}
	if s.store.Len() != 1 {
		t.Errorf("%d sessions stored, want 1: only POST /sessions creates one", s.store.Len())
	}
	if s.logs.Len() != 0 {
		t.Errorf("client errors were logged: %s", s.logs.String())
	}
}

// failingStore fails every call with err.
type failingStore struct{ err error }

func (f failingStore) Create(context.Context, session.Session) error { return f.err }
func (f failingStore) Get(context.Context, string) (session.Session, error) {
	return session.Session{}, f.err
}
func (f failingStore) Update(context.Context, string, int64, []quiz.Answer) error { return f.err }

// A storage failure is a 500 with a generic body; the cause goes to the logs
// only. It must never be a 404, or the client would throw away a session
// that still exists.
func TestHandlerStorageFailure(t *testing.T) {
	secret := "arn:aws:dynamodb:eu-central-1:123456789012:table/sessions throttled"
	s := newServer(t)
	s.svc.Store = failingStore{errors.New(secret)}
	id := "3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d"
	for _, req := range []struct{ method, path, body string }{
		{http.MethodPost, "/sessions", ""},
		{http.MethodGet, "/sessions/" + id, ""},
		{http.MethodPost, "/sessions/" + id + "/answers", answerBody("sleep_hours", "7_8")},
		{http.MethodGet, "/sessions/" + id + "/result", ""},
	} {
		s.logs.Reset()
		w := s.do(t, req.method, req.path, req.body)
		if w.Code != http.StatusInternalServerError {
			t.Errorf("%s %s: status %d, want 500", req.method, req.path, w.Code)
		}
		if got := errorCode(t, w); got != CodeInternal {
			t.Errorf("%s %s: code %q", req.method, req.path, got)
		}
		if strings.Contains(w.Body.String(), "arn:") {
			t.Errorf("%s %s: body leaks the cause: %s", req.method, req.path, w.Body)
		}
		if !strings.Contains(s.logs.String(), "throttled") {
			t.Errorf("%s %s: cause not logged: %q", req.method, req.path, s.logs.String())
		}
	}
}

// Stored answers the bank refuses are our fault, not the client's: a 500,
// not the 400 or 409 the same quiz error gets on a live answer.
func TestHandlerCorruptSession(t *testing.T) {
	s := newServer(t)
	id := "3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d"
	err := s.store.Create(context.Background(), session.Session{
		ID: id, Version: 1, ExpiresAt: s.now.Add(time.Hour), ScoringVersion: quiz.ScoringVersion,
		Answers: []quiz.Answer{{QuestionID: "sleep_hours", Value: "not_an_option"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	w := s.do(t, http.MethodGet, "/sessions/"+id, "")
	if w.Code != http.StatusInternalServerError || errorCode(t, w) != CodeInternal {
		t.Errorf("status %d %s, want 500 %s", w.Code, w.Body, CodeInternal)
	}
	assertLoggedWithoutID(t, s, id)
}

// A session with a language this build does not know is a 500 too, and its
// cause is logged without the session ID either.
func TestHandlerUnknownStoredLanguage(t *testing.T) {
	s := newServer(t)
	id := "5a2e8c1d-4b3f-4e6a-8d7c-9f0e1a2b3c4d"
	err := s.store.Create(context.Background(), session.Session{
		ID: id, Version: 1, ExpiresAt: s.now.Add(time.Hour), ScoringVersion: quiz.ScoringVersion, Language: "xx",
	})
	if err != nil {
		t.Fatal(err)
	}
	w := s.do(t, http.MethodGet, "/sessions/"+id, "")
	if w.Code != http.StatusInternalServerError {
		t.Errorf("status %d %s, want 500", w.Code, w.Body)
	}
	assertLoggedWithoutID(t, s, id)
}

// assertLoggedWithoutID checks a 5xx was logged with its cause, and that the
// session ID, the only key to a session, is nowhere in the logs (README:
// "5xx causes, never session IDs").
func assertLoggedWithoutID(t *testing.T, s *server, id string) {
	t.Helper()
	logs := s.logs.String()
	if !strings.Contains(logs, "request failed") {
		t.Errorf("the 500 was not logged: %q", logs)
	}
	if strings.Contains(logs, id) || strings.Contains(logs, id[:8]) {
		t.Errorf("the logs contain the session ID: %s", logs)
	}
}

// The session ID is the only key to a session, so it stays out of the logs.
func TestHandlerLogsNoSessionID(t *testing.T) {
	s := newServer(t)
	id := "3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d"
	s.svc.Store = failingStore{errors.New("boom")}
	s.do(t, http.MethodGet, "/sessions/"+id, "")
	s.do(t, http.MethodPost, "/sessions/"+id+"/answers", answerBody("sleep_hours", "7_8"))
	s.do(t, http.MethodGet, "/sessions/"+id+"/result", "")
	if strings.Contains(s.logs.String(), id) {
		t.Errorf("log contains the session ID: %s", s.logs.String())
	}
}

// TestHandlerLogsNoClientDetails: a failed request's log line holds no IP
// address, user agent or other detail about the client (US-09).
func TestHandlerLogsNoClientDetails(t *testing.T) {
	s := newServer(t)
	s.svc.Store = failingStore{errors.New("boom")}
	for _, path := range []string{"/sessions", "/sessions/3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d"} {
		method := http.MethodGet
		if path == "/sessions" {
			method = http.MethodPost
		}
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = "198.51.100.23:51234"
		r.Header.Set("X-Forwarded-For", "203.0.113.77")
		r.Header.Set("User-Agent", "US09-Browser/1.0")
		r.Header.Set("Referer", "https://referrer.example/us09")
		w := httptest.NewRecorder()
		s.h.ServeHTTP(w, r)
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("%s %s = %d, want 500", method, path, w.Code)
		}
	}
	logs := s.logs.String()
	if !strings.Contains(logs, "request failed") {
		t.Fatalf("nothing was logged: %q", logs)
	}
	for _, detail := range []string{"198.51.100.23", "203.0.113.77", "US09-Browser", "referrer.example"} {
		if strings.Contains(logs, detail) {
			t.Errorf("log contains %q: %s", detail, logs)
		}
	}
}
