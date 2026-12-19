package session_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
)

// finishedSession stores a finished session whose training_sessions answer
// is training (first option everywhere else) and returns its ID and answers.
func (f *fixture) finishedSession(t *testing.T, training string) (string, []quiz.Answer) {
	t.Helper()
	r := quiz.NewRun(f.svc.Bank)
	for !r.Done() {
		q, _ := r.Current()
		v := q.Options[0].Value
		if q.ID == "training_sessions" {
			v = training
		}
		if err := r.Submit(q.ID, v); err != nil {
			t.Fatal(err)
		}
	}
	id, _ := session.NewID()
	err := f.store.Create(context.Background(), session.Session{
		ID: id, Answers: r.Answers(), ScoringVersion: quiz.ScoringVersion, Version: 1, ExpiresAt: f.now.Add(session.TTL),
	})
	if err != nil {
		t.Fatal(err)
	}
	return id, r.Answers()
}

func TestChange(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	id, answers := f.finishedSession(t, "6_plus")

	got, err := f.svc.Change(ctx, id, "training_sessions", "0")
	if err != nil {
		t.Fatal(err)
	}
	want, _ := quiz.ResumeRun(f.svc.Bank, answers)
	_ = want.Change("training_sessions", "0")
	wantStep, _ := want.After("training_sessions")
	if !reflect.DeepEqual(got, session.State{SessionID: id, Language: quiz.English, Step: wantStep}) {
		t.Errorf("Change = %+v, want %+v", got, wantStep)
	}
	if s := f.stored(t, id); !reflect.DeepEqual(s.Answers, want.Answers()) || s.Version != 2 {
		t.Errorf("stored %+v, want %v at version 2", s, want.Answers())
	}

	// The same change again stores nothing and answers the same.
	again, err := f.svc.Change(ctx, id, "training_sessions", "0")
	if err != nil || !reflect.DeepEqual(again, got) || f.stored(t, id).Version != 2 {
		t.Errorf("repeat = %+v, %v (version %d); want %+v at version 2", again, err, f.stored(t, id).Version, got)
	}

	review, err := f.svc.Review(ctx, id, "training_sessions")
	if err != nil || review.Question == nil || review.Question.Answer != "0" {
		t.Errorf("Review = %+v, %v; want training_sessions with answer 0", review, err)
	}
}

func TestChangeRefused(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	id, answers := f.finishedSession(t, "0")
	tests := []struct {
		name, id, qid, value string
		want                 error
	}{
		{"skipped follow-up", id, "rest_days", "one", quiz.ErrNotAnswered},
		{"unknown question", id, "nope", "1", quiz.ErrNotAnswered},
		{"invalid option", id, answers[0].QuestionID, "nope", quiz.ErrInvalidOption},
		{"unknown session", "3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d", answers[0].QuestionID, answers[0].Value, session.ErrNotFound},
		{"malformed session", "nope", answers[0].QuestionID, answers[0].Value, session.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := f.svc.Change(ctx, tt.id, tt.qid, tt.value); !errors.Is(err, tt.want) {
				t.Errorf("Change error = %v, want %v", err, tt.want)
			}
			if _, err := f.svc.Review(ctx, tt.id, tt.qid); tt.want != quiz.ErrInvalidOption && !errors.Is(err, tt.want) {
				t.Errorf("Review error = %v, want %v", err, tt.want)
			}
		})
	}
	if s := f.stored(t, id); !reflect.DeepEqual(s.Answers, answers) || s.Version != 1 {
		t.Errorf("refused changes modified the session: %+v", s)
	}

	t.Run("expired session", func(t *testing.T) {
		f.now = f.now.Add(session.TTL)
		defer func() { f.now = f.now.Add(-session.TTL) }()
		if _, err := f.svc.Change(ctx, id, answers[0].QuestionID, answers[0].Value); !errors.Is(err, session.ErrNotFound) {
			t.Errorf("Change error = %v, want ErrNotFound", err)
		}
	})
}

// A change that loses a race is retried from a fresh read and applied to
// what the winner stored, so nothing the winner wrote is lost unseen.
func TestChangeLosesRace(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	id, answers := f.finishedSession(t, "3")
	// The rival changes the last answer just before our write.
	last := answers[len(answers)-1]
	q, _ := f.svc.Bank.Question(last.QuestionID)
	rivalValue := q.Options[len(q.Options)-1].Value
	rs := &racingStore{MemoryStore: f.store, races: 1, rival: func(s session.Session) []quiz.Answer {
		out := append([]quiz.Answer(nil), s.Answers...)
		out[len(out)-1].Value = rivalValue
		return out
	}}
	f.svc.Store = rs
	if _, err := f.svc.Change(ctx, id, "training_sessions", "1_2"); err != nil {
		t.Fatal(err)
	}
	s := f.stored(t, id)
	if rs.updates != 2 || s.Version != 3 {
		t.Errorf("%d writes, version %d; want our write retried once after the rival's", rs.updates, s.Version)
	}
	got := map[string]string{}
	for _, a := range s.Answers {
		got[a.QuestionID] = a.Value
	}
	if got["training_sessions"] != "1_2" || got[last.QuestionID] != rivalValue {
		t.Errorf("stored %v, want both the rival's change and ours", s.Answers)
	}
}

func TestChangeStorageFailure(t *testing.T) {
	for _, cause := range []error{errors.New("throttled"), context.Canceled, session.ErrNotFound} {
		f := newFixture(t)
		id, _ := f.finishedSession(t, "0")
		f.svc.Store = failingUpdate{f.store, cause}
		_, err := f.svc.Change(context.Background(), id, "training_sessions", "3")
		if err == nil {
			t.Fatalf("%v: no error", cause)
		}
		checkInternal(t, err)
	}
}

func TestChangeGivesUp(t *testing.T) {
	f := newFixture(t)
	id, _ := f.finishedSession(t, "0")
	rs := &racingStore{MemoryStore: f.store, races: 1 << 30, rival: func(s session.Session) []quiz.Answer {
		return s.Answers
	}}
	f.svc.Store = rs
	_, err := f.svc.Change(context.Background(), id, "training_sessions", "3")
	if err == nil {
		t.Fatal("Change succeeded against a store that always conflicts")
	}
	checkInternal(t, err)
}
