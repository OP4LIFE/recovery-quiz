package quiz

import (
	"errors"
	"fmt"
)

// ErrAnswerConflict means the question was already answered with a different
// value (US-12). The first answer stands: an answer is never changed by
// answering again, only by the separate Change (US-18). The run is unchanged.
var ErrAnswerConflict = errors.New("the question was already answered with a different value")

// Repeat handles an answer to a question that may have been answered already
// (US-12): a double-click, or a request retried after a lost response. It
// never changes the run.
//
//   - questionID was answered with value: it returns the step the answers up
//     to and including that one lead to, and true, and the quiz does not move
//     twice. Without a change (US-18) that is the very same response the
//     original got. After a change it is where those answers lead now: a
//     changed earlier answer may have opened a follow-up, which a retried
//     request must then be sent to (TestRepeatAfterChangeGoesToTheGap).
//   - questionID was answered with another value: ErrAnswerConflict, or
//     ErrInvalidOption if value is not an option of that question at all.
//   - questionID was not answered: false and nil. The answer is new, and
//     Submit decides it.
//
// The step after an earlier answer is recomputed from the stored answers up
// to it, never from anything remembered, so it is deterministic (US-13).
func (r *Run) Repeat(questionID, value string) (Step, bool, error) {
	for i, a := range r.answers {
		if a.QuestionID != questionID {
			continue
		}
		if a.Value == value {
			then := &Run{bank: r.bank, answers: r.answers[: i+1 : i+1]}
			return then.Step(), true, nil
		}
		if q, ok := r.bank.Question(questionID); !ok || !hasOption(q, value) {
			return Step{}, false, fmt.Errorf("%w: %q for question %q", ErrInvalidOption, value, questionID)
		}
		return Step{}, false, fmt.Errorf("%w: question %q", ErrAnswerConflict, questionID)
	}
	return Step{}, false, nil
}

func hasOption(q Question, value string) bool {
	_, ok := q.Option(value)
	return ok
}
