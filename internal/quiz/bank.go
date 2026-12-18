package quiz

import "fmt"

// Bank is an immutable, validated, ordered set of questions.
//
// The question order is the order questions are asked in. Accessors return
// copies, so no caller can change the bank after it is built.
type Bank struct {
	questions []Question
	index     map[string]int
}

// NewBank validates qs and builds a bank from them. It fails if any question
// is malformed or two questions share an ID.
func NewBank(qs []Question) (*Bank, error) {
	if len(qs) == 0 {
		return nil, fmt.Errorf("bank has no questions")
	}
	b := &Bank{
		questions: make([]Question, len(qs)),
		index:     make(map[string]int, len(qs)),
	}
	for i, q := range qs {
		if err := q.Validate(); err != nil {
			return nil, err
		}
		if _, dup := b.index[q.ID]; dup {
			return nil, fmt.Errorf("duplicate question ID %q", q.ID)
		}
		if err := b.checkCondition(q); err != nil {
			return nil, err
		}
		b.index[q.ID] = i
		b.questions[i] = cloneQuestion(q)
	}
	return b, nil
}

// checkCondition checks q's condition against the questions already added,
// which are exactly the questions asked before q. A trigger that comes later
// could never be answered in time, and since a question can only refer back,
// conditions can never form a cycle.
func (b *Bank) checkCondition(q Question) error {
	c := q.ShowIf
	if c == nil {
		return nil
	}
	i, ok := b.index[c.QuestionID]
	if !ok {
		return fmt.Errorf("question %q: condition refers to %q, which is not an earlier question", q.ID, c.QuestionID)
	}
	trigger := b.questions[i]
	for _, v := range c.Values {
		if _, ok := trigger.Option(v); !ok {
			return fmt.Errorf("question %q: condition value %q is not an option of %q", q.ID, v, trigger.ID)
		}
	}
	if len(c.Values) == len(trigger.Options) {
		return fmt.Errorf("question %q: condition accepts every answer to %q, so it never skips anything", q.ID, trigger.ID)
	}
	return nil
}

// Len is the number of questions in the bank.
func (b *Bank) Len() int { return len(b.questions) }

// Questions returns every question, in order.
func (b *Bank) Questions() []Question {
	out := make([]Question, len(b.questions))
	for i, q := range b.questions {
		out[i] = cloneQuestion(q)
	}
	return out
}

// Question returns the question with the given ID.
func (b *Bank) Question(id string) (Question, bool) {
	i, ok := b.index[id]
	if !ok {
		return Question{}, false
	}
	return cloneQuestion(b.questions[i]), true
}

// InArea returns the questions of one area, in order.
func (b *Bank) InArea(a Area) []Question {
	var out []Question
	for _, q := range b.questions {
		if q.Area == a {
			out = append(out, cloneQuestion(q))
		}
	}
	return out
}
