// Package storetest is the contract every session.Store must meet. The memory
// store and the DynamoDB store both run it, so they cannot drift apart, and a
// new Store gets the same checks for free.
package storetest

import (
	"context"
	"errors"
	"fmt"
	"reflect"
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
		session.Session{ID: a.ID, Answers: a.Answers, ScoringVersion: a.ScoringVersion, Version: a.Version},
		session.Session{ID: b.ID, Answers: b.Answers, ScoringVersion: b.ScoringVersion, Version: b.Version},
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
