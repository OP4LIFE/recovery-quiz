package session_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
)

// started creates a session in f and returns its ID and first question.
func (f *fixture) started(t *testing.T) (string, quiz.Question) {
	t.Helper()
	st, err := f.svc.Start(context.Background(), quiz.English)
	if err != nil {
		t.Fatal(err)
	}
	q, _ := quiz.NewRun(f.svc.Bank).Current()
	return st.SessionID, q
}

func (f *fixture) stored(t *testing.T, id string) session.Session {
	t.Helper()
	s, err := f.store.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestAnswer(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	id, q := f.started(t)
	first, other := q.Options[0].Value, q.Options[1].Value

	want := quiz.NewRun(f.svc.Bank)
	if err := want.Submit(q.ID, first); err != nil {
		t.Fatal(err)
	}
	wantState := session.State{SessionID: id, Language: quiz.English, Step: want.Step()}

	got, err := f.svc.Answer(ctx, id, q.ID, first)
	if err != nil || !reflect.DeepEqual(got, wantState) {
		t.Fatalf("Answer = %+v, %v; want %+v", got, err, wantState)
	}
	after := f.stored(t, id)
	if !reflect.DeepEqual(after.Answers, want.Answers()) || after.Version != 2 {
		t.Fatalf("stored %+v", after)
	}

	tests := []struct {
		name      string
		qid, val  string
		wantState session.State
		wantErr   error
	}{
		{"same answer again", q.ID, first, wantState, nil},
		{"different answer", q.ID, other, session.State{}, quiz.ErrAnswerConflict},
		{"invalid answer to answered question", q.ID, "nope", session.State{}, quiz.ErrInvalidOption},
		{"later question", "sleep_screens", "never", session.State{}, quiz.ErrNotCurrentQuestion},
		{"unknown question", "nope", "1", session.State{}, quiz.ErrNotCurrentQuestion},
		{"invalid option for current", want.Step().Question.ID, "nope", session.State{}, quiz.ErrInvalidOption},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := f.svc.Answer(ctx, id, tt.qid, tt.val)
			if !errors.Is(err, tt.wantErr) || (tt.wantErr == nil && err != nil) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.wantState) {
				t.Errorf("state = %+v, want %+v", got, tt.wantState)
			}
			if s := f.stored(t, id); !reflect.DeepEqual(s, after) {
				t.Errorf("session changed: %+v → %+v", after, s)
			}
		})
	}
}

func TestAnswerUnknownOrExpired(t *testing.T) {
	f := newFixture(t)
	id, q := f.started(t)
	f.now = f.now.Add(session.TTL)
	for _, sid := range []string{id, "3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d", "bad"} {
		if _, err := f.svc.Answer(context.Background(), sid, q.ID, q.Options[0].Value); !errors.Is(err, session.ErrNotFound) {
			t.Errorf("Answer(%q) error = %v, want ErrNotFound", sid, err)
		}
	}
	if s := f.stored(t, id); len(s.Answers) != 0 || s.Version != 1 {
		t.Errorf("expired session was written: %+v", s)
	}
}

// racingStore lets another request write the session just before each of the
// first `races` updates, as a concurrent request that wins would.
type racingStore struct {
	*session.MemoryStore
	races   int
	rival   func(s session.Session) []quiz.Answer
	updates int
}

func (r *racingStore) Update(ctx context.Context, id string, version int64, answers []quiz.Answer) error {
	r.updates++
	if r.races > 0 {
		r.races--
		s, err := r.MemoryStore.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := r.MemoryStore.Update(ctx, id, s.Version, r.rival(s)); err != nil {
			return err
		}
	}
	return r.MemoryStore.Update(ctx, id, version, answers)
}

// A write that loses a race is retried from a fresh read, which then sees
// the winner's answer: the same answer becomes a repeat, a different one a
// conflict. Either way the quiz moves once.
func TestAnswerLosesRace(t *testing.T) {
	ctx := context.Background()
	q, _ := quiz.NewRun(quiz.DefaultBank()).Current()
	rivalValue, otherValue := q.Options[0].Value, q.Options[1].Value

	tests := []struct {
		name    string
		value   string
		wantErr error
	}{
		{"rival sent the same answer", rivalValue, nil},
		{"rival sent a different answer", otherValue, quiz.ErrAnswerConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			rs := &racingStore{MemoryStore: f.store, races: 1, rival: func(session.Session) []quiz.Answer {
				return []quiz.Answer{{QuestionID: q.ID, Value: rivalValue}}
			}}
			f.svc.Store = rs
			id, _ := f.started(t)
			got, err := f.svc.Answer(ctx, id, q.ID, tt.value)
			if !errors.Is(err, tt.wantErr) || (tt.wantErr == nil && err != nil) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil {
				want := quiz.NewRun(f.svc.Bank)
				_ = want.Submit(q.ID, rivalValue)
				if !reflect.DeepEqual(got.Step, want.Step()) {
					t.Errorf("state %+v, want %+v", got.Step, want.Step())
				}
			}
			s := f.stored(t, id)
			if !reflect.DeepEqual(s.Answers, []quiz.Answer{{QuestionID: q.ID, Value: rivalValue}}) || s.Version != 2 {
				t.Errorf("stored %+v, want only the rival's answer", s)
			}
			if rs.updates != 1 {
				t.Errorf("%d updates, want 1: the retry must not write again", rs.updates)
			}
		})
	}
}

// When the rival answered a different question in between (a second tab),
// the retry lands on a run where this question is no longer current.
func TestAnswerRaceMovesTheQuiz(t *testing.T) {
	f := newFixture(t)
	bank := f.svc.Bank
	r := quiz.NewRun(bank)
	q1, _ := r.Current()
	_ = r.Submit(q1.ID, q1.Options[0].Value)
	q2, _ := r.Current()

	rs := &racingStore{MemoryStore: f.store, races: 1, rival: func(s session.Session) []quiz.Answer {
		return append(s.Answers, quiz.Answer{QuestionID: q2.ID, Value: q2.Options[0].Value})
	}}
	id, _ := f.started(t)
	if _, err := f.svc.Answer(context.Background(), id, q1.ID, q1.Options[0].Value); err != nil {
		t.Fatal(err)
	}
	f.svc.Store = rs
	// The rival answers q2 just before our write of q2 with another value.
	_, err := f.svc.Answer(context.Background(), id, q2.ID, q2.Options[1].Value)
	if !errors.Is(err, quiz.ErrAnswerConflict) {
		t.Errorf("error = %v, want ErrAnswerConflict", err)
	}
}

// A store that conflicts forever is an internal error, never a client one,
// and Answer does not loop forever.
func TestAnswerGivesUp(t *testing.T) {
	f := newFixture(t)
	id, q := f.started(t)
	rs := &racingStore{MemoryStore: f.store, races: 1 << 30, rival: func(s session.Session) []quiz.Answer {
		return s.Answers // a rival that only bumps the version
	}}
	f.svc.Store = rs
	_, err := f.svc.Answer(context.Background(), id, q.ID, q.Options[0].Value)
	if err == nil {
		t.Fatal("Answer succeeded against a store that always conflicts")
	}
	checkInternal(t, err)
	if rs.updates < 2 || rs.updates > 10 {
		t.Errorf("%d write attempts, want a few retries and then a stop", rs.updates)
	}
}

// failingUpdate fails every Update with err.
type failingUpdate struct {
	*session.MemoryStore
	err error
}

func (f failingUpdate) Update(context.Context, string, int64, []quiz.Answer) error { return f.err }

func TestAnswerStorageFailure(t *testing.T) {
	for _, cause := range []error{errors.New("throttled"), context.Canceled, session.ErrNotFound} {
		f := newFixture(t)
		id, q := f.started(t)
		f.svc.Store = failingUpdate{f.store, cause}
		_, err := f.svc.Answer(context.Background(), id, q.ID, q.Options[0].Value)
		if err == nil {
			t.Fatalf("%v: no error", cause)
		}
		checkInternal(t, err)
	}
}

// checkInternal fails if err could be mistaken for a client error or a
// missing session.
func checkInternal(t *testing.T, err error) {
	t.Helper()
	for _, sentinel := range []error{
		session.ErrNotFound, session.ErrConflict, context.Canceled,
		quiz.ErrInvalidOption, quiz.ErrNotCurrentQuestion, quiz.ErrFinished, quiz.ErrAnswerConflict,
		quiz.ErrNotAnswered,
	} {
		if errors.Is(err, sentinel) {
			t.Errorf("error %q matches %v", err, sentinel)
		}
	}
}

func TestResult(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	id, _ := f.started(t)
	if _, err := f.svc.Result(ctx, id); !errors.Is(err, quiz.ErrNotFinished) {
		t.Errorf("Result before the end: %v, want ErrNotFinished", err)
	}
	run := quiz.NewRun(f.svc.Bank)
	for !run.Done() {
		q, _ := run.Current()
		v := q.Options[len(q.Options)-1].Value
		if _, err := f.svc.Answer(ctx, id, q.ID, v); err != nil {
			t.Fatal(err)
		}
		_ = run.Submit(q.ID, v)
	}
	want, err := run.Result(quiz.ScoringVersion)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, err := f.svc.Result(ctx, id)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Result = %+v, %v; want %+v", got, err, want)
		}
	}
	if _, err := f.svc.Result(ctx, "3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d"); !errors.Is(err, session.ErrNotFound) {
		t.Errorf("unknown session: %v", err)
	}
}

// The result is computed with the session's stored scoring version, never
// the current one (US-13).
func TestResultUsesStoredScoringVersion(t *testing.T) {
	f := newFixture(t)
	run := quiz.NewRun(f.svc.Bank)
	for !run.Done() {
		q, _ := run.Current()
		_ = run.Submit(q.ID, q.Options[0].Value)
	}
	id, _ := session.NewID()
	err := f.store.Create(context.Background(), session.Session{
		ID: id, Answers: run.Answers(), ScoringVersion: "v0", Version: 1, ExpiresAt: f.now.Add(session.TTL),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Result(context.Background(), id); !errors.Is(err, quiz.ErrUnsupportedScoringVersion) {
		t.Errorf("Result of a v0 session: %v, want ErrUnsupportedScoringVersion", err)
	}
}

// A session of a retired scoring version is refused on every request, before
// its answers are replayed: today's bank may not accept them (v1's soreness
// answer of someone who does not train), and that must be a 410 the client
// starts over from, never a 500. Nothing is written.
func TestRetiredScoringVersionRefusedEverywhere(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	id, _ := session.NewID()
	stale := []quiz.Answer{
		{QuestionID: "sleep_hours", Value: "7_to_9"}, {QuestionID: "sleep_quality", Value: "3"},
		{QuestionID: "screens_before_bed", Value: "rarely"}, {QuestionID: "training_sessions", Value: "0"},
		{QuestionID: "energy_level", Value: "3"}, {QuestionID: "muscle_soreness", Value: "never"},
	}
	if err := f.store.Create(ctx, session.Session{
		ID: id, Answers: stale, ScoringVersion: "v1", Version: 1, ExpiresAt: f.now.Add(session.TTL),
	}); err != nil {
		t.Fatal(err)
	}
	calls := map[string]func() error{
		"State":  func() error { _, err := f.svc.State(ctx, id); return err },
		"Answer": func() error { _, err := f.svc.Answer(ctx, id, "stress_level", "1"); return err },
		"Review": func() error { _, err := f.svc.Review(ctx, id, "sleep_hours"); return err },
		"Change": func() error { _, err := f.svc.Change(ctx, id, "sleep_hours", "under_6"); return err },
		"Result": func() error { _, err := f.svc.Result(ctx, id); return err },
	}
	for _, name := range []string{"State", "Answer", "Review", "Change", "Result"} {
		if err := calls[name](); !errors.Is(err, quiz.ErrUnsupportedScoringVersion) {
			t.Errorf("%s of a v1 session: %v, want ErrUnsupportedScoringVersion", name, err)
		}
	}
	got, err := f.store.Get(ctx, id)
	if err != nil || got.Version != 1 || !reflect.DeepEqual(got.Answers, stale) {
		t.Errorf("the session changed: %+v, %v", got, err)
	}
}
