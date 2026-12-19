package quiz

import (
	"errors"
	"fmt"
)

// Errors returned when an answer is refused. The run is unchanged after any
// of them. Callers match them with errors.Is; api.ErrorFor maps them to 4xx
// responses (US-11), so a new one must be mapped there too.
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

// ResumeRun rebuilds a run from answers stored earlier, in the order they were
// given. Stored data is checked, not trusted, so a tampered or outdated
// record is refused: every answer must be to a known question, answered once,
// with one of its options, and on the path the answers before it lead to
// (a follow-up only after its trigger was given a value that shows it).
//
// It accepts what Submit and Change can produce. Without a change that is
// exactly the answers Submit would take one after the other. A change (US-18)
// can open a gap: a new follow-up of the changed answer is still to be asked
// while answers to later questions on the path are kept, so an answer after
// a gap is accepted if its question is on the path.
func ResumeRun(bank *Bank, answers []Answer) (*Run, error) {
	r := NewRun(bank)
	for i, a := range answers {
		if err := r.restore(a); err != nil {
			return nil, fmt.Errorf("stored answer %d (%q): %w", i, a.QuestionID, err)
		}
	}
	return r, nil
}

// restore appends a stored answer after checking it as ResumeRun describes.
func (r *Run) restore(a Answer) error {
	if r.Done() {
		return ErrFinished
	}
	q, ok := r.bank.Question(a.QuestionID)
	if !ok {
		return fmt.Errorf("%w: unknown question", ErrNotCurrentQuestion)
	}
	if r.indexOf(a.QuestionID) >= 0 {
		return fmt.Errorf("%w: answered twice", ErrNotCurrentQuestion)
	}
	if !r.onPath(q) {
		return fmt.Errorf("%w: not on the path of the answers before it", ErrNotCurrentQuestion)
	}
	if !r.onlyGapsBefore(r.bank.index[q.ID]) {
		return fmt.Errorf("%w: skips a question", ErrNotCurrentQuestion)
	}
	if !hasOption(q, a.Value) {
		return fmt.Errorf("%w: %q", ErrInvalidOption, a.Value)
	}
	r.answers = append(r.answers, a)
	return nil
}

// onlyGapsBefore reports whether every question still to be asked before
// bank index end is a gap a change can leave (US-18): a follow-up, which
// states only leaves open when its trigger shows it or is open itself. An
// open plain question before end means an answer at end would skip it.
func (r *Run) onlyGapsBefore(end int) bool {
	for i, st := range r.states()[:end] {
		if st == stateOpen && r.bank.questions[i].ShowIf == nil {
			return false
		}
	}
	return true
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

// Answers returns the answers given so far, in the order they were given:
// what is stored. A changed answer keeps its place (US-18).
func (r *Run) Answers() []Answer {
	return append([]Answer(nil), r.answers...)
}

// Progress returns how far the user is. Total is the length of the path the
// user is on as far as it is known now: a follow-up counts until an answer
// rules it out. So Total never grows while questions are answered, it can
// only shrink when a branch is not taken, and it equals Answered once the run
// is done. Only changing an answer (US-18) can make it grow again.
func (r *Run) Progress() Progress {
	_, remaining := r.plan()
	return Progress{Answered: len(r.answers), Total: len(r.answers) + remaining}
}

// nextIndex is the bank index of the next question to ask, or -1 when the
// run is finished.
func (r *Run) nextIndex() int {
	next, _ := r.plan()
	return next
}

// plan is the single place that decides question order and branching
// (US-03). It returns the bank index of the next question to ask (-1 when the
// run is finished) and how many questions are still to be asked, counting
// follow-ups whose trigger is not answered yet.
func (r *Run) plan() (next, remaining int) {
	next = -1
	for i, st := range r.states() {
		if st != stateOpen {
			continue
		}
		if next < 0 {
			next = i
		}
		remaining++
	}
	return next, remaining
}

// questionState is where one bank question stands in a run.
type questionState uint8

const (
	// stateOpen: on the path (as far as is known) and not answered yet.
	stateOpen questionState = iota
	// stateAnswered: answered; every answer is on the path.
	stateAnswered
	// stateSkipped: off the path, so never asked.
	stateSkipped
)

// states walks the bank in order and gives the state of every question, by
// bank index.
//
// A question is skipped when its trigger was answered with a value that does
// not trigger it, or when its trigger was itself skipped. Because a trigger
// always comes earlier in the bank, it is decided before its follow-up is
// reached. The walk follows bank order and only looks values up in maps, so
// it is deterministic (US-13).
func (r *Run) states() []questionState {
	given := r.given()
	out := make([]questionState, len(r.bank.questions))
	for i, q := range r.bank.questions {
		if _, ok := given[q.ID]; ok {
			out[i] = stateAnswered
			continue
		}
		if c := q.ShowIf; c != nil {
			v, answered := given[c.QuestionID]
			if out[r.bank.index[c.QuestionID]] == stateSkipped || (answered && !c.accepts(v)) {
				out[i] = stateSkipped
			}
		}
	}
	return out
}

// given maps every answered question to its value.
func (r *Run) given() map[string]string {
	given := make(map[string]string, len(r.answers))
	for _, a := range r.answers {
		given[a.QuestionID] = a.Value
	}
	return given
}

// onPath reports whether q may be answered after r's answers: it is not a
// follow-up, or its trigger was answered with a value that shows it. A
// trigger that was not answered (skipped, or still to be asked) does not.
func (r *Run) onPath(q Question) bool {
	c := q.ShowIf
	if c == nil {
		return true
	}
	i := r.indexOf(c.QuestionID)
	return i >= 0 && c.accepts(r.answers[i].Value)
}

// indexOf is the position of questionID's answer in r.answers, or -1.
func (r *Run) indexOf(questionID string) int {
	for i, a := range r.answers {
		if a.QuestionID == questionID {
			return i
		}
	}
	return -1
}

// inBankOrder returns the answers in the order of the bank, which is the
// order the questions are shown in. Results are computed from it, so they
// depend on the answers alone, never on the order they were given or
// changed in (US-13, US-18). Without a change the two orders are the same.
func (r *Run) inBankOrder() []Answer {
	given := r.given()
	out := make([]Answer, 0, len(r.answers))
	for _, q := range r.bank.questions {
		if v, ok := given[q.ID]; ok {
			out = append(out, Answer{QuestionID: q.ID, Value: v})
		}
	}
	return out
}

// Progress is how far a user is through the quiz, e.g. "4 / 10".
type Progress struct {
	// Answered is how many questions have been answered.
	Answered int `json:"answered"`
	// Total is how many questions the user's path has.
	Total int `json:"total"`
}
