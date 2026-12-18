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
		b.index[q.ID] = i
		b.questions[i] = cloneQuestion(q)
	}
	return b, nil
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
