// Package storetest is the contract every session.Store must meet. The memory
// store and the DynamoDB store both run it, so they cannot drift apart, and a
// new Store gets the same checks for free.
package storetest

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
)

// Run runs the contract against stores made by newStore. Each subtest gets a
// fresh, empty store.
func Run(t *testing.T, newStore func(t *testing.T) session.Store) {
	tests := []struct {
		name string
		fn   func(t *testing.T, st session.Store)
	}{
		{"CreateThenGet", createThenGet},
		{"GetUnknown", getUnknown},
		{"CreateExistingChangesNothing", createExisting},
		{"AnswersKeepOrder", answersKeepOrder},
		{"NoSharedMemory", noSharedMemory},
		{"ExpiredStillReturned", expiredStillReturned},
		{"ConcurrentCreates", concurrentCreates},
		{"LanguageKept", languageKept},
		{"UpdateThenGet", updateThenGet},
		{"UpdateStaleVersionChangesNothing", updateStale},
		{"UpdateUnknownCreatesNothing", updateUnknown},
		{"UpdateNoSharedMemory", updateNoSharedMemory},
		{"ConcurrentUpdates", concurrentUpdates},
		{"ConcurrentSameAnswer", concurrentSameAnswer},
		{"ConcurrentDifferentAnswers", concurrentDifferentAnswers},
		{"UpdateDropsAnswers", updateDropsAnswers},
		{"ConcurrentChanges", concurrentChanges},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { tt.fn(t, newStore(t)) })
	}
}

// sample returns a session with a fresh ID and the given answers.
func sample(t *testing.T, answers ...quiz.Answer) session.Session {
	t.Helper()
	id, err := session.NewID()
	if err != nil {
		t.Fatal(err)
	}
	return session.Session{
		ID:             id,
		Answers:        answers,
		ScoringVersion: quiz.ScoringVersion,
		Version:        1,
		ExpiresAt:      time.Unix(1_900_000_000, 0),
	}
}

// same compares sessions as stored: an empty answer list may come back nil,
// and times are compared as instants.
func same(a, b session.Session) bool {
	if len(a.Answers) == 0 && len(b.Answers) == 0 {
		a.Answers, b.Answers = nil, nil
	}
	return a.ExpiresAt.Equal(b.ExpiresAt) && reflect.DeepEqual(
		session.Session{ID: a.ID, Answers: a.Answers, ScoringVersion: a.ScoringVersion, Language: a.Language, Version: a.Version},
		session.Session{ID: b.ID, Answers: b.Answers, ScoringVersion: b.ScoringVersion, Language: b.Language, Version: b.Version},
	)
}

func mustGet(t *testing.T, st session.Store, id string) session.Session {
	t.Helper()
	got, err := st.Get(context.Background(), id)
	if err != nil {
		t.Fatalf("Get(%s): %v", id, err)
	}
	return got
}

func createThenGet(t *testing.T, st session.Store) {
	ctx := context.Background()
	for _, s := range []session.Session{
		sample(t),
		sample(t, quiz.Answer{QuestionID: "sleep_hours", Value: "7_8"}),
	} {
		if err := st.Create(ctx, s); err != nil {
			t.Fatalf("Create: %v", err)
		}
		if got := mustGet(t, st, s.ID); !same(got, s) {
			t.Errorf("Get = %+v, want %+v", got, s)
		}
	}
}

func getUnknown(t *testing.T, st session.Store) {
	s := sample(t)
	if _, err := st.Get(context.Background(), s.ID); !errors.Is(err, session.ErrNotFound) {
		t.Errorf("Get(unknown) error = %v, want ErrNotFound", err)
	}
}

func createExisting(t *testing.T, st session.Store) {
	ctx := context.Background()
	first := sample(t, quiz.Answer{QuestionID: "a", Value: "1"})
	if err := st.Create(ctx, first); err != nil {
		t.Fatal(err)
	}
	second := first
	second.Answers = nil
	second.Version = 7
	if err := st.Create(ctx, second); !errors.Is(err, session.ErrExists) {
		t.Errorf("second Create error = %v, want ErrExists", err)
	}
	if got := mustGet(t, st, first.ID); !same(got, first) {
		t.Errorf("after refused Create: %+v, want %+v", got, first)
	}
}

func answersKeepOrder(t *testing.T, st session.Store) {
	var answers []quiz.Answer
	for i := 12; i > 0; i-- {
		answers = append(answers, quiz.Answer{QuestionID: fmt.Sprintf("q%02d", i), Value: fmt.Sprint(i % 3)})
	}
	s := sample(t, answers...)
	if err := st.Create(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if got := mustGet(t, st, s.ID); !reflect.DeepEqual(got.Answers, answers) {
		t.Errorf("answers = %v, want %v", got.Answers, answers)
	}
}

func noSharedMemory(t *testing.T, st session.Store) {
	s := sample(t, quiz.Answer{QuestionID: "a", Value: "1"})
	want := sample(t)
	want.ID, want.Answers = s.ID, []quiz.Answer{{QuestionID: "a", Value: "1"}}
	if err := st.Create(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	s.Answers[0].Value = "changed after Create"
	got := mustGet(t, st, s.ID)
	got.Answers[0].Value = "changed after Get"
	if again := mustGet(t, st, s.ID); !same(again, want) {
		t.Errorf("stored session changed through a caller's copy: %+v", again)
	}
}

// Store.Get does not filter expired sessions: deletion is storage's business
// and may lag, so the expiry check lives in one place, Service.Load.
func expiredStillReturned(t *testing.T, st session.Store) {
	s := sample(t)
	s.ExpiresAt = time.Unix(1_000_000_000, 0)
	if err := st.Create(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if got := mustGet(t, st, s.ID); !same(got, s) {
		t.Errorf("Get = %+v, want %+v", got, s)
	}
}

// Of many concurrent creates with one ID, exactly one wins.
func concurrentCreates(t *testing.T, st session.Store) {
	const n = 8
	base := sample(t)
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := base
			s.Version = int64(i + 1)
			errs[i] = st.Create(context.Background(), s)
		}()
	}
	wg.Wait()
	wins := 0
	for i, err := range errs {
		switch {
		case err == nil:
			wins++
		case !errors.Is(err, session.ErrExists):
			t.Errorf("create %d: %v", i, err)
		}
	}
	if wins != 1 {
		t.Errorf("%d creates succeeded, want exactly 1", wins)
	}
}

func mustCreate(t *testing.T, st session.Store, s session.Session) {
	t.Helper()
	if err := st.Create(context.Background(), s); err != nil {
		t.Fatalf("Create: %v", err)
	}
}

// The language chosen at the start (US-20) is stored as given, an empty one
// (a session from before US-20) included, and no update changes it: the
// session is shown in it to the end.
func languageKept(t *testing.T, st session.Store) {
	ctx := context.Background()
	for _, lang := range append([]quiz.Language{""}, quiz.Languages...) {
		s := sample(t)
		s.Language = lang
		mustCreate(t, st, s)
		if got := mustGet(t, st, s.ID); !same(got, s) {
			t.Fatalf("language %q: Get = %+v, want %+v", lang, got, s)
		}
		answers := []quiz.Answer{{QuestionID: "sleep_hours", Value: "7_8"}}
		if err := st.Update(ctx, s.ID, s.Version, answers); err != nil {
			t.Fatalf("language %q: Update: %v", lang, err)
		}
		s.Answers, s.Version = answers, s.Version+1
		if got := mustGet(t, st, s.ID); !same(got, s) {
			t.Errorf("language %q: after Update %+v, want %+v", lang, got, s)
		}
	}
}

// Update replaces the answers and bumps the version by one; the scoring
// version, language and expiry stay as created.
func updateThenGet(t *testing.T, st session.Store) {
	ctx := context.Background()
	s := sample(t)
	mustCreate(t, st, s)
	var answers []quiz.Answer
	for i, a := range []quiz.Answer{{QuestionID: "sleep_hours", Value: "7_8"}, {QuestionID: "sleep_quality", Value: "3"}} {
		answers = append(answers, a)
		if err := st.Update(ctx, s.ID, s.Version, answers); err != nil {
			t.Fatalf("Update %d: %v", i, err)
		}
		s.Answers, s.Version = slices.Clone(answers), s.Version+1
		if got := mustGet(t, st, s.ID); !same(got, s) {
			t.Fatalf("after Update %d: %+v, want %+v", i, got, s)
		}
	}
}

// An update from any version but the stored one is refused and changes
// nothing: that is what makes a lost race visible.
func updateStale(t *testing.T, st session.Store) {
	ctx := context.Background()
	s := sample(t, quiz.Answer{QuestionID: "a", Value: "1"})
	s.Version = 4
	mustCreate(t, st, s)
	for _, v := range []int64{0, 1, 3, 5, -4} {
		err := st.Update(ctx, s.ID, v, []quiz.Answer{{QuestionID: "b", Value: "2"}})
		if !errors.Is(err, session.ErrConflict) {
			t.Errorf("Update from version %d: error = %v, want ErrConflict", v, err)
		}
	}
	if got := mustGet(t, st, s.ID); !same(got, s) {
		t.Errorf("after refused Updates: %+v, want %+v", got, s)
	}
}

// Updating a session that is not there (never was, or expired and deleted)
// is a conflict, and never creates it.
func updateUnknown(t *testing.T, st session.Store) {
	ctx := context.Background()
	s := sample(t)
	for _, v := range []int64{0, 1} {
		if err := st.Update(ctx, s.ID, v, []quiz.Answer{{QuestionID: "a", Value: "1"}}); !errors.Is(err, session.ErrConflict) {
			t.Errorf("Update(unknown, %d) error = %v, want ErrConflict", v, err)
		}
	}
	if _, err := st.Get(ctx, s.ID); !errors.Is(err, session.ErrNotFound) {
		t.Errorf("Update created a session: Get error = %v", err)
	}
}

func updateNoSharedMemory(t *testing.T, st session.Store) {
	s := sample(t)
	mustCreate(t, st, s)
	answers := []quiz.Answer{{QuestionID: "a", Value: "1"}}
	if err := st.Update(context.Background(), s.ID, 1, answers); err != nil {
		t.Fatal(err)
	}
	answers[0].Value = "changed after Update"
	if got := mustGet(t, st, s.ID); got.Answers[0].Value != "1" {
		t.Errorf("stored answers changed through the caller's slice: %v", got.Answers)
	}
}

// Of many concurrent updates from the same version, exactly one wins, and
// the stored answers are the winner's.
func concurrentUpdates(t *testing.T, st session.Store) {
	const n = 8
	s := sample(t)
	mustCreate(t, st, s)
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = st.Update(context.Background(), s.ID, 1, []quiz.Answer{{QuestionID: "a", Value: fmt.Sprint(i)}})
		}()
	}
	wg.Wait()
	winner := -1
	for i, err := range errs {
		switch {
		case err == nil:
			if winner >= 0 {
				t.Errorf("updates %d and %d both succeeded", winner, i)
			}
			winner = i
		case !errors.Is(err, session.ErrConflict):
			t.Errorf("update %d: %v", i, err)
		}
	}
	if winner < 0 {
		t.Fatal("no update succeeded")
	}
	got := mustGet(t, st, s.ID)
	if got.Version != 2 || len(got.Answers) != 1 || got.Answers[0].Value != fmt.Sprint(winner) {
		t.Errorf("stored %+v, want version 2 with update %d's answer", got, winner)
	}
}

// service runs a session.Service over st with the real bank, at a time when
// sample sessions are live.
func service(st session.Store) *session.Service {
	svc := session.NewService(st, quiz.DefaultBank())
	svc.Now = func() time.Time { return time.Unix(1_800_000_000, 0) }
	return svc
}

// answerConcurrently sends n answers to session id at once through svc.
// value(i) is the value request i sends to the first question.
func answerConcurrently(svc *session.Service, id string, n int, value func(i int) string) ([]session.State, []error) {
	q, _ := quiz.NewRun(svc.Bank).Current()
	states := make([]session.State, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			states[i], errs[i] = svc.Answer(context.Background(), id, q.ID, value(i))
		}()
	}
	wg.Wait()
	return states, errs
}

// The same answer sent many times at once (a double-click, a retry racing
// the original) is stored once, and every request gets the same response
// (US-12).
func concurrentSameAnswer(t *testing.T, st session.Store) {
	const n = 8
	svc := service(st)
	s := sample(t)
	mustCreate(t, st, s)
	q, _ := quiz.NewRun(svc.Bank).Current()
	value := q.Options[0].Value

	states, errs := answerConcurrently(svc, s.ID, n, func(int) string { return value })
	want := quiz.NewRun(svc.Bank)
	if err := want.Submit(q.ID, value); err != nil {
		t.Fatal(err)
	}
	for i := range n {
		if errs[i] != nil {
			t.Errorf("request %d: %v", i, errs[i])
		} else if !reflect.DeepEqual(states[i], session.State{SessionID: s.ID, Language: quiz.English, Step: want.Step()}) {
			t.Errorf("request %d got %+v, want %+v", i, states[i], want.Step())
		}
	}
	got := mustGet(t, st, s.ID)
	if !reflect.DeepEqual(got.Answers, want.Answers()) || got.Version != 2 {
		t.Errorf("stored %+v, want the answer once at version 2", got)
	}
}

// Different answers to the same question sent at once: exactly one is
// stored, its request succeeds, and every other one is a conflict (US-12).
func concurrentDifferentAnswers(t *testing.T, st session.Store) {
	svc := service(st)
	s := sample(t)
	mustCreate(t, st, s)
	q, _ := quiz.NewRun(svc.Bank).Current()
	n := len(q.Options)

	_, errs := answerConcurrently(svc, s.ID, n, func(i int) string { return q.Options[i].Value })
	winner := -1
	for i, err := range errs {
		switch {
		case err == nil:
			if winner >= 0 {
				t.Errorf("answers %d and %d both succeeded", winner, i)
			}
			winner = i
		case !errors.Is(err, quiz.ErrAnswerConflict):
			t.Errorf("answer %d: %v, want ErrAnswerConflict", i, err)
		}
	}
	if winner < 0 {
		t.Fatal("no answer succeeded")
	}
	got := mustGet(t, st, s.ID)
	want := []quiz.Answer{{QuestionID: q.ID, Value: q.Options[winner].Value}}
	if !reflect.DeepEqual(got.Answers, want) || got.Version != 2 {
		t.Errorf("stored %+v, want %v at version 2", got, want)
	}
}

// A changed answer can drop later ones (US-18): Update stores fewer answers
// than before, and none of the dropped ones survive.
func updateDropsAnswers(t *testing.T, st session.Store) {
	ctx := context.Background()
	s := sample(t,
		quiz.Answer{QuestionID: "a", Value: "1"},
		quiz.Answer{QuestionID: "b", Value: "2"},
		quiz.Answer{QuestionID: "c", Value: "3"})
	mustCreate(t, st, s)
	fewer := []quiz.Answer{{QuestionID: "a", Value: "9"}}
	if err := st.Update(ctx, s.ID, s.Version, fewer); err != nil {
		t.Fatal(err)
	}
	s.Answers, s.Version = fewer, s.Version+1
	if got := mustGet(t, st, s.ID); !same(got, s) {
		t.Errorf("after dropping answers: %+v, want %+v", got, s)
	}
}

// Many changes of the same answer at once (US-18), each to a different
// value, some of which drop follow-ups and some of which add them: every
// request succeeds, each is applied to the answers the one before it stored
// (the conditional write refuses a stale one, and Service retries it from
// a fresh read), and what is stored at the end is a valid run.
func concurrentChanges(t *testing.T, st session.Store) {
	svc := service(st)
	bank := svc.Bank
	r := quiz.NewRun(bank)
	for !r.Done() {
		q, _ := r.Current()
		v := q.Options[len(q.Options)-1].Value // the most follow-ups
		if err := r.Submit(q.ID, v); err != nil {
			t.Fatal(err)
		}
	}
	s := sample(t, r.Answers()...)
	mustCreate(t, st, s)

	trigger := "training_sessions"
	q, _ := bank.Question(trigger)
	// Each request that wins stops writing, so a request loses at most n-1
	// races: with no more requests than Service's write attempts (5), every
	// one succeeds. One per option of training_sessions.
	n := len(q.Options)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = svc.Change(context.Background(), s.ID, trigger, q.Options[i%len(q.Options)].Value)
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("change %d: %v", i, err)
		}
	}
	got := mustGet(t, st, s.ID)
	run, err := quiz.ResumeRun(bank, got.Answers)
	if err != nil {
		t.Fatalf("stored answers are not a valid run: %v (%v)", err, got.Answers)
	}
	if _, err := run.Review(trigger); err != nil {
		t.Errorf("the changed answer is gone: %v", err)
	}
	// A write that lost a race was retried, never applied twice or lost:
	// the version counts exactly the writes that changed something, at most
	// one per request.
	if got.Version < 2 || got.Version > int64(n)+1 {
		t.Errorf("version %d after %d changes", got.Version, n)
	}
	// What each request saw is what is stored now, once replayed: the
	// session state is that of its own answers.
	state, err := svc.State(context.Background(), s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(state.Step, run.Step()) {
		t.Errorf("state %+v, want %+v", state.Step, run.Step())
	}
}
