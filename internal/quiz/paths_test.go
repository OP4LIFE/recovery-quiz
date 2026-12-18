package quiz

import (
	"strings"
	"testing"
)

// path is one complete way through the quiz: the answers given and the steps
// the client saw (one before each answer, plus the final done step).
type path struct {
	answers []Answer
	steps   []Step
}

// questionIDs is the sequence of questions asked on p.
func (p path) questionIDs() []string {
	ids := make([]string, len(p.answers))
	for i, a := range p.answers {
		ids[i] = a.QuestionID
	}
	return ids
}

func (p path) String() string { return strings.Join(p.questionIDs(), " → ") }

// answerTo returns the answer given to id on p.
func (p path) answerTo(id string) (string, bool) {
	for _, a := range p.answers {
		if a.QuestionID == id {
			return a.Value, true
		}
	}
	return "", false
}

// allPaths returns every distinct way through bank, by depth-first search
// through live runs, so it exercises the same code a user does.
//
// Every option of a question that some condition refers to (a trigger) is
// tried. For any other question only the first option is tried: no condition
// reads its answer, so the choice cannot change which questions follow. This
// keeps the search small while still reaching every question sequence and
// every trigger answer.
func allPaths(t *testing.T, bank *Bank) []path {
	t.Helper()
	triggers := make(map[string]bool)
	for _, q := range bank.Questions() {
		if q.ShowIf != nil {
			triggers[q.ShowIf.QuestionID] = true
		}
	}

	var out []path
	var visit func(answers []Answer, steps []Step)
	visit = func(answers []Answer, steps []Step) {
		if len(answers) > bank.Len() {
			t.Fatalf("path longer than the bank: %v", answers)
		}
		r, err := ResumeRun(bank, answers)
		if err != nil {
			t.Fatalf("replaying %v: %v", answers, err)
		}
		s := r.Step()
		steps = append(steps[:len(steps):len(steps)], s)
		if s.Done {
			out = append(out, path{answers: answers, steps: steps})
			return
		}
		q, _ := r.Current()
		opts := q.Options
		if !triggers[q.ID] {
			opts = opts[:1]
		}
		for _, o := range opts {
			next := append(answers[:len(answers):len(answers)], Answer{QuestionID: q.ID, Value: o.Value})
			visit(next, steps)
		}
	}
	visit(nil, nil)
	return out
}
