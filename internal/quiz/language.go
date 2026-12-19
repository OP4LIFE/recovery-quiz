package quiz

import (
	"errors"
	"fmt"
)

// Language is a language the quiz is shown in (US-20). A session stores the
// one chosen at its start, so its code is stored forever: never rename one.
//
// A language is presentation only. Scores, labels, suggestion IDs and the
// order of everything are computed in English, as they always were, and
// LocalizeStep and LocalizeResult then swap the texts: the same answers give
// the same result in every language, by construction.
type Language string

const (
	English   Language = "en"
	Slovenian Language = "sl"
)

// DefaultLanguage is the language of a session that chose none, including
// every session stored before US-20.
const DefaultLanguage = English

// Languages lists every language, in a fixed order.
var Languages = []Language{English, Slovenian}

// ErrUnknownLanguage means a language code is not one of Languages.
var ErrUnknownLanguage = errors.New("unknown language")

// ParseLanguage returns the language with code, which must be exactly one of
// Languages ("en", "sl"); anything else, the empty code included, is
// ErrUnknownLanguage.
func ParseLanguage(code string) (Language, error) {
	for _, l := range Languages {
		if string(l) == code {
			return l, nil
		}
	}
	return "", fmt.Errorf("%w: %q", ErrUnknownLanguage, code)
}

// pick returns the text for l: the Slovenian one when l is Slovenian and it
// is set, otherwise the English one. A bank built in a test may leave the
// Slovenian texts out; the default bank has every one (a test checks).
func pick(l Language, en, sl string) string {
	if l == Slovenian && sl != "" {
		return sl
	}
	return en
}

// TextIn is the question's text in l.
func (q Question) TextIn(l Language) string { return pick(l, q.Text, q.TextSL) }

// TopicIn is the question's topic in l. Like Topic, it may be empty.
func (q Question) TopicIn(l Language) string { return pick(l, q.Topic, q.TopicSL) }

// LabelIn is the option's label in l.
func (o Option) LabelIn(l Language) string { return pick(l, o.Label, o.LabelSL) }

// textIn is the suggestion rule's text in l.
func (ru rule) textIn(l Language) string { return pick(l, ru.Text, ru.TextSL) }

// LocalizeStep returns s with its question's text and option labels in l.
// Nothing else changes: IDs, values, the given answer, progress, Back and
// Done are the same in every language. s is not modified.
func (b *Bank) LocalizeStep(s Step, l Language) Step {
	if s.Question == nil {
		return s
	}
	q, ok := b.Question(s.Question.ID)
	if !ok {
		return s // Steps only ever show questions of their own bank.
	}
	cq := *s.Question
	cq.Text = q.TextIn(l)
	cq.Options = make([]ClientOption, len(s.Question.Options))
	for i, co := range s.Question.Options {
		if o, ok := q.Option(co.Value); ok {
			co.Label = o.LabelIn(l)
		}
		cq.Options[i] = co
	}
	s.Question = &cq
	return s
}

// LocalizeResult returns res with its suggestion texts and reasons in l.
// Nothing else changes: the total, label code, area scores, suggestion IDs,
// their order and the answers behind them are the same in every language
// (US-20). res is not modified.
func (b *Bank) LocalizeResult(res Result, l Language) Result {
	out := res
	out.Areas = append([]AreaScore(nil), res.Areas...)
	out.Suggestions = make([]Suggestion, len(res.Suggestions))
	for i, s := range res.Suggestions {
		if ru, ok := ruleWithID(s.ID); ok {
			s.Text = ru.textIn(l)
		}
		because := make([]Reason, len(s.Because))
		for j, rs := range s.Because {
			if q, ok := b.Question(rs.QuestionID); ok {
				if o, ok := q.Option(rs.Answer); ok {
					rs.Text = reasonText(q, o, l)
				}
			}
			because[j] = rs
		}
		s.Because = because
		out.Suggestions[i] = s
	}
	return out
}

// ruleByID is the suggestion rule with id.
func ruleWithID(id string) (rule, bool) {
	for _, ru := range suggestionRules {
		if ru.ID == id {
			return ru, true
		}
	}
	return rule{}, false
}

// reasonText quotes a question's topic and an option's label in l, as
// "Topic: Label" (US-08); a question without a topic is quoted by its text.
func reasonText(q Question, o Option, l Language) string {
	topic := q.TopicIn(l)
	if topic == "" {
		topic = q.TextIn(l)
	}
	return topic + ": " + o.LabelIn(l)
}
