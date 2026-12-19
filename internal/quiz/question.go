// Package quiz holds the domain core of the recovery quiz: the question bank,
// branching, and (in later stories) validation, scoring and suggestions.
//
// The package has no AWS or HTTP dependencies, so it can be tested on its own.
package quiz

import (
	"errors"
	"fmt"
	"strconv"
)

// Area is one of the four areas the quiz scores.
type Area string

const (
	AreaSleep     Area = "sleep"
	AreaTraining  Area = "training"
	AreaWellbeing Area = "wellbeing"
	AreaStress    Area = "stress"
)

// Areas lists every area in a fixed order. Code that walks the areas must use
// this slice, never a map, so the output order is deterministic (US-13).
var Areas = []Area{AreaSleep, AreaTraining, AreaWellbeing, AreaStress}

// Valid reports whether a is one of the known areas.
func (a Area) Valid() bool {
	for _, known := range Areas {
		if a == known {
			return true
		}
	}
	return false
}

// Kind is how a question is answered. There is deliberately no free-text kind:
// every answer is one of a fixed set of option values, so it is quick to give
// and trivial to validate (US-02, US-11).
type Kind string

const (
	// KindSingleChoice is a pick-one list of labelled options.
	KindSingleChoice Kind = "single_choice"
	// KindScale is a 1..N rating; option values are "1", "2", ... "N" in order.
	KindScale Kind = "scale"
)

// Scale bounds: below 3 points a scale is just a yes/no, above 7 it is slow to answer.
const (
	minScalePoints = 3
	maxScalePoints = 7
)

// Tag marks an answer as a trigger for a suggestion (US-08).
type Tag string

// Option is one allowed answer to a question.
type Option struct {
	// Value is what the client sends back. It is stored in the session, so
	// it must stay stable once released.
	Value string
	// Label is the text shown to the user, in English; LabelSL is the same
	// label in Slovenian (US-20, see LabelIn).
	Label   string
	LabelSL string
	// Points is this answer's contribution to the area score; higher is better.
	Points int
	// Tags trigger suggestions when this option is chosen.
	Tags []Tag
}

// Condition makes a question a follow-up (US-03): it is asked only when an
// earlier question was answered with one of Values.
//
// A follow-up whose trigger question was itself skipped is skipped too, so
// branches can be chained.
type Condition struct {
	// QuestionID is the earlier question whose answer decides.
	QuestionID string
	// Values are the answers to QuestionID that trigger the follow-up, in a
	// fixed order.
	Values []string
}

// accepts reports whether value is one of the triggering answers.
func (c Condition) accepts(value string) bool {
	for _, v := range c.Values {
		if v == value {
			return true
		}
	}
	return false
}

// Question is one quiz question. Its ID is stored in sessions, so it must
// stay stable once released.
type Question struct {
	ID   string
	Area Area
	Kind Kind
	// Text is the question in English; TextSL is the same question in
	// Slovenian (US-20, see TextIn). The default bank has both for every
	// question, and every other text too (a test checks).
	Text   string
	TextSL string
	// Topic is a short name for the question, such as "Sleep per night".
	// A suggestion quotes it with the answer that triggered it (US-08):
	// "Sleep per night: Under 6 hours". The default bank sets it on every
	// question (a test checks); when empty, suggestions quote Text instead.
	Topic string
	// TopicSL is Topic in Slovenian (US-20).
	TopicSL string
	Options []Option
	// ShowIf, when set, asks this question only if an earlier answer
	// triggers it. Nil means the question is always asked. It never leaves
	// the server (US-10).
	ShowIf *Condition
}

// Option returns the option with the given value, if the question has one.
func (q Question) Option(value string) (Option, bool) {
	for _, o := range q.Options {
		if o.Value == value {
			return cloneOption(o), true
		}
	}
	return Option{}, false
}

// MaxPoints is the most points any single answer to q can earn. Area scores
// are computed against it, so it is always > 0 for a validated question.
func (q Question) MaxPoints() int {
	maxPts := 0
	for _, o := range q.Options {
		if o.Points > maxPts {
			maxPts = o.Points
		}
	}
	return maxPts
}

// Validate checks that q is well formed. It does not check anything that
// depends on other questions (such as unique IDs); Bank does that.
func (q Question) Validate() error {
	if q.ID == "" {
		return errors.New("question has an empty ID")
	}
	wrap := func(format string, args ...any) error {
		return fmt.Errorf("question %q: %s", q.ID, fmt.Sprintf(format, args...))
	}
	if q.Text == "" {
		return wrap("empty text")
	}
	if !q.Area.Valid() {
		return wrap("unknown area %q", q.Area)
	}
	if len(q.Options) < 2 {
		return wrap("needs at least 2 options, has %d", len(q.Options))
	}

	seen := make(map[string]bool, len(q.Options))
	for i, o := range q.Options {
		if o.Value == "" {
			return wrap("option %d has an empty value", i)
		}
		if seen[o.Value] {
			return wrap("duplicate option value %q", o.Value)
		}
		seen[o.Value] = true
		if o.Label == "" {
			return wrap("option %q has an empty label", o.Value)
		}
		if o.Points < 0 {
			return wrap("option %q has negative points (%d)", o.Value, o.Points)
		}
		for _, t := range o.Tags {
			if t == "" {
				return wrap("option %q has an empty tag", o.Value)
			}
		}
	}
	if q.MaxPoints() == 0 {
		return wrap("every option scores 0 points, so the question cannot be scored")
	}

	switch q.Kind {
	case KindSingleChoice:
	case KindScale:
		n := len(q.Options)
		if n < minScalePoints || n > maxScalePoints {
			return wrap("scale must have %d-%d points, has %d", minScalePoints, maxScalePoints, n)
		}
		for i, o := range q.Options {
			if want := strconv.Itoa(i + 1); o.Value != want {
				return wrap("scale option %d must have value %q, has %q", i, want, o.Value)
			}
		}
	default:
		return wrap("unknown kind %q", q.Kind)
	}

	if c := q.ShowIf; c != nil {
		if c.QuestionID == "" {
			return wrap("condition names no question")
		}
		if c.QuestionID == q.ID {
			return wrap("condition depends on the question itself")
		}
		if len(c.Values) == 0 {
			return wrap("condition on %q has no values", c.QuestionID)
		}
		seenVal := make(map[string]bool, len(c.Values))
		for _, v := range c.Values {
			if v == "" {
				return wrap("condition on %q has an empty value", c.QuestionID)
			}
			if seenVal[v] {
				return wrap("condition on %q lists %q twice", c.QuestionID, v)
			}
			seenVal[v] = true
		}
	}
	return nil
}

func cloneOption(o Option) Option {
	o.Tags = append([]Tag(nil), o.Tags...)
	return o
}

func cloneQuestion(q Question) Question {
	opts := make([]Option, len(q.Options))
	for i, o := range q.Options {
		opts[i] = cloneOption(o)
	}
	q.Options = opts
	if q.ShowIf != nil {
		c := Condition{QuestionID: q.ShowIf.QuestionID, Values: append([]string(nil), q.ShowIf.Values...)}
		q.ShowIf = &c
	}
	return q
}
