package quiz

import (
	"errors"
	"fmt"
)

// ErrNotAnswered means a question was to be shown again or changed (US-18),
// but it has no answer in the run: it is unknown, still to be asked, or off
// the path. The run is unchanged.
var ErrNotAnswered = errors.New("the question has not been answered")

// Change replaces the answer to questionID, which must have been answered,
// with value (US-18). It is a separate action from Submit: Submit never
// changes an answer (US-12).
//
// The changed answer keeps its place and the branching is decided again:
// every later answer whose question is still on the path is kept, and every
// answer to a question that no longer applies (a follow-up the new value
// does not trigger, and its own follow-ups) is dropped. A follow-up the new
// value does trigger becomes a question to ask, so a finished run can be
// unfinished again until it is answered. Changing an answer to the value it
// has changes nothing, so a change sent twice has the same effect as once.
//
// It fails, leaving the run unchanged, with ErrNotAnswered if questionID has
// no answer, or ErrInvalidOption if value is not one of its options.
func (r *Run) Change(questionID, value string) error {
	k := r.indexOf(questionID)
	if k < 0 {
		return fmt.Errorf("%w: %q", ErrNotAnswered, questionID)
	}
	q, _ := r.bank.Question(questionID) // only known questions are answered
	if !hasOption(q, value) {
		return fmt.Errorf("%w: %q for question %q", ErrInvalidOption, value, questionID)
	}
	changed := append([]Answer(nil), r.answers...)
	changed[k].Value = value
	// Replay in the order given: a trigger always comes before its
	// follow-ups, so each answer is checked against the kept ones before it.
	kept := &Run{bank: r.bank}
	for _, a := range changed {
		if q, _ := r.bank.Question(a.QuestionID); kept.onPath(q) {
			kept.answers = append(kept.answers, a)
		}
	}
	r.answers = kept.answers
	return nil
}

// Review returns the step that shows answered question questionID again,
// with the user's answer in Question.Answer (US-18). Its Back is the answered
// question before it, and its progress counts the answered questions before
// it. It never changes the run; ErrNotAnswered if questionID has no answer.
func (r *Run) Review(questionID string) (Step, error) {
	k := r.indexOf(questionID)
	if k < 0 {
		return Step{}, fmt.Errorf("%w: %q", ErrNotAnswered, questionID)
	}
	return r.reviewAt(r.bank.index[questionID]), nil
}

// reviewAt is Review for the answered question at bank index i.
func (r *Run) reviewAt(i int) Step {
	states := r.states()
	before := 0
	for _, st := range states[:i] {
		if st == stateAnswered {
			before++
		}
	}
	q := clientQuestion(r.bank.questions[i])
	q.Answer = r.answers[r.indexOf(q.ID)].Value
	return Step{
		Question: q,
		Progress: Progress{Answered: before, Total: r.Progress().Total},
		Back:     r.answeredBefore(i),
	}
}

// After returns the step that follows answered question questionID on the
// path, which is what the client shows after it changed (or kept) that
// answer (US-18): the next question on the path if it is answered, shown
// again with its answer (Review), so the user can step forward through
// what they answered; otherwise the step to show now (Step), the question
// to answer or done. It never changes the run; ErrNotAnswered if questionID
// has no answer.
func (r *Run) After(questionID string) (Step, error) {
	if r.indexOf(questionID) < 0 {
		return Step{}, fmt.Errorf("%w: %q", ErrNotAnswered, questionID)
	}
	states := r.states()
	for i := r.bank.index[questionID] + 1; i < len(states); i++ {
		switch states[i] {
		case stateAnswered:
			return r.reviewAt(i), nil
		case stateOpen:
			return r.Step(), nil
		}
	}
	return r.Step(), nil
}
