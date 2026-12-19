package quiz

// Step is everything the client is told about a run at one moment: either the
// one question to answer now, or that the quiz is finished (US-10). Going
// back (US-18), it can also be an answered question, shown again with the
// user's answer (Run.Review).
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
	// Back is the ID of the answered question a Back button shows (US-18):
	// the one before Question on the path, or the last one when Done. It is
	// empty on the first question. It names a question the user has already
	// seen and answered, nothing more.
	Back string `json:"back,omitempty"`
}

// ClientQuestion is a question as the client sees it.
type ClientQuestion struct {
	ID      string         `json:"id"`
	Kind    Kind           `json:"kind"`
	Text    string         `json:"text"`
	Options []ClientOption `json:"options"`
	// Answer is the option value the user gave, when an answered question is
	// shown again (US-18); empty for a question still to answer. It is the
	// user's own answer, never its points or tags.
	Answer string `json:"answer,omitempty"`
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
	i := r.nextIndex()
	if i < 0 {
		s.Done = true
		s.Back = r.answeredBefore(r.bank.Len())
		return s
	}
	s.Question = clientQuestion(r.bank.questions[i])
	s.Back = r.answeredBefore(i)
	return s
}

// answeredBefore is the ID of the last answered question before bank index
// end, in bank order, or "" if there is none.
func (r *Run) answeredBefore(end int) string {
	states := r.states()
	for i := end - 1; i >= 0; i-- {
		if states[i] == stateAnswered {
			return r.bank.questions[i].ID
		}
	}
	return ""
}

func clientQuestion(q Question) *ClientQuestion {
	opts := make([]ClientOption, len(q.Options))
	for i, o := range q.Options {
		opts[i] = ClientOption{Value: o.Value, Label: o.Label}
	}
	return &ClientQuestion{ID: q.ID, Kind: q.Kind, Text: q.Text, Options: opts}
}
