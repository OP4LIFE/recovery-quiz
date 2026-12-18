package api

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
)

// answer posts an answer to session id.
func (s *server) answer(t *testing.T, id, questionID, value string) (int, string) {
	t.Helper()
	w := s.do(t, http.MethodPost, "/sessions/"+id+"/answers", answerBody(questionID, value))
	return w.Code, w.Body.String()
}

func TestHandlerAnswer(t *testing.T) {
	s := newServer(t)
	started := state(t, s.do(t, http.MethodPost, "/sessions", ""))
	q := started.Question

	w := s.do(t, http.MethodPost, "/sessions/"+started.SessionID+"/answers", answerBody(q.ID, q.Options[0].Value))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	got := state(t, w)
	want := quiz.NewRun(quiz.DefaultBank())
	if err := want.Submit(q.ID, q.Options[0].Value); err != nil {
		t.Fatal(err)
	}
	if got.SessionID != started.SessionID || !reflect.DeepEqual(got.Step, want.Step()) {
		t.Errorf("POST answers = %+v, want %+v", got, want.Step())
	}
	// GET agrees with what POST returned.
	if again := state(t, s.do(t, http.MethodGet, "/sessions/"+started.SessionID, "")); !reflect.DeepEqual(again, got) {
		t.Errorf("GET after POST = %+v, want %+v", again, got)
	}
	if s.logs.Len() != 0 {
		t.Errorf("logged: %s", s.logs.String())
	}
}

// Bodies are checked before the session is looked up, and are read only up
// to the limit.
func TestHandlerAnswerBody(t *testing.T) {
	s := newServer(t)
	id := state(t, s.do(t, http.MethodPost, "/sessions", "")).SessionID
	stored, _ := s.store.Get(context.Background(), id)
	for name, body := range map[string]string{
		"empty":      "",
		"not json":   "questionId=sleep_hours",
		"extra key":  `{"questionId":"sleep_hours","value":"7_8","points":9}`,
		"oversized":  `{"questionId":"sleep_hours","value":"` + strings.Repeat("x", 4*MaxAnswerBytes) + `"}`,
		"two values": `{"questionId":"sleep_hours","value":"7_8"}{}`,
	} {
		w := s.do(t, http.MethodPost, "/sessions/"+id+"/answers", body)
		if w.Code != http.StatusBadRequest || errorCode(t, w) != CodeInvalidRequest {
			t.Errorf("%s: %d %s, want 400 %s", name, w.Code, w.Body, CodeInvalidRequest)
		}
	}
	if after, _ := s.store.Get(context.Background(), id); !reflect.DeepEqual(after, stored) {
		t.Errorf("a refused body changed the session")
	}
}

// finish answers every question of session id over HTTP with the first
// option and returns the run it should match.
func (s *server) finish(t *testing.T, id string) *quiz.Run {
	t.Helper()
	run := quiz.NewRun(quiz.DefaultBank())
	for !run.Done() {
		q, _ := run.Current()
		if code, body := s.answer(t, id, q.ID, q.Options[0].Value); code != http.StatusOK {
			t.Fatalf("answering %s: %d %s", q.ID, code, body)
		}
		if err := run.Submit(q.ID, q.Options[0].Value); err != nil {
			t.Fatal(err)
		}
	}
	return run
}

func TestHandlerResult(t *testing.T) {
	s := newServer(t)
	id := state(t, s.do(t, http.MethodPost, "/sessions", "")).SessionID

	w := s.do(t, http.MethodGet, "/sessions/"+id+"/result", "")
	if w.Code != http.StatusConflict || errorCode(t, w) != CodeQuizNotFinished {
		t.Fatalf("result before the end: %d %s", w.Code, w.Body)
	}

	run := s.finish(t, id)
	want, err := run.Result(quiz.ScoringVersion)
	if err != nil {
		t.Fatal(err)
	}
	w = s.do(t, http.MethodGet, "/sessions/"+id+"/result", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	raw := w.Body.Bytes()
	var got quiz.Result
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("result = %+v, want %+v", got, want)
	}

	// The documented shape (docs/mvp-plan.md): the frontend relies on it.
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range top {
		keys = append(keys, k)
	}
	if want := []string{"total", "label", "areas", "suggestions", "scoringVersion"}; !sameKeys(keys, want) {
		t.Errorf("result keys %v, want %v", keys, want)
	}

	// Asking again recomputes the same thing and changes nothing.
	stored, _ := s.store.Get(context.Background(), id)
	if again := s.do(t, http.MethodGet, "/sessions/"+id+"/result", ""); again.Body.String() != string(raw) {
		t.Errorf("second GET result differs:\n%s\n%s", again.Body, raw)
	}
	if after, _ := s.store.Get(context.Background(), id); !reflect.DeepEqual(after, stored) {
		t.Errorf("GET result changed the session")
	}
}

// GET /result passes the session's stored scoring version (US-13): a
// version this build does not compute is 410, never scored with v1.
func TestHandlerResultOldScoringVersion(t *testing.T) {
	s := newServer(t)
	run := quiz.NewRun(quiz.DefaultBank())
	for !run.Done() {
		q, _ := run.Current()
		_ = run.Submit(q.ID, q.Options[0].Value)
	}
	id, _ := session.NewID()
	err := s.store.Create(context.Background(), session.Session{
		ID: id, Answers: run.Answers(), ScoringVersion: "v0", Version: 1, ExpiresAt: s.now.Add(session.TTL),
	})
	if err != nil {
		t.Fatal(err)
	}
	w := s.do(t, http.MethodGet, "/sessions/"+id+"/result", "")
	if w.Code != http.StatusGone || errorCode(t, w) != CodeResultUnavailable {
		t.Errorf("v0 result: %d %s, want 410 %s", w.Code, w.Body, CodeResultUnavailable)
	}
}
