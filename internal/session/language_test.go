package session_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
)

// A session keeps the language it started in (US-20), and every state and
// the result come back in it; scores never depend on it.
func TestServiceLanguage(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	bank := f.svc.Bank

	st, err := f.svc.Start(ctx, quiz.Slovenian)
	if err != nil {
		t.Fatal(err)
	}
	if st.Language != quiz.Slovenian {
		t.Errorf("Start language = %q, want sl", st.Language)
	}
	first := quiz.NewRun(bank).Step()
	if want := bank.LocalizeStep(first, quiz.Slovenian); !reflect.DeepEqual(st.Step, want) {
		t.Errorf("first step = %+v, want it in Slovenian %+v", st.Step, want)
	}
	stored, err := f.store.Get(ctx, st.SessionID)
	if err != nil || stored.Language != quiz.Slovenian {
		t.Fatalf("stored language %q, %v; want sl", stored.Language, err)
	}

	// Answer every question with its first option, checking each state.
	run := quiz.NewRun(bank)
	for !st.Done {
		q := st.Question
		if st, err = f.svc.Answer(ctx, st.SessionID, q.ID, q.Options[0].Value); err != nil {
			t.Fatal(err)
		}
		if err := run.Submit(q.ID, q.Options[0].Value); err != nil {
			t.Fatal(err)
		}
		if want := bank.LocalizeStep(run.Step(), quiz.Slovenian); st.Language != quiz.Slovenian || !reflect.DeepEqual(st.Step, want) {
			t.Fatalf("after %s: %+v, want %+v in sl", q.ID, st, want)
		}
	}
	for _, get := range []struct {
		name string
		fn   func() (session.State, error)
	}{
		{"State", func() (session.State, error) { return f.svc.State(ctx, st.SessionID) }},
		{"Review", func() (session.State, error) { return f.svc.Review(ctx, st.SessionID, "sleep_hours") }},
		{"Answer repeated", func() (session.State, error) {
			return f.svc.Answer(ctx, st.SessionID, "sleep_hours", run.Answers()[0].Value)
		}},
		{"Change", func() (session.State, error) {
			return f.svc.Change(ctx, st.SessionID, "sleep_hours", run.Answers()[0].Value)
		}},
	} {
		got, err := get.fn()
		if err != nil {
			t.Fatalf("%s: %v", get.name, err)
		}
		if got.Language != quiz.Slovenian {
			t.Errorf("%s: language %q, want sl", get.name, got.Language)
		}
		if got.Question != nil {
			q, _ := bank.Question(got.Question.ID)
			if got.Question.Text != q.TextSL {
				t.Errorf("%s: question text %q, want the Slovenian %q", get.name, got.Question.Text, q.TextSL)
			}
		}
	}

	res, err := f.svc.Result(ctx, st.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	en, err := run.Result(quiz.ScoringVersion)
	if err != nil {
		t.Fatal(err)
	}
	if want := bank.LocalizeResult(en, quiz.Slovenian); !reflect.DeepEqual(res, want) {
		t.Errorf("Result = %+v\nwant the English result in Slovenian %+v", res, want)
	}
}

// Start refuses a language the quiz is not in, and stores nothing.
func TestServiceStartUnknownLanguage(t *testing.T) {
	f := newFixture(t)
	for _, l := range []quiz.Language{"", "de", "SL", "sl-SI"} {
		if _, err := f.svc.Start(context.Background(), l); !errors.Is(err, quiz.ErrUnknownLanguage) {
			t.Errorf("Start(%q) = %v, want ErrUnknownLanguage", l, err)
		}
	}
	if f.store.Len() != 0 {
		t.Errorf("%d sessions stored for refused starts", f.store.Len())
	}
}

// A session stored before US-20 has no language: it is English. A stored
// code this build does not know is an internal error, never the client's
// unknown_language or session_not_found.
func TestServiceStoredLanguage(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		stored quiz.Language
		want   quiz.Language
		ok     bool
	}{
		{"", quiz.English, true},
		{"en", quiz.English, true},
		{"sl", quiz.Slovenian, true},
		{"de", "", false},
	} {
		f := newFixture(t)
		id, _ := session.NewID()
		if err := f.store.Create(ctx, session.Session{
			ID: id, ScoringVersion: quiz.ScoringVersion, Language: tt.stored, Version: 1,
			ExpiresAt: f.now.Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
		st, err := f.svc.State(ctx, id)
		if !tt.ok {
			if err == nil || errors.Is(err, quiz.ErrUnknownLanguage) || errors.Is(err, session.ErrNotFound) {
				t.Errorf("stored %q: State error %v, want an internal error", tt.stored, err)
			}
			continue
		}
		if err != nil || st.Language != tt.want {
			t.Errorf("stored %q: State = %q, %v; want %q", tt.stored, st.Language, err, tt.want)
		}
	}
}
