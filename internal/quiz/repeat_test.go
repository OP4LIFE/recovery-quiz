package quiz

import (
	"errors"
	"reflect"
	"testing"
)

func TestRepeat(t *testing.T) {
	bank := testBank(t)
	r := NewRun(bank)
	mustSubmit(t, r, "q1", "a")
	mustSubmit(t, r, "q2", "b")
	afterQ1 := Step{Question: clientQuestion(bank.questions[1]), Progress: Progress{Answered: 1, Total: 3}, Back: "q1"}
	afterQ2 := Step{Question: clientQuestion(bank.questions[2]), Progress: Progress{Answered: 2, Total: 3}, Back: "q2"}

	tests := []struct {
		name       string
		id, value  string
		wantStep   Step
		wantRepeat bool
		wantErr    error
	}{
		{"same answer, first question", "q1", "a", afterQ1, true, nil},
		{"same answer, last given", "q2", "b", afterQ2, true, nil},
		{"different valid answer", "q1", "b", Step{}, false, ErrAnswerConflict},
		{"different invalid answer", "q2", "zzz", Step{}, false, ErrInvalidOption},
		{"empty value", "q1", "", Step{}, false, ErrInvalidOption},
		{"current question, not answered", "q3", "a", Step{}, false, nil},
		{"unknown question", "nope", "a", Step{}, false, nil},
		{"case differs", "Q1", "a", Step{}, false, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := r.Answers()
			step, repeat, err := r.Repeat(tt.id, tt.value)
			if !errors.Is(err, tt.wantErr) || (tt.wantErr == nil && err != nil) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if repeat != tt.wantRepeat || !reflect.DeepEqual(step, tt.wantStep) {
				t.Errorf("Repeat = %+v, %v; want %+v, %v", step, repeat, tt.wantStep, tt.wantRepeat)
			}
			if !reflect.DeepEqual(r.Answers(), before) {
				t.Errorf("Repeat changed the run: %v → %v", before, r.Answers())
			}
		})
	}
}

// A repeated last answer gets the done step again.
func TestRepeatAfterDone(t *testing.T) {
	r := NewRun(testBank(t))
	for _, id := range []string{"q1", "q2", "q3"} {
		mustSubmit(t, r, id, "b")
	}
	step, repeat, err := r.Repeat("q3", "b")
	if err != nil || !repeat || !reflect.DeepEqual(step, r.Step()) || !step.Done {
		t.Errorf("Repeat(last) = %+v, %v, %v; want done step", step, repeat, err)
	}
	if _, _, err := r.Repeat("q3", "a"); !errors.Is(err, ErrAnswerConflict) {
		t.Errorf("conflicting repeat after done: %v", err)
	}
}

// On every path of the real bank, at every point, repeating any answer given
// so far returns exactly the step the client saw after it, and a different
// answer to it is a conflict. Follow-ups are covered automatically by
// allPaths.
func TestRepeatEveryPath(t *testing.T) {
	bank := DefaultBank()
	for _, p := range allPaths(t, bank) {
		for n := 0; n <= len(p.answers); n++ {
			r, err := ResumeRun(bank, p.answers[:n])
			if err != nil {
				t.Fatal(err)
			}
			for i, a := range p.answers[:n] {
				step, repeat, err := r.Repeat(a.QuestionID, a.Value)
				if err != nil || !repeat || !reflect.DeepEqual(step, p.steps[i+1]) {
					t.Fatalf("%s, %d answered: Repeat(%s) = %+v, %v, %v; want %+v",
						p, n, a.QuestionID, step, repeat, err, p.steps[i+1])
				}
				q, _ := bank.Question(a.QuestionID)
				for _, o := range q.Options {
					if o.Value == a.Value {
						continue
					}
					if _, _, err := r.Repeat(a.QuestionID, o.Value); !errors.Is(err, ErrAnswerConflict) {
						t.Fatalf("%s: Repeat(%s, %s) error = %v, want ErrAnswerConflict", p, a.QuestionID, o.Value, err)
					}
				}
			}
			// Questions still ahead, or not on this path, are new answers.
			for _, q := range bank.Questions() {
				if answerIndex(p.answers[:n], q.ID) >= 0 {
					continue
				}
				if _, repeat, err := r.Repeat(q.ID, q.Options[0].Value); repeat || err != nil {
					t.Fatalf("%s: Repeat(unanswered %s) = %v, %v", p, q.ID, repeat, err)
				}
			}
			if got := r.Answers(); len(got) != n || (n > 0 && !reflect.DeepEqual(got, p.answers[:n])) {
				t.Fatalf("%s: Repeat changed the run", p)
			}
		}
	}
}

func answerIndex(answers []Answer, id string) int {
	for i, a := range answers {
		if a.QuestionID == id {
			return i
		}
	}
	return -1
}
