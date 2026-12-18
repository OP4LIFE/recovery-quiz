package session

import (
	"context"
	"errors"
	"fmt"
	"time"

	"recoveryquiz/internal/quiz"
)

// State is what the client is told about a session: its ID and the step to
// show now (the current question, or done). It is the body of
// POST /sessions and GET /sessions/{id}:
//
//	{"sessionId":"...","done":false,"question":{...},"progress":{"answered":0,"total":10}}
type State struct {
	SessionID string `json:"sessionId"`
	quiz.Step
}

// Service starts and loads sessions. Its fields may be replaced in tests;
// NewService fills them for production.
type Service struct {
	Store Store
	Bank  *quiz.Bank
	// Now is the clock. Expiry is the only thing it affects: never a
	// question, score or suggestion (US-13).
	Now func() time.Time
	// NewID makes session IDs.
	NewID func() (string, error)
}

// NewService returns a Service over store and bank with the real clock and
// random IDs.
func NewService(store Store, bank *quiz.Bank) *Service {
	return &Service{Store: store, Bank: bank, Now: time.Now, NewID: NewID}
}

// Start creates a new, empty session and returns its first step.
func (s *Service) Start(ctx context.Context) (State, error) {
	id, err := s.NewID()
	if err != nil {
		return State{}, err
	}
	if !ValidID(id) {
		return State{}, fmt.Errorf("generated session ID %q is malformed", id)
	}
	sess := Session{
		ID:             id,
		ScoringVersion: quiz.ScoringVersion,
		Version:        1,
		ExpiresAt:      s.Now().Add(TTL).Truncate(time.Second),
	}
	if err := s.Store.Create(ctx, sess); err != nil {
		// ErrExists included: a collision is our problem, not the client's,
		// so it must not be matched as a client error further up.
		return State{}, fmt.Errorf("creating session: %v", err)
	}
	return State{SessionID: id, Step: quiz.NewRun(s.Bank).Step()}, nil
}

// Load returns the live session with id and its run, rebuilt from the stored
// answers. It returns ErrNotFound when id is malformed, unknown or expired;
// an expired session is refused even if storage has not deleted it yet.
//
// Stored answers the bank refuses (a tampered or outdated record) are an
// internal error, not ErrNotFound and not the quiz error ResumeRun returns:
// the client did nothing wrong in this request.
func (s *Service) Load(ctx context.Context, id string) (Session, *quiz.Run, error) {
	if !ValidID(id) {
		return Session{}, nil, ErrNotFound
	}
	sess, err := s.Store.Get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return Session{}, nil, ErrNotFound
	}
	if err != nil {
		return Session{}, nil, fmt.Errorf("loading session: %v", err)
	}
	if sess.ID != id {
		return Session{}, nil, fmt.Errorf("store returned session %q for %q", sess.ID, id)
	}
	if sess.Expired(s.Now()) {
		return Session{}, nil, ErrNotFound
	}
	run, err := quiz.ResumeRun(s.Bank, sess.Answers)
	if err != nil {
		return Session{}, nil, fmt.Errorf("session %s has unusable answers: %v", id, err)
	}
	return sess, run, nil
}

// State returns the step a returning client should show for session id: the
// current question, or done when every question is answered (US-04).
func (s *Service) State(ctx context.Context, id string) (State, error) {
	sess, run, err := s.Load(ctx, id)
	if err != nil {
		return State{}, err
	}
	return State{SessionID: sess.ID, Step: run.Step()}, nil
}
