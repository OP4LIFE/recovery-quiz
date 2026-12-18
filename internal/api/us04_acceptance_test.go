package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
)

// Acceptance tests for US-04: "Survive a page refresh" (docs/user-stories.md).
// One test per acceptance criterion, over HTTP against Handler with the real
// question bank.
//
// Every criterion also needs the frontend (M5): keeping the ID in
// localStorage, calling GET /sessions/{id} on load, and showing the notice.
// These tests pin the server side the frontend relies on: the session ID is
// all the client must keep, GET returns the current question (or done) at
// every point of every path, and an unknown, malformed or expired ID is a 404
// session_not_found after which POST /sessions starts cleanly.
//
// Sessions part-way through are written to the store directly, as POST
// /answers (US-12) stores them, so every point of every path is reached
// without posting each answer.

// seed stores a live session with answers and returns its ID.
func (s *server) seed(t *testing.T, answers []quiz.Answer) string {
	t.Helper()
	id, err := session.NewID()
	if err != nil {
		t.Fatal(err)
	}
	err = s.store.Create(context.Background(), session.Session{
		ID: id, Answers: answers, ScoringVersion: quiz.ScoringVersion, Version: 1,
		ExpiresAt: s.now.Add(session.TTL).Truncate(time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// AC: The session ID is kept in localStorage.
//
// The server side of it: the sessionId POST /sessions returns is the only
// thing a client must keep. A fresh handler (a new page load, or a Lambda
// cold start) over the same storage gives the same state from the ID alone:
// no cookie, header or client-side copy of the quiz is needed.
func TestUS04_SessionIDIsAllTheClientKeeps(t *testing.T) {
	s := newServer(t)
	started := state(t, s.do(t, http.MethodPost, "/sessions", ""))
	if !session.ValidID(started.SessionID) {
		t.Fatalf("sessionId %q is not a UUID the client can store", started.SessionID)
	}

	fresh := &server{store: s.store, now: s.now.Add(10 * time.Minute)}
	fresh.svc = session.NewService(fresh.store, quiz.DefaultBank())
	fresh.svc.Now = func() time.Time { return fresh.now }
	fresh.h = NewHandler(fresh.svc, slog.New(slog.NewTextHandler(io.Discard, nil)))

	w := fresh.do(t, http.MethodGet, "/sessions/"+started.SessionID, "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET after reload: %d %s", w.Code, w.Body)
	}
	if got := state(t, w); !reflect.DeepEqual(got, started) {
		t.Errorf("after reload %+v, want %+v", got, started)
	}
	// The response must never be cached: a refresh has to reach the server
	// (do checks Cache-Control: no-store on every response).
}

// AC: On load, the frontend asks the server for the session state and shows
// the current question (or the result if the quiz is finished).
//
// At every point of every path, GET /sessions/{id} returns exactly the step
// the run is at: the current question with its progress, or done once every
// question is answered. Asking again changes nothing.
func TestUS04_StateShowsCurrentQuestionOrDone(t *testing.T) {
	bank := quiz.DefaultBank()
	s := newServer(t)
	finished := 0
	walk(t, bank, func(t *testing.T, answers []quiz.Answer, done bool) {
		want := resume(t, bank, answers).Step()
		id := s.seed(t, answers)
		for range 2 { // a second refresh sees the same thing
			w := s.do(t, http.MethodGet, "/sessions/"+id, "")
			if w.Code != http.StatusOK {
				t.Fatalf("%s: %d %s", where(answers), w.Code, w.Body)
			}
			got := state(t, w)
			if got.SessionID != id || !reflect.DeepEqual(got.Step, want) {
				t.Fatalf("%s: got %+v, want %+v", where(answers), got, want)
			}
			if got.Done != done || (got.Question == nil) != done {
				t.Fatalf("%s: done=%v question=%v, want done=%v", where(answers), got.Done, got.Question, done)
			}
			if got.Progress.Answered != len(answers) {
				t.Fatalf("%s: progress %+v", where(answers), got.Progress)
			}
		}
		if done {
			finished++
		}
	})
	if finished < 2 {
		t.Errorf("checked %d finished sessions, want every path's", finished)
	}
}

// AC: An expired or unknown session starts a new quiz cleanly, with a short
// notice.
//
// Unknown, malformed and expired IDs (expired ones even before DynamoDB's TTL
// deletes them) all give 404 session_not_found with a short message the
// frontend can show, and change nothing. POST /sessions then starts a new
// session at the first question.
func TestUS04_ExpiredOrUnknownStartsCleanly(t *testing.T) {
	s := newServer(t)
	partWay := resume(t, quiz.DefaultBank(), nil)
	for range 3 {
		q, _ := partWay.Current()
		if err := partWay.Submit(q.ID, q.Options[0].Value); err != nil {
			t.Fatal(err)
		}
	}
	expired := s.seed(t, partWay.Answers())
	live := s.seed(t, partWay.Answers())
	created := s.now

	cases := []struct {
		name string
		id   string
		age  time.Duration
	}{
		{"unknown", "3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d", 0},
		{"malformed", "abc", 0},
		{"expired, at the TTL", expired, session.TTL},
		{"expired, long after", expired, 3 * session.TTL},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s.now = created.Add(c.age)
			before := s.store.Len()
			w := s.do(t, http.MethodGet, "/sessions/"+c.id, "")
			if w.Code != http.StatusNotFound {
				t.Fatalf("status %d, want 404: %s", w.Code, w.Body)
			}
			if code := errorCode(t, w); code != CodeSessionNotFound {
				t.Errorf("code %q, want %q", code, CodeSessionNotFound)
			}
			e := ErrorFor(session.ErrNotFound)
			if n := len(e.Message); n > 100 || !strings.Contains(e.Message, "start a new quiz") {
				t.Errorf("notice %q should be short and say to start again", e.Message)
			}
			if s.store.Len() != before {
				t.Errorf("a failed lookup created a session")
			}

			// Starting again works and begins at the first question.
			w = s.do(t, http.MethodPost, "/sessions", "")
			if w.Code != http.StatusCreated {
				t.Fatalf("new session: %d %s", w.Code, w.Body)
			}
			fresh := state(t, w)
			if fresh.SessionID == c.id || fresh.Progress.Answered != 0 ||
				!reflect.DeepEqual(fresh.Step, quiz.NewRun(quiz.DefaultBank()).Step()) {
				t.Errorf("new session %+v is not a clean start", fresh)
			}
			if w := s.do(t, http.MethodGet, "/sessions/"+fresh.SessionID, ""); w.Code != http.StatusOK {
				t.Errorf("new session unreadable: %d", w.Code)
			}
		})
	}

	// A session one second short of its TTL is still there.
	s.now = created.Add(session.TTL - time.Second)
	if w := s.do(t, http.MethodGet, "/sessions/"+live, ""); w.Code != http.StatusOK {
		t.Errorf("live session: %d %s", w.Code, w.Body)
	}
}
