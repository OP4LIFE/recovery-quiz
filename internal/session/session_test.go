package session_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
	"recoveryquiz/internal/session/storetest"
)

func TestMemoryStoreContract(t *testing.T) {
	storetest.Run(t, func(*testing.T) session.Store { return session.NewMemoryStore() })
}

func TestNewID(t *testing.T) {
	seen := make(map[string]bool)
	for range 1000 {
		id, err := session.NewID()
		if err != nil {
			t.Fatal(err)
		}
		if !session.ValidID(id) {
			t.Fatalf("NewID() = %q, not ValidID", id)
		}
		if seen[id] {
			t.Fatalf("NewID() repeated %q", id)
		}
		seen[id] = true
	}
}

func TestValidID(t *testing.T) {
	tests := []struct {
		id   string
		want bool
	}{
		{"3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d", true},
		{"00000000-0000-4000-8000-000000000000", true},
		{"ffffffff-ffff-4fff-bfff-ffffffffffff", true},
		{"", false},
		{"3F1C2B9A-7D4E-4A6B-9C8D-0E1F2A3B4C5D", false},   // uppercase
		{"3f1c2b9a-7d4e-1a6b-9c8d-0e1f2a3b4c5d", false},   // version 1
		{"3f1c2b9a-7d4e-4a6b-1c8d-0e1f2a3b4c5d", false},   // wrong variant
		{"3f1c2b9a7d4e4a6b9c8d0e1f2a3b4c5d", false},       // no dashes
		{"{3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d}", false}, // braces
		{"3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5", false},    // short
		{"3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d0", false},  // long
		{"3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5g", false},   // not hex
		{"3f1c2b9a-7d4e-4a6b-9c8d_0e1f2a3b4c5d", false},   // wrong separator
		{"../../../../../../../etc/passwd/xxxx", false},
		{"3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5\x00", false},
	}
	for _, tt := range tests {
		if got := session.ValidID(tt.id); got != tt.want {
			t.Errorf("ValidID(%q) = %v, want %v", tt.id, got, tt.want)
		}
	}
}

func TestExpired(t *testing.T) {
	at := time.Unix(1_800_000_000, 0)
	s := session.Session{ExpiresAt: at}
	for _, tt := range []struct {
		now  time.Time
		want bool
	}{
		{at.Add(-time.Hour), false},
		{at.Add(-time.Nanosecond), false},
		{at, true},
		{at.Add(time.Second), true},
	} {
		if got := s.Expired(tt.now); got != tt.want {
			t.Errorf("Expired(%v) = %v, want %v", tt.now.Sub(at), got, tt.want)
		}
	}
}

// fixture is a service over a memory store with a clock the test moves.
type fixture struct {
	svc   *session.Service
	store *session.MemoryStore
	now   time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{store: session.NewMemoryStore(), now: time.Date(2026, 12, 18, 10, 30, 15, 500_000_000, time.UTC)}
	f.svc = session.NewService(f.store, quiz.DefaultBank())
	f.svc.Now = func() time.Time { return f.now }
	return f
}

func TestStart(t *testing.T) {
	f := newFixture(t)
	got, err := f.svc.Start(context.Background(), quiz.English)
	if err != nil {
		t.Fatal(err)
	}
	if !session.ValidID(got.SessionID) {
		t.Errorf("SessionID %q is not a valid ID", got.SessionID)
	}
	if want := quiz.NewRun(quiz.DefaultBank()).Step(); !reflect.DeepEqual(got.Step, want) {
		t.Errorf("Step = %+v, want the first question %+v", got.Step, want)
	}
	stored, err := f.store.Get(context.Background(), got.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	want := session.Session{
		ID:             got.SessionID,
		ScoringVersion: quiz.ScoringVersion,
		Language:       quiz.English,
		Version:        1,
		ExpiresAt:      time.Date(2026, 12, 19, 10, 30, 15, 0, time.UTC),
	}
	if !reflect.DeepEqual(stored, want) {
		t.Errorf("stored %+v, want %+v", stored, want)
	}

	// Every start is a new session.
	again, err := f.svc.Start(context.Background(), quiz.English)
	if err != nil {
		t.Fatal(err)
	}
	if again.SessionID == got.SessionID || f.store.Len() != 2 {
		t.Errorf("second Start reused %s (%d stored)", again.SessionID, f.store.Len())
	}
}

func TestStartFailures(t *testing.T) {
	t.Run("ID collision", func(t *testing.T) {
		f := newFixture(t)
		f.svc.NewID = func() (string, error) { return "3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d", nil }
		if _, err := f.svc.Start(context.Background(), quiz.English); err != nil {
			t.Fatal(err)
		}
		_, err := f.svc.Start(context.Background(), quiz.English)
		if err == nil {
			t.Fatal("colliding Start succeeded")
		}
		// A collision is internal: it must not look like a client error.
		if errors.Is(err, session.ErrExists) || errors.Is(err, session.ErrNotFound) {
			t.Errorf("error %v matches a sentinel", err)
		}
	})
	t.Run("malformed ID", func(t *testing.T) {
		f := newFixture(t)
		f.svc.NewID = func() (string, error) { return "not-a-uuid", nil }
		if _, err := f.svc.Start(context.Background(), quiz.English); err == nil || f.store.Len() != 0 {
			t.Errorf("Start with a malformed ID: err %v, %d stored", err, f.store.Len())
		}
	})
	t.Run("random source fails", func(t *testing.T) {
		f := newFixture(t)
		f.svc.NewID = func() (string, error) { return "", errors.New("no entropy") }
		if _, err := f.svc.Start(context.Background(), quiz.English); err == nil || f.store.Len() != 0 {
			t.Errorf("Start: err %v, %d stored", err, f.store.Len())
		}
	})
}

func TestLoadExpiry(t *testing.T) {
	f := newFixture(t)
	st, err := f.svc.Start(context.Background(), quiz.English)
	if err != nil {
		t.Fatal(err)
	}
	expires := f.now.Add(session.TTL).Truncate(time.Second)
	for _, tt := range []struct {
		name string
		now  time.Time
		live bool
	}{
		{"just created", f.now, true},
		{"an hour later", f.now.Add(time.Hour), true},
		{"a second before expiry", expires.Add(-time.Second), true},
		{"at expiry", expires, false},
		{"long after, not yet deleted", expires.Add(48 * time.Hour), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f.now = tt.now
			_, _, err := f.svc.Load(context.Background(), st.SessionID)
			if tt.live && err != nil {
				t.Errorf("Load: %v", err)
			}
			if !tt.live && !errors.Is(err, session.ErrNotFound) {
				t.Errorf("Load error = %v, want ErrNotFound", err)
			}
		})
	}
}

// countingStore counts reads, to check that malformed IDs never reach storage.
type countingStore struct {
	session.Store
	gets int
}

func (c *countingStore) Get(ctx context.Context, id string) (session.Session, error) {
	c.gets++
	return c.Store.Get(ctx, id)
}

func TestLoadUnknownOrMalformed(t *testing.T) {
	f := newFixture(t)
	cs := &countingStore{Store: f.store}
	f.svc.Store = cs
	if _, _, err := f.svc.Load(context.Background(), "3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d"); !errors.Is(err, session.ErrNotFound) {
		t.Errorf("unknown: %v, want ErrNotFound", err)
	}
	if cs.gets != 1 {
		t.Fatalf("unknown ID: %d reads, want 1", cs.gets)
	}
	for _, id := range []string{"", "x", "3F1C2B9A-7D4E-4A6B-9C8D-0E1F2A3B4C5D", strings.Repeat("a", 5000)} {
		if _, _, err := f.svc.Load(context.Background(), id); !errors.Is(err, session.ErrNotFound) {
			t.Errorf("Load(%.20q): %v, want ErrNotFound", id, err)
		}
	}
	if cs.gets != 1 {
		t.Errorf("malformed IDs reached the store: %d reads", cs.gets)
	}
}

// brokenStore returns a fixed session or error from Get.
type brokenStore struct {
	session.Store
	sess session.Session
	err  error
}

func (b brokenStore) Get(context.Context, string) (session.Session, error) { return b.sess, b.err }

// A failure that is not the client's fault must never look like a missing
// session or a refused answer, or the client would be told to start over.
func TestLoadInternalFailures(t *testing.T) {
	id := "3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d"
	live := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		st   brokenStore
	}{
		{"storage error", brokenStore{err: errors.New("throttled")}},
		{"context canceled", brokenStore{err: context.Canceled}},
		{"wrong session returned", brokenStore{sess: session.Session{ID: "00000000-0000-4000-8000-000000000000", ExpiresAt: live}}},
		{"tampered answer", brokenStore{sess: session.Session{ID: id, ExpiresAt: live, Answers: []quiz.Answer{{QuestionID: "sleep_hours", Value: "99"}}}}},
		{"unknown question", brokenStore{sess: session.Session{ID: id, ExpiresAt: live, Answers: []quiz.Answer{{QuestionID: "gone", Value: "1"}}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			f.svc.Store = tt.st
			_, run, err := f.svc.Load(context.Background(), id)
			if err == nil || run != nil {
				t.Fatalf("Load = %v, %v; want an error", run, err)
			}
			for _, sentinel := range []error{session.ErrNotFound, quiz.ErrInvalidOption, quiz.ErrNotCurrentQuestion, quiz.ErrFinished, context.Canceled} {
				if errors.Is(err, sentinel) {
					t.Errorf("error %q matches %v", err, sentinel)
				}
			}
		})
	}
}

func TestStateFollowsStoredAnswers(t *testing.T) {
	f := newFixture(t)
	bank := quiz.DefaultBank()
	run := quiz.NewRun(bank)
	ctx := context.Background()
	for !run.Done() {
		id, err := session.NewID()
		if err != nil {
			t.Fatal(err)
		}
		if err := f.store.Create(ctx, session.Session{ID: id, Answers: run.Answers(), ScoringVersion: quiz.ScoringVersion, Version: 1, ExpiresAt: f.now.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		got, err := f.svc.State(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if got.SessionID != id || !reflect.DeepEqual(got.Step, run.Step()) {
			t.Fatalf("after %d answers: State = %+v, want %+v", len(run.Answers()), got, run.Step())
		}
		q, _ := run.Current()
		if err := run.Submit(q.ID, q.Options[0].Value); err != nil {
			t.Fatal(err)
		}
	}
}
