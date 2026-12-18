package quiz

import (
	"errors"
	"fmt"
)

// Errors returned when an answer is refused. The run is unchanged after any
// of them. Callers match them with errors.Is; the HTTP layer maps them to 4xx
// responses (US-11).
var (
	// ErrNotCurrentQuestion means the answer is for a question other than the
	// one the server is asking now: an unknown ID, a later question (skipping
	// ahead) or one that was already answered.
	ErrNotCurrentQuestion = errors.New("not the current question")
	// ErrInvalidOption means the value is not one of the question's options.
	ErrInvalidOption = errors.New("not a valid option for this question")
	// ErrFinished means the run has no more questions to answer.
	ErrFinished = errors.New("the quiz is already finished")
)

// Answer is one recorded answer. A run's answers are kept in the order they
// were given, which is the order the questions were asked.
type Answer struct {
	QuestionID string
	Value      string
}

// Run is one user's way through the quiz. The server alone decides which
// question comes next (US-10): the only way to move forward is to answer the
// current question, so the client cannot pick a question or skip ahead.
//
// A Run is not safe for concurrent use; the storage layer serialises writes
// to a session (US-12).
type Run struct {
	bank    *Bank
	answers []Answer
}

// NewRun starts a run at the first question of bank.
func NewRun(bank *Bank) *Run {
	return &Run{bank: bank}
}

// ResumeRun rebuilds a run from answers stored earlier. Each answer is replayed
// through Submit, so stored data is checked by the same rules as live answers
// and a tampered or outdated record is refused instead of trusted.
func ResumeRun(bank *Bank, answers []Answer) (*Run, error) {
	r := NewRun(bank)
	for i, a := range answers {
		if err := r.Submit(a.QuestionID, a.Value); err != nil {
			return nil, fmt.Errorf("stored answer %d (%q): %w", i, a.QuestionID, err)
		}
	}
	return r, nil
}

// Current returns the question the user must answer now. ok is false when the
// run is finished.
func (r *Run) Current() (q Question, ok bool) {
	i := r.nextIndex()
	if i < 0 {
		return Question{}, false
	}
	return cloneQuestion(r.bank.questions[i]), true
}

// Done reports whether every question on the user's path has been answered.
func (r *Run) Done() bool { return r.nextIndex() < 0 }

// Submit records value as the answer to questionID and moves to the next
// question. It fails, leaving the run unchanged, if the run is finished, if
// questionID is not the current question, or if value is not one of its
// options.
func (r *Run) Submit(questionID, value string) error {
	cur, ok := r.Current()
	if !ok {
		return ErrFinished
	}
	if questionID != cur.ID {
		return fmt.Errorf("%w: got %q, expected %q", ErrNotCurrentQuestion, questionID, cur.ID)
	}
	if _, ok := cur.Option(value); !ok {
		return fmt.Errorf("%w: %q for question %q", ErrInvalidOption, value, cur.ID)
	}
	r.answers = append(r.answers, Answer{QuestionID: questionID, Value: value})
	return nil
}

// Answers returns the answers given so far, in order.
func (r *Run) Answers() []Answer {
	return append([]Answer(nil), r.answers...)
}

// Progress returns how far the user is. Total is the length of the path the
// user is on; once branching exists (US-03) it can change as answers come in.
func (r *Run) Progress() Progress {
	return Progress{Answered: len(r.answers), Total: len(r.answers) + r.remaining()}
}

// nextIndex is the bank index of the next question to ask, or -1 when the
// run is finished. It is the single place that decides question order:
// branching (US-03) plugs in here.
func (r *Run) nextIndex() int {
	answered := make(map[string]bool, len(r.answers))
	for _, a := range r.answers {
		answered[a.QuestionID] = true
	}
	for i, q := range r.bank.questions {
		if !answered[q.ID] {
			return i
		}
	}
	return -1
}

// remaining counts the questions still to be asked on the current path.
func (r *Run) remaining() int {
	return len(r.bank.questions) - len(r.answers)
}

// Progress is how far a user is through the quiz, e.g. "4 / 10".
type Progress struct {
	// Answered is how many questions have been answered.
	Answered int `json:"answered"`
	// Total is how many questions the user's path has.
	Total int `json:"total"`
}
