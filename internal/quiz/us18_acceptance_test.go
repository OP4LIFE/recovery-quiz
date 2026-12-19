package quiz

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
)

// Acceptance tests for US-18: "Go back and change an answer"
// (docs/user-stories.md), the domain part, against the real question bank.
// Every answer of every path (allPaths) is changed to every one of its
// options, at the end of the path and at every point along it, so a new
// branch or follow-up is covered without touching these tests.
//
// The API (PUT /sessions/{id}/answers/{questionId}, AC2, AC4) is checked in
// internal/api and the store contract; the Back button (AC5) in
// internal/frontend.

// change is one answer changed on a run: the answers before, the change,
// and the run after it.
type change struct {
	name      string
	before    []Answer
	id, value string
	after     *Run
}

// everyChange changes every answer of every prefix of every path to every
// option of its question.
func everyChange(t *testing.T, bank *Bank) []change {
	t.Helper()
	var out []change
	for _, p := range allPaths(t, bank) {
		for n := 1; n <= len(p.answers); n++ {
			prefix := p.answers[:n:n]
			for _, a := range prefix {
				q, _ := bank.Question(a.QuestionID)
				for _, o := range q.Options {
					r, err := ResumeRun(bank, prefix)
					if err != nil {
						t.Fatal(err)
					}
					if err := r.Change(a.QuestionID, o.Value); err != nil {
						t.Fatalf("%s: Change(%s, %s): %v", p, a.QuestionID, o.Value, err)
					}
					out = append(out, change{
						name:   fmt.Sprintf("%v, %s → %s", prefix, a.QuestionID, o.Value),
						before: prefix, id: a.QuestionID, value: o.Value, after: r,
					})
				}
			}
		}
	}
	return out
}

// finish answers every question still open on r with its first option.
func finish(t *testing.T, r *Run) {
	t.Helper()
	for i := 0; !r.Done(); i++ {
		if i > r.bank.Len() {
			t.Fatalf("run does not finish: %v", r.Answers())
		}
		q, _ := r.Current()
		if err := r.Submit(q.ID, q.Options[0].Value); err != nil {
			t.Fatal(err)
		}
	}
}

// freshRun answers the quiz from the start in order, giving each question
// the value it has in answers. It fails if the path asks a question answers
// has no value for.
func freshRun(t *testing.T, bank *Bank, answers []Answer) *Run {
	t.Helper()
	values := make(map[string]string, len(answers))
	for _, a := range answers {
		values[a.QuestionID] = a.Value
	}
	r := NewRun(bank)
	for !r.Done() {
		q, _ := r.Current()
		v, ok := values[q.ID]
		if !ok {
			t.Fatalf("a fresh run asks %s, which has no answer in %v", q.ID, answers)
		}
		if err := r.Submit(q.ID, v); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// AC: Changing an answer re-evaluates the branching and drops answers to
// questions that no longer apply.
func TestUS18_ChangeReevaluatesBranching(t *testing.T) {
	bank := DefaultBank()
	changes := everyChange(t, bank)
	if len(changes) == 0 {
		t.Fatal("no changes tried")
	}
	for _, c := range changes {
		got := c.after.Answers()
		states := c.after.states()
		kept := make(map[string]bool, len(got))
		for _, a := range got {
			kept[a.QuestionID] = true
		}
		for _, a := range c.before {
			want := a.Value
			if a.QuestionID == c.id {
				want = c.value
			}
			i := bank.index[a.QuestionID]
			switch {
			case kept[a.QuestionID]:
				// Kept answers keep their value, apart from the changed one.
				if v := got[c.after.indexOf(a.QuestionID)].Value; v != want {
					t.Errorf("%s: %s = %q, want %q", c.name, a.QuestionID, v, want)
				}
			case states[i] != stateSkipped:
				// Only answers to questions now off the path are dropped.
				t.Errorf("%s: dropped %s, which still applies", c.name, a.QuestionID)
			}
		}
		if !kept[c.id] {
			t.Errorf("%s: the changed answer itself was dropped", c.name)
		}
		// The new answers are a record the server accepts: every answer on
		// the path, and the same run once resumed.
		resumed, err := ResumeRun(bank, got)
		if err != nil {
			t.Fatalf("%s: the changed answers do not resume: %v", c.name, err)
		}
		if !reflect.DeepEqual(resumed.Step(), c.after.Step()) {
			t.Errorf("%s: resumed step %+v, want %+v", c.name, resumed.Step(), c.after.Step())
		}
		// The rest of the quiz follows the new branching: once finished,
		// it is one of the paths, 8–12 questions long.
		finish(t, resumed)
		if n := len(resumed.Answers()); n < MinQuestions || n > MaxQuestions {
			t.Errorf("%s: finished with %d answers", c.name, n)
		}
	}

	t.Run("changing training sessions adds and drops its follow-ups", func(t *testing.T) {
		start := freshRun(t, bank, append(us15Answers("6_plus"), Answer{QuestionID: "rest_days", Value: "one"}))
		r, _ := ResumeRun(bank, start.Answers())
		if err := r.Change("training_sessions", "0"); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"rest_days", "training_intensity", "recovery_routine", "muscle_soreness"} {
			if r.indexOf(id) >= 0 {
				t.Errorf("%s kept after changing to no training", id)
			}
		}
		if !r.Done() || len(r.Answers()) != len(start.Answers())-4 {
			t.Errorf("answers = %v, want the other answers kept and done", r.Answers())
		}
		if err := r.Change("training_sessions", "3"); err != nil {
			t.Fatal(err)
		}
		q, ok := r.Current()
		if !ok || q.ID != "training_intensity" {
			t.Fatalf("current = %v, want training_intensity asked again", q.ID)
		}
		for _, a := range start.Answers() {
			if a.QuestionID == "energy_level" && r.indexOf(a.QuestionID) < 0 {
				t.Error("energy_level dropped, though it still applies")
			}
		}
	})
}

// us15Answers is a path's answers with training_sessions = training and the
// first option everywhere else, without the follow-ups that need more.
func us15Answers(training string) []Answer {
	var out []Answer
	for _, q := range DefaultBank().Questions() {
		v := q.Options[0].Value
		if q.ID == "training_sessions" {
			v = training
		}
		out = append(out, Answer{QuestionID: q.ID, Value: v})
	}
	return out
}

// AC: The result is recomputed from the new answers; a change on a finished
// quiz makes it unfinished until the path is complete again.
func TestUS18_ResultRecomputedFromNewAnswers(t *testing.T) {
	bank := DefaultBank()
	reopened := 0
	for _, c := range everyChange(t, bank) {
		r, _ := ResumeRun(bank, c.after.Answers())
		if !r.Done() {
			if _, err := r.Result(ScoringVersion); !errors.Is(err, ErrNotFinished) {
				t.Errorf("%s: unfinished after the change, Result error = %v, want ErrNotFinished", c.name, err)
			}
			before, _ := ResumeRun(bank, c.before)
			if before.Done() {
				reopened++
			}
			finish(t, r)
		}
		got, err := r.Result(ScoringVersion)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		// The same answers given from the start, in order, give the same
		// result: nothing from before the change is left in it.
		want, err := freshRun(t, bank, r.Answers()).Result(ScoringVersion)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: result after the change\n %+v\nwant the fresh run's\n %+v", c.name, got, want)
		}
	}
	if reopened == 0 {
		t.Error("no change reopened a finished quiz; the real bank has follow-ups, so some should")
	}
}

// AC (domain part): the same change twice gives the same response: Change
// to the value an answer has changes nothing, and the step to show after it
// is the same.
func TestUS18_SameChangeTwiceSameResponse(t *testing.T) {
	bank := DefaultBank()
	for _, c := range everyChange(t, bank) {
		first, err := c.after.After(c.id)
		if err != nil {
			t.Fatal(err)
		}
		answers := c.after.Answers()
		if err := c.after.Change(c.id, c.value); err != nil {
			t.Fatal(err)
		}
		second, err := c.after.After(c.id)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(c.after.Answers(), answers) || !reflect.DeepEqual(first, second) {
			t.Errorf("%s: the second change gave %v %+v, want %v %+v", c.name, c.after.Answers(), second, answers, first)
		}
	}
}

// AC (domain part): changing an answer is its own action. Answering an
// answered question differently is still a conflict, and changes nothing
// (US-12), also after a change.
func TestUS18_SubmitNeverChangesAnAnswer(t *testing.T) {
	bank := DefaultBank()
	for _, c := range everyChange(t, bank) {
		answers := c.after.Answers()
		for _, a := range answers {
			q, _ := bank.Question(a.QuestionID)
			for _, o := range q.Options {
				if o.Value == a.Value {
					continue
				}
				if _, _, err := c.after.Repeat(a.QuestionID, o.Value); !errors.Is(err, ErrAnswerConflict) {
					t.Fatalf("%s: Repeat(%s, %s) = %v, want ErrAnswerConflict", c.name, a.QuestionID, o.Value, err)
				}
				if err := c.after.Submit(a.QuestionID, o.Value); err == nil {
					t.Fatalf("%s: Submit changed %s", c.name, a.QuestionID)
				}
			}
		}
		if !reflect.DeepEqual(c.after.Answers(), answers) {
			t.Errorf("%s: answers changed to %v", c.name, c.after.Answers())
		}
	}
}

// AC (domain part): Back shows the previous question with the given answer
// marked. On every step of every path, Back names the question answered
// just before it, and Review shows it with that answer; going back from the
// first question is not offered.
func TestUS18_BackShowsPreviousAnswer(t *testing.T) {
	bank := DefaultBank()
	for _, p := range allPaths(t, bank) {
		for i, s := range p.steps {
			if i == 0 {
				if s.Back != "" {
					t.Errorf("%s: first question has Back %q", p, s.Back)
				}
				continue
			}
			prev := p.answers[i-1]
			if s.Back != prev.QuestionID {
				t.Errorf("%s: step %d Back = %q, want %q", p, i, s.Back, prev.QuestionID)
			}
			r, _ := ResumeRun(bank, p.answers[:i])
			back, err := r.Review(s.Back)
			if err != nil {
				t.Fatal(err)
			}
			if back.Question.ID != prev.QuestionID || back.Question.Answer != prev.Value {
				t.Errorf("%s: Back shows %s=%q, want %s=%q", p, back.Question.ID, back.Question.Answer, prev.QuestionID, prev.Value)
			}
			if back.Progress.Answered != i-1 || back.Done {
				t.Errorf("%s: Back step progress %+v, want %d answered", p, back.Progress, i-1)
			}
			// Keeping the answer steps forward to the step that was shown.
			after, err := r.After(s.Back)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(after, s) {
				t.Errorf("%s: After(%s) = %+v, want %+v", p, s.Back, after, s)
			}
		}
	}
}
