package quiz

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

// Acceptance tests for US-03: "Branching question" (docs/user-stories.md).
// One test per acceptance criterion, run against the real question bank and
// over every path through it (allPaths).
//
// The HTTP API does not exist yet (M3). These tests pin the domain contract;
// the M3 handler tests must check that a follow-up appears over HTTP only
// when triggered, and that answering an untriggered one is a 4xx.

// followUps returns the conditional questions of the real bank, in order.
func followUps(t *testing.T) []Question {
	t.Helper()
	var out []Question
	for _, q := range DefaultBank().Questions() {
		if q.ShowIf != nil {
			out = append(out, q)
		}
	}
	return out
}

// triggered reports whether p gave an answer that triggers q.
func triggered(p path, q Question) bool {
	v, ok := p.answerTo(q.ShowIf.QuestionID)
	return ok && q.ShowIf.accepts(v)
}

func asks(p path, id string) bool {
	_, ok := p.answerTo(id)
	return ok
}

// AC: At least one question is shown only when a certain earlier answer was
// given.
func TestUS03_FollowUpShownOnlyAfterTriggerAnswer(t *testing.T) {
	fs := followUps(t)
	if len(fs) == 0 {
		t.Fatal("the bank has no follow-up question; US-03 needs at least one")
	}
	paths := allPaths(t, DefaultBank())

	for _, q := range fs {
		var with, without int
		for _, p := range paths {
			if !asks(p, q.ID) {
				without++
				continue
			}
			with++
			if !triggered(p, q) {
				t.Errorf("%q was asked without its trigger answer on: %s", q.ID, p)
			}
			// The trigger is answered before the follow-up is asked.
			ids := p.questionIDs()
			if indexOf(ids, q.ShowIf.QuestionID) > indexOf(ids, q.ID) {
				t.Errorf("%q was asked before its trigger %q on: %s", q.ID, q.ShowIf.QuestionID, p)
			}
		}
		// A real branch: some users get it, some don't.
		if with == 0 {
			t.Errorf("follow-up %q is never asked on any path", q.ID)
		}
		if without == 0 {
			t.Errorf("follow-up %q is asked on every path, so it does not depend on an answer", q.ID)
		}
	}
}

// AC: Users who don't trigger the branch never see that question.
func TestUS03_UntriggeredUsersNeverSeeFollowUp(t *testing.T) {
	bank := DefaultBank()
	paths := allPaths(t, bank)

	// Every answer that does not trigger a follow-up is covered by some path.
	for _, q := range followUps(t) {
		trigger, _ := bank.Question(q.ShowIf.QuestionID)
		for _, o := range trigger.Options {
			if q.ShowIf.accepts(o.Value) {
				continue
			}
			covered := false
			for _, p := range paths {
				if v, ok := p.answerTo(trigger.ID); ok && v == o.Value {
					covered = true
				}
			}
			if !covered {
				t.Errorf("no path answers %q with %q, so hiding %q is untested", trigger.ID, o.Value, q.ID)
			}
		}
	}

	for _, p := range paths {
		var hidden []Question
		for _, q := range followUps(t) {
			if !triggered(p, q) {
				hidden = append(hidden, q)
			}
		}

		// The follow-up never appears in any step, by ID or by text.
		for i, s := range p.steps {
			raw, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			for _, q := range hidden {
				if s.Question != nil && s.Question.ID == q.ID {
					t.Errorf("%s: step %d shows untriggered %q", p, i, q.ID)
				}
				if bytes.Contains(raw, []byte(q.Text)) {
					t.Errorf("%s: step %d contains the text of untriggered %q", p, i, q.ID)
				}
			}
		}

		// Nor can it be answered at any point: the client cannot force it.
		r := NewRun(bank)
		for _, a := range append(p.answers, Answer{}) {
			before := r.Step()
			for _, q := range hidden {
				err := r.Submit(q.ID, firstValue(q))
				if !errors.Is(err, ErrNotCurrentQuestion) && !errors.Is(err, ErrFinished) {
					t.Errorf("%s: answering untriggered %q at %+v: error = %v", p, q.ID, before.Question, err)
				}
				if after := r.Step(); !reflect.DeepEqual(after, before) {
					t.Fatalf("%s: answering untriggered %q changed the run", p, q.ID)
				}
			}
			if a.QuestionID != "" {
				mustSubmit(t, r, a.QuestionID, a.Value)
			}
		}
	}
}

// AC: The total stays within 8–12 on every path.
func TestUS03_EveryPathHas8To12Questions(t *testing.T) {
	paths := allPaths(t, DefaultBank())
	for _, p := range paths {
		n := len(p.answers)
		if n < MinQuestions || n > MaxQuestions {
			t.Errorf("path has %d questions, want %d-%d: %s", n, MinQuestions, MaxQuestions, p)
		}
		// The progress the client sees stays in range too and never grows,
		// so the user is never shown more than 12 questions to go.
		prev := MaxQuestions
		for i, s := range p.steps {
			tot := s.Progress.Total
			if tot < MinQuestions || tot > MaxQuestions {
				t.Errorf("%s: step %d shows total %d, want %d-%d", p, i, tot, MinQuestions, MaxQuestions)
			}
			if tot > prev {
				t.Errorf("%s: step %d: total grew from %d to %d", p, i, prev, tot)
			}
			prev = tot
		}
	}
}

func indexOf(ids []string, id string) int {
	for i, x := range ids {
		if x == id {
			return i
		}
	}
	return -1
}
