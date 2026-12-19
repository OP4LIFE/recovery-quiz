package quiz

import (
	"errors"
	"reflect"
	"testing"
)

// Unit tests for changing an answer (US-18), on chainBank (branch_test.go):
// q1 always; f1 only if q1 = a; f2 only if f1 = a; q2 always; f3 only if
// q1 = b.

func resumed(t *testing.T, bank *Bank, answers ...Answer) *Run {
	t.Helper()
	r, err := ResumeRun(bank, answers)
	if err != nil {
		t.Fatalf("ResumeRun(%v): %v", answers, err)
	}
	return r
}

func ans(pairs ...string) []Answer {
	out := make([]Answer, 0, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, Answer{QuestionID: pairs[i], Value: pairs[i+1]})
	}
	return out
}

func TestChange(t *testing.T) {
	bank := chainBank(t)
	tests := []struct {
		name        string
		start       []Answer
		id, value   string
		want        []Answer
		wantCurrent string // "" when done
		wantTotal   int
	}{
		{
			name:  "same value changes nothing",
			start: ans("q1", "a", "f1", "a", "f2", "b", "q2", "a"),
			id:    "f1", value: "a",
			want:      ans("q1", "a", "f1", "a", "f2", "b", "q2", "a"),
			wantTotal: 4,
		},
		{
			name:  "a value that changes no branch keeps every answer",
			start: ans("q1", "a", "f1", "a", "f2", "b", "q2", "a"),
			id:    "q2", value: "b",
			want:      ans("q1", "a", "f1", "a", "f2", "b", "q2", "b"),
			wantTotal: 4,
		},
		{
			name:  "dropping a follow-up drops its own follow-ups",
			start: ans("q1", "a", "f1", "a", "f2", "b", "q2", "a"),
			id:    "q1", value: "b",
			want:        ans("q1", "b", "q2", "a"),
			wantCurrent: "f3",
			wantTotal:   3,
		},
		{
			name:  "dropping only the nested follow-up",
			start: ans("q1", "a", "f1", "a", "f2", "b", "q2", "a"),
			id:    "f1", value: "b",
			want:      ans("q1", "a", "f1", "b", "q2", "a"),
			wantTotal: 3,
		},
		{
			name:  "a new follow-up reopens a finished run, later answers kept",
			start: ans("q1", "b", "q2", "a", "f3", "b"),
			id:    "q1", value: "a",
			want:        ans("q1", "a", "q2", "a"),
			wantCurrent: "f1",
			wantTotal:   4,
		},
		{
			name:  "change while still answering",
			start: ans("q1", "a", "f1", "a"),
			id:    "f1", value: "b",
			want:        ans("q1", "a", "f1", "b"),
			wantCurrent: "q2",
			wantTotal:   3,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := resumed(t, bank, tt.start...)
			if err := r.Change(tt.id, tt.value); err != nil {
				t.Fatalf("Change: %v", err)
			}
			if got := r.Answers(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("answers = %v, want %v", got, tt.want)
			}
			q, ok := r.Current()
			if got := map[bool]string{true: q.ID, false: ""}[ok]; got != tt.wantCurrent {
				t.Errorf("current = %q, want %q", got, tt.wantCurrent)
			}
			if got := r.Progress().Total; got != tt.wantTotal {
				t.Errorf("total = %d, want %d", got, tt.wantTotal)
			}
			// What Change produces is a valid record: it can be stored and
			// resumed to the same run.
			again := resumed(t, bank, r.Answers()...)
			if !reflect.DeepEqual(again.Step(), r.Step()) {
				t.Errorf("resumed step = %+v, want %+v", again.Step(), r.Step())
			}
		})
	}
}

// A refused change leaves the run exactly as it was.
func TestChangeRefused(t *testing.T) {
	bank := chainBank(t)
	start := ans("q1", "a", "f1", "a")
	tests := []struct {
		name      string
		id, value string
		want      error
	}{
		{"current question", "f2", "a", ErrNotAnswered},
		{"later question", "q2", "a", ErrNotAnswered},
		{"skipped question", "f3", "a", ErrNotAnswered},
		{"unknown question", "nope", "a", ErrNotAnswered},
		{"case differs", "Q1", "a", ErrNotAnswered},
		{"not an option", "q1", "c", ErrInvalidOption},
		{"empty value", "q1", "", ErrInvalidOption},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := resumed(t, bank, start...)
			if err := r.Change(tt.id, tt.value); !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if got := r.Answers(); !reflect.DeepEqual(got, start) {
				t.Errorf("refused change modified the run: %v", got)
			}
		})
	}
}

// After a change opens a gap, answering the new follow-up appends it, and a
// repeat of it gets the response it got (US-12 still holds).
func TestAnswerAfterChange(t *testing.T) {
	bank := chainBank(t)
	r := resumed(t, bank, ans("q1", "b", "q2", "a", "f3", "b")...)
	if err := r.Change("q1", "a"); err != nil {
		t.Fatal(err)
	}
	if err := r.Submit("q2", "a"); !errors.Is(err, ErrNotCurrentQuestion) {
		t.Errorf("Submit to a kept answer: error = %v, want ErrNotCurrentQuestion", err)
	}
	mustSubmit(t, r, "f1", "a")
	afterF1 := r.Step()
	if afterF1.Question == nil || afterF1.Question.ID != "f2" {
		t.Fatalf("after f1: %+v, want f2", afterF1)
	}
	mustSubmit(t, r, "f2", "b")
	if !r.Done() {
		t.Fatalf("not done after the gap was filled: %v", r.Answers())
	}
	if got, want := r.Answers(), ans("q1", "a", "q2", "a", "f1", "a", "f2", "b"); !reflect.DeepEqual(got, want) {
		t.Errorf("answers = %v, want %v (in the order given)", got, want)
	}
	step, repeat, err := r.Repeat("f1", "a")
	if err != nil || !repeat || !reflect.DeepEqual(step, afterF1) {
		t.Errorf("Repeat(f1) = %+v, %v, %v; want %+v", step, repeat, err, afterF1)
	}
	if _, _, err := r.Repeat("f1", "b"); !errors.Is(err, ErrAnswerConflict) {
		t.Errorf("different answer to f1: %v, want ErrAnswerConflict", err)
	}
	// Results read the answers in quiz order, as a run that answered them
	// in that order has them (the real bank's results: us18_acceptance_test).
	fresh := resumed(t, bank, ans("q1", "a", "f1", "a", "f2", "b", "q2", "a")...)
	if !reflect.DeepEqual(r.inBankOrder(), fresh.Answers()) {
		t.Errorf("in bank order = %v, want %v", r.inBankOrder(), fresh.Answers())
	}
}

func TestResumeRunGaps(t *testing.T) {
	bank := chainBank(t)
	tests := []struct {
		name    string
		answers []Answer
		wantErr error // nil: accepted
	}{
		{"gap left by a change", ans("q1", "a", "q2", "a"), nil},
		{"gap filled later", ans("q1", "a", "q2", "a", "f1", "b"), nil},
		{"skips a plain question", ans("q2", "a"), ErrNotCurrentQuestion},
		{"skips a plain question after a gap", ans("q1", "b", "f3", "a"), ErrNotCurrentQuestion},
		{"follow-up of an unanswered follow-up", ans("q1", "a", "f2", "a"), ErrNotCurrentQuestion},
		{"follow-up its trigger does not show", ans("q1", "b", "f1", "a"), ErrNotCurrentQuestion},
		{"follow-up before its trigger", ans("f1", "a", "q1", "a"), ErrNotCurrentQuestion},
		{"answered twice", ans("q1", "a", "q1", "a"), ErrNotCurrentQuestion},
		{"unknown question", ans("q1", "a", "zz", "a"), ErrNotCurrentQuestion},
		{"invalid value after a gap", ans("q1", "a", "q2", "c"), ErrInvalidOption},
		{"after the end", ans("q1", "b", "q2", "a", "f3", "a", "q2", "a"), ErrFinished},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ResumeRun(bank, tt.answers)
			if tt.wantErr == nil && err != nil {
				t.Fatalf("refused: %v", err)
			}
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestReview(t *testing.T) {
	bank := chainBank(t)
	r := resumed(t, bank, ans("q1", "a", "f1", "b", "q2", "a")...)
	before := r.Answers()
	q1, _ := bank.Question("q1")
	f1, _ := bank.Question("f1")
	q2, _ := bank.Question("q2")
	with := func(q Question, answer string) *ClientQuestion {
		c := clientQuestion(q)
		c.Answer = answer
		return c
	}
	tests := []struct {
		id   string
		want Step
	}{
		{"q1", Step{Question: with(q1, "a"), Progress: Progress{Answered: 0, Total: 3}}},
		{"f1", Step{Question: with(f1, "b"), Progress: Progress{Answered: 1, Total: 3}, Back: "q1"}},
		{"q2", Step{Question: with(q2, "a"), Progress: Progress{Answered: 2, Total: 3}, Back: "f1"}},
	}
	for _, tt := range tests {
		got, err := r.Review(tt.id)
		if err != nil {
			t.Fatalf("Review(%s): %v", tt.id, err)
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Review(%s) = %+v %+v, want %+v %+v", tt.id, got, got.Question, tt.want, tt.want.Question)
		}
	}
	for _, id := range []string{"f2", "f3", "nope", ""} {
		if _, err := r.Review(id); !errors.Is(err, ErrNotAnswered) {
			t.Errorf("Review(%q) error = %v, want ErrNotAnswered", id, err)
		}
	}
	if done := r.Step(); !done.Done || done.Back != "q2" {
		t.Errorf("done step = %+v, want Back q2", done)
	}
	if !reflect.DeepEqual(r.Answers(), before) {
		t.Errorf("Review changed the run: %v", r.Answers())
	}
}

func TestAfter(t *testing.T) {
	bank := chainBank(t)
	// Finished: stepping forward through the answers, then done.
	r := resumed(t, bank, ans("q1", "a", "f1", "b", "q2", "a")...)
	for _, tt := range []struct{ id, next string }{{"q1", "f1"}, {"f1", "q2"}, {"q2", ""}} {
		got, err := r.After(tt.id)
		if err != nil {
			t.Fatalf("After(%s): %v", tt.id, err)
		}
		if tt.next == "" {
			if !reflect.DeepEqual(got, r.Step()) {
				t.Errorf("After(%s) = %+v, want the done step", tt.id, got)
			}
			continue
		}
		want, _ := r.Review(tt.next)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("After(%s) = %+v, want Review(%s)", tt.id, got, tt.next)
		}
	}

	// With a gap: an open question next is the step to answer now.
	r = resumed(t, bank, ans("q1", "a", "q2", "b")...)
	got, err := r.After("q1")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, r.Step()) || got.Question.ID != "f1" || got.Question.Answer != "" {
		t.Errorf("After(q1) with a gap = %+v, want the f1 step", got)
	}
	if got.Back != "q1" {
		t.Errorf("Back = %q, want q1", got.Back)
	}
	if _, err := r.After("f1"); !errors.Is(err, ErrNotAnswered) {
		t.Errorf("After(unanswered) error = %v, want ErrNotAnswered", err)
	}
}

// A repeat of an answer given before a change gets the step those answers
// lead to now, not the one it got then: the change opened a gap (f1) that
// must be answered first, so that is where a retried request must go.
func TestRepeatAfterChangeGoesToTheGap(t *testing.T) {
	bank := chainBank(t)
	r := resumed(t, bank, ans("q1", "b", "q2", "a", "f3", "b")...)
	then := r.Answers()[:2]
	beforeChange, _, err := (&Run{bank: bank, answers: then}).Repeat("q2", "a")
	if err != nil || beforeChange.Question == nil || beforeChange.Question.ID != "f3" {
		t.Fatalf("before the change, Repeat(q2) = %+v, %v; want the f3 step", beforeChange, err)
	}
	if err := r.Change("q1", "a"); err != nil {
		t.Fatal(err)
	}
	step, repeat, err := r.Repeat("q2", "a")
	if err != nil || !repeat {
		t.Fatalf("Repeat(q2) = %v, %v; want a repeat", repeat, err)
	}
	if step.Question == nil || step.Question.ID != "f1" {
		t.Errorf("Repeat(q2) after the change = %+v, want the f1 step (the gap)", step)
	}
	if !reflect.DeepEqual(step, r.Step()) {
		t.Errorf("Repeat(q2) = %+v, want the current step %+v", step, r.Step())
	}
}
