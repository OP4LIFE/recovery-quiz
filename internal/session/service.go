package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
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

// writeAttempts bounds how often Answer reads and writes again after a
// conflicting write. A conflict means another request for the same session
// won in between; every win adds an answer, so a few attempts settle any
// real double-submit, and a store that keeps conflicting cannot loop forever.
const writeAttempts = 5

// Answer records value as the answer to questionID in session id and returns
// the step the client should show next. It is safe to repeat and to run
// concurrently (US-12):
//
//   - the same answer to an already answered question returns the same state
//     the first request got, and stores nothing;
//   - a different answer to it is quiz.ErrAnswerConflict;
//   - any other answer goes through quiz.Run.Submit, and its errors are
//     returned as they are (the client's fault, a 4xx).
//
// The new answers are written with Store.Update, conditional on the version
// that was read. If another request wrote the session in between, the write
// is refused and Answer starts again from a fresh read, where that request's
// answer is now visible: an identical one makes this a repeat, a different
// one a conflict. So two requests can never both advance the quiz, whatever
// their timing.
func (s *Service) Answer(ctx context.Context, id, questionID, value string) (State, error) {
	for range writeAttempts {
		sess, run, err := s.Load(ctx, id)
		if err != nil {
			return State{}, err
		}
		step, repeat, err := run.Repeat(questionID, value)
		if err != nil {
			return State{}, err
		}
		if repeat {
			return State{SessionID: id, Step: step}, nil
		}
		if err := run.Submit(questionID, value); err != nil {
			return State{}, err
		}
		err = s.Store.Update(ctx, id, sess.Version, run.Answers())
		if errors.Is(err, ErrConflict) {
			continue
		}
		if err != nil {
			return State{}, fmt.Errorf("saving answer: %v", err)
		}
		return State{SessionID: id, Step: run.Step()}, nil
	}
	return State{}, fmt.Errorf("saving answer: %d conflicting writes in a row", writeAttempts)
}

// Review returns the step that shows answered question questionID of session
// id again, with the user's answer (US-18): what a Back button shows. It
// stores nothing; quiz.ErrNotAnswered if the question has no answer.
func (s *Service) Review(ctx context.Context, id, questionID string) (State, error) {
	_, run, err := s.Load(ctx, id)
	if err != nil {
		return State{}, err
	}
	step, err := run.Review(questionID)
	if err != nil {
		return State{}, err
	}
	return State{SessionID: id, Step: step}, nil
}

// Change replaces the answer to questionID in session id with value (US-18)
// and returns the step that follows that question (quiz.Run.After): the
// next answered question shown again, or the question to answer now, or
// done. Answers to questions that no longer apply are dropped by the run.
//
// It is idempotent: changing an answer to the value it has stores nothing
// and returns the same step, so the same change sent twice gets the same
// response. Like Answer, the write is conditional on the version read and
// is retried from a fresh read when another request wrote in between, so
// concurrent changes and answers never overwrite each other unseen: each
// one is applied to the answers the last winner stored.
//
// Errors are the run's: quiz.ErrNotAnswered if questionID has no answer (it
// may have been dropped by a concurrent change), quiz.ErrInvalidOption if
// value is not one of its options.
func (s *Service) Change(ctx context.Context, id, questionID, value string) (State, error) {
	for range writeAttempts {
		sess, run, err := s.Load(ctx, id)
		if err != nil {
			return State{}, err
		}
		before := run.Answers()
		if err := run.Change(questionID, value); err != nil {
			return State{}, err
		}
		step, err := run.After(questionID)
		if err != nil {
			return State{}, fmt.Errorf("step after a change: %v", err)
		}
		if slices.Equal(before, run.Answers()) {
			return State{SessionID: id, Step: step}, nil
		}
		err = s.Store.Update(ctx, id, sess.Version, run.Answers())
		if errors.Is(err, ErrConflict) {
			continue
		}
		if err != nil {
			return State{}, fmt.Errorf("saving changed answer: %v", err)
		}
		return State{SessionID: id, Step: step}, nil
	}
	return State{}, fmt.Errorf("saving changed answer: %d conflicting writes in a row", writeAttempts)
}

// Result returns the result of finished session id, computed from its stored
// answers with the scoring version stored in it, never the current one
// (US-13). It is quiz.ErrNotFinished while questions remain, and
// quiz.ErrUnsupportedScoringVersion if this build no longer computes the
// session's version.
func (s *Service) Result(ctx context.Context, id string) (quiz.Result, error) {
	sess, run, err := s.Load(ctx, id)
	if err != nil {
		return quiz.Result{}, err
	}
	return run.Result(sess.ScoringVersion)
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
