package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"recoveryquiz/internal/quiz"
)

// State is what the client is told about a session: its ID, its language
// (US-20) and the step to show now (the current question, or done), with
// its texts in that language. It is the body of POST /sessions and
// GET /sessions/{id}:
//
//	{"sessionId":"...","language":"en","done":false,"question":{...},"progress":{"answered":0,"total":10}}
type State struct {
	SessionID string        `json:"sessionId"`
	Language  quiz.Language `json:"language"`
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

// Start creates a new, empty session in language lang and returns its first
// step (US-20: the language is chosen once, here, and kept). lang must be
// one of quiz.Languages; anything else is quiz.ErrUnknownLanguage and
// nothing is stored.
func (s *Service) Start(ctx context.Context, lang quiz.Language) (State, error) {
	if _, err := quiz.ParseLanguage(string(lang)); err != nil {
		return State{}, err
	}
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
		Language:       lang,
		Version:        1,
		ExpiresAt:      s.Now().Add(TTL).Truncate(time.Second),
	}
	if err := s.Store.Create(ctx, sess); err != nil {
		// ErrExists included: a collision is our problem, not the client's,
		// so it must not be matched as a client error further up.
		return State{}, fmt.Errorf("creating session: %v", err)
	}
	return s.state(sess, quiz.NewRun(s.Bank).Step()), nil
}

// language is the language of sess: the one it stored, or
// quiz.DefaultLanguage for a session from before US-20. A stored code this
// build does not know is an internal error, like answers the bank refuses,
// never quiz.ErrUnknownLanguage: the client did nothing wrong.
func language(sess Session) (quiz.Language, error) {
	if sess.Language == "" {
		return quiz.DefaultLanguage, nil
	}
	l, err := quiz.ParseLanguage(string(sess.Language))
	if err != nil {
		return "", fmt.Errorf("session %s has an unusable language: %v", sess.ID, err)
	}
	return l, nil
}

// state is what the client is told: step in the session's language (Load
// has checked that it is a known one).
func (s *Service) state(sess Session, step quiz.Step) State {
	l, _ := language(sess)
	return State{SessionID: sess.ID, Language: l, Step: s.Bank.LocalizeStep(step, l)}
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
	if _, err := language(sess); err != nil {
		return Session{}, nil, err
	}
	// A session of a retired scoring version may hold answers today's bank
	// no longer accepts (v1 asked everyone about soreness after training),
	// and its result can never be computed. It is refused before ResumeRun,
	// as a 410 the client starts over from, never a 500.
	if sess.ScoringVersion != quiz.ScoringVersion {
		return Session{}, nil, fmt.Errorf("%w: %q", quiz.ErrUnsupportedScoringVersion, sess.ScoringVersion)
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
			return s.state(sess, step), nil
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
		return s.state(sess, run.Step()), nil
	}
	return State{}, fmt.Errorf("saving answer: %d conflicting writes in a row", writeAttempts)
}

// Review returns the step that shows answered question questionID of session
// id again, with the user's answer (US-18): what a Back button shows. It
// stores nothing; quiz.ErrNotAnswered if the question has no answer.
func (s *Service) Review(ctx context.Context, id, questionID string) (State, error) {
	sess, run, err := s.Load(ctx, id)
	if err != nil {
		return State{}, err
	}
	step, err := run.Review(questionID)
	if err != nil {
		return State{}, err
	}
	return s.state(sess, step), nil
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
			return s.state(sess, step), nil
		}
		err = s.Store.Update(ctx, id, sess.Version, run.Answers())
		if errors.Is(err, ErrConflict) {
			continue
		}
		if err != nil {
			return State{}, fmt.Errorf("saving changed answer: %v", err)
		}
		return s.state(sess, step), nil
	}
	return State{}, fmt.Errorf("saving changed answer: %d conflicting writes in a row", writeAttempts)
}

// Result returns the result of finished session id, computed from its stored
// answers with the scoring version stored in it, never the current one
// (US-13), and its texts in the session's language (US-20), which never
// changes a score or a suggestion. It is quiz.ErrNotFinished while
// questions remain, and quiz.ErrUnsupportedScoringVersion if this build no
// longer computes the session's version.
func (s *Service) Result(ctx context.Context, id string) (quiz.Result, error) {
	sess, run, err := s.Load(ctx, id)
	if err != nil {
		return quiz.Result{}, err
	}
	res, err := run.Result(sess.ScoringVersion)
	if err != nil {
		return quiz.Result{}, err
	}
	l, _ := language(sess)
	return s.Bank.LocalizeResult(res, l), nil
}

// State returns the step a returning client should show for session id: the
// current question, or done when every question is answered (US-04).
func (s *Service) State(ctx context.Context, id string) (State, error) {
	sess, run, err := s.Load(ctx, id)
	if err != nil {
		return State{}, err
	}
	return s.state(sess, run.Step()), nil
}
