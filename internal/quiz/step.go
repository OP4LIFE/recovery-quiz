package quiz

// Step is everything the client is told about a run at one moment: either the
// one question to answer now, or that the quiz is finished (US-10).
//
// It is the only shape in which questions leave the server. It carries no
// points, tags, other questions or branching rules, so the scoring and the
// question order stay in the Go backend and cannot be read or bypassed by the
// client.
type Step struct {
	// Done is true when every question has been answered; Question is then nil.
	Done     bool            `json:"done"`
	Question *ClientQuestion `json:"question,omitempty"`
	Progress Progress        `json:"progress"`
}

// ClientQuestion is a question as the client sees it.
type ClientQuestion struct {
	ID      string         `json:"id"`
	Kind    Kind           `json:"kind"`
	Text    string         `json:"text"`
	Options []ClientOption `json:"options"`
}

// ClientOption is an answer option as the client sees it: what to show and
// what to send back, nothing about how it scores.
type ClientOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Step returns what the client should show now.
func (r *Run) Step() Step {
	s := Step{Progress: r.Progress()}
	q, ok := r.Current()
	if !ok {
		s.Done = true
		return s
	}
	s.Question = clientQuestion(q)
	return s
}

func clientQuestion(q Question) *ClientQuestion {
	opts := make([]ClientOption, len(q.Options))
	for i, o := range q.Options {
		opts[i] = ClientOption{Value: o.Value, Label: o.Label}
	}
	return &ClientQuestion{ID: q.ID, Kind: q.Kind, Text: q.Text, Options: opts}
}
