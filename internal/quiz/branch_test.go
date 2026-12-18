package quiz

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// Unit tests for branching (US-03), on small banks so they do not depend on
// the real quiz content.

// branchQ is a valid two-option question ("a" scores 0, "b" scores 2),
// optionally shown only if trigger was answered with one of values.
func branchQ(id, trigger string, values ...string) Question {
	q := Question{
		ID: id, Area: AreaSleep, Kind: KindSingleChoice, Text: id + "?",
		Options: []Option{
			{Value: "a", Label: "A", Points: 0},
			{Value: "b", Label: "B", Points: 2},
		},
	}
	if trigger != "" {
		q.ShowIf = &Condition{QuestionID: trigger, Values: values}
	}
	return q
}

func mustBank(t *testing.T, qs ...Question) *Bank {
	t.Helper()
	b, err := NewBank(qs)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// chainBank: q1 always; f1 only if q1 = a; f2 only if f1 = a (so only if f1
// was asked at all); q2 always; f3 only if q1 = b.
func chainBank(t *testing.T) *Bank {
	return mustBank(t,
		branchQ("q1", ""),
		branchQ("f1", "q1", "a"),
		branchQ("f2", "f1", "a"),
		branchQ("q2", ""),
		branchQ("f3", "q1", "b"),
	)
}

func TestConditionValidate(t *testing.T) {
	tests := []struct {
		name    string
		cond    *Condition
		wantErr string // empty means valid
	}{
		{name: "no condition", cond: nil},
		{name: "valid", cond: &Condition{QuestionID: "other", Values: []string{"x"}}},
		{name: "empty question ID", cond: &Condition{Values: []string{"x"}}, wantErr: "names no question"},
		{name: "depends on itself", cond: &Condition{QuestionID: "q", Values: []string{"a"}}, wantErr: "itself"},
		{name: "no values", cond: &Condition{QuestionID: "other"}, wantErr: "no values"},
		{name: "empty value", cond: &Condition{QuestionID: "other", Values: []string{""}}, wantErr: "empty value"},
		{name: "duplicate value", cond: &Condition{QuestionID: "other", Values: []string{"x", "x"}}, wantErr: "twice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := validQuestion()
			q.ShowIf = tt.cond
			err := q.Validate()
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("Validate() = %v, want nil", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Fatalf("Validate() = %v, want error containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestNewBankChecksConditions(t *testing.T) {
	tests := []struct {
		name    string
		qs      []Question
		wantErr string // empty means valid
	}{
		{name: "valid follow-up", qs: []Question{branchQ("q1", ""), branchQ("f", "q1", "a")}},
		{name: "valid chain", qs: []Question{branchQ("q1", ""), branchQ("f1", "q1", "a"), branchQ("f2", "f1", "b")}},
		{
			name:    "unknown trigger",
			qs:      []Question{branchQ("q1", ""), branchQ("f", "nope", "a")},
			wantErr: "not an earlier question",
		},
		{
			name:    "trigger comes later",
			qs:      []Question{branchQ("f", "q1", "a"), branchQ("q1", "")},
			wantErr: "not an earlier question",
		},
		{
			name:    "two questions depending on each other",
			qs:      []Question{branchQ("x", "y", "a"), branchQ("y", "x", "a")},
			wantErr: "not an earlier question",
		},
		{
			name:    "value is not an option of the trigger",
			qs:      []Question{branchQ("q1", ""), branchQ("f", "q1", "c")},
			wantErr: `value "c" is not an option`,
		},
		{
			name:    "label instead of value",
			qs:      []Question{branchQ("q1", ""), branchQ("f", "q1", "A")},
			wantErr: "is not an option",
		},
		{
			name:    "accepts every answer",
			qs:      []Question{branchQ("q1", ""), branchQ("f", "q1", "b", "a")},
			wantErr: "accepts every answer",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewBank(tt.qs)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("NewBank() = %v, want nil", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Fatalf("NewBank() = %v, want error containing %q", err, tt.wantErr)
			}
		})
	}
}

// The bank must not share a condition with its input or its callers.
func TestBankConditionIsImmutable(t *testing.T) {
	input := []Question{branchQ("q1", ""), branchQ("f", "q1", "a")}
	b := mustBank(t, input...)

	input[1].ShowIf.QuestionID = "changed"
	input[1].ShowIf.Values[0] = "changed"
	got, _ := b.Question("f")
	got.ShowIf.Values[0] = "changed"
	all := b.Questions()
	all[1].ShowIf.QuestionID = "changed"

	want := Condition{QuestionID: "q1", Values: []string{"a"}}
	if again, _ := b.Question("f"); !reflect.DeepEqual(*again.ShowIf, want) {
		t.Fatalf("condition changed after build: %+v, want %+v", *again.ShowIf, want)
	}
}

func TestRunBranching(t *testing.T) {
	tests := []struct {
		name    string
		answers []string // value for each question asked, in order
		want    []string // questions asked, in order
	}{
		{name: "trigger taken, chain taken", answers: []string{"a", "a", "a", "a"}, want: []string{"q1", "f1", "f2", "q2"}},
		{name: "trigger taken, chain not taken", answers: []string{"a", "b", "a"}, want: []string{"q1", "f1", "q2"}},
		{name: "other branch", answers: []string{"b", "a", "a"}, want: []string{"q1", "q2", "f3"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := NewRun(chainBank(t))
			var asked []string
			for _, v := range tt.answers {
				id := currentID(t, r)
				asked = append(asked, id)
				mustSubmit(t, r, id, v)
			}
			if !r.Done() {
				t.Fatalf("run not done after %v; current = %q", asked, currentID(t, r))
			}
			if !reflect.DeepEqual(asked, tt.want) {
				t.Errorf("asked %v, want %v", asked, tt.want)
			}
		})
	}
}

// A follow-up that was not triggered cannot be answered, now or later, and
// the refusal changes nothing.
func TestRunRefusesUntriggeredFollowUp(t *testing.T) {
	r := NewRun(chainBank(t))
	mustSubmit(t, r, "q1", "b") // rules out f1 and f2

	for _, id := range []string{"f1", "f2"} {
		before := r.Step()
		if err := r.Submit(id, "a"); !errors.Is(err, ErrNotCurrentQuestion) {
			t.Errorf("Submit(%q) error = %v, want %v", id, err, ErrNotCurrentQuestion)
		}
		if after := r.Step(); !reflect.DeepEqual(after, before) {
			t.Errorf("refused Submit(%q) changed the step: %+v → %+v", id, before, after)
		}
	}
	mustSubmit(t, r, "q2", "a")
	if err := r.Submit("f1", "a"); !errors.Is(err, ErrNotCurrentQuestion) {
		t.Errorf("Submit(f1) at f3: error = %v, want %v", err, ErrNotCurrentQuestion)
	}
	mustSubmit(t, r, "f3", "a")
	if err := r.Submit("f1", "a"); !errors.Is(err, ErrFinished) {
		t.Errorf("Submit(f1) after the end: error = %v, want %v", err, ErrFinished)
	}
}

// Total counts follow-ups until an answer rules them out, so it never grows:
// the client never sees "4 / 8" turn into "5 / 10".
func TestRunProgressTotalOnlyShrinks(t *testing.T) {
	tests := []struct {
		name    string
		answers []string
		totals  []int // Total before each answer, then at the end
	}{
		// Start: all 5 could be asked. q1=a rules out f3.
		{name: "chain taken", answers: []string{"a", "a", "a", "a"}, totals: []int{5, 4, 4, 4, 4}},
		// f1=b rules out f2.
		{name: "chain not taken", answers: []string{"a", "b", "a"}, totals: []int{5, 4, 3, 3}},
		// q1=b rules out f1 and, through it, f2.
		{name: "other branch", answers: []string{"b", "a", "a"}, totals: []int{5, 3, 3, 3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := NewRun(chainBank(t))
			var got []int
			for _, v := range tt.answers {
				got = append(got, r.Progress().Total)
				mustSubmit(t, r, currentID(t, r), v)
			}
			got = append(got, r.Progress().Total)
			if !reflect.DeepEqual(got, tt.totals) {
				t.Errorf("totals = %v, want %v", got, tt.totals)
			}
			if p := r.Progress(); p.Answered != p.Total {
				t.Errorf("finished run: progress = %+v, want answered = total", p)
			}
		})
	}
}

func TestResumeRunFollowsBranches(t *testing.T) {
	b := chainBank(t)
	live := NewRun(b)
	mustSubmit(t, live, "q1", "a")
	mustSubmit(t, live, "f1", "b")

	resumed, err := ResumeRun(b, live.Answers())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(resumed.Step(), live.Step()) {
		t.Errorf("resumed step %+v, live step %+v", resumed.Step(), live.Step())
	}
	if got := currentID(t, resumed); got != "q2" {
		t.Errorf("resumed current = %q, want q2 (f2 is not triggered)", got)
	}

	// A stored record cannot smuggle in an answer to a branch not taken.
	for _, answers := range [][]Answer{
		{{"q1", "b"}, {"f1", "a"}},
		{{"q1", "a"}, {"f1", "b"}, {"f2", "a"}},
		{{"q1", "a"}, {"f1", "a"}, {"f2", "a"}, {"q2", "a"}, {"f3", "a"}},
	} {
		if _, err := ResumeRun(b, answers); err == nil {
			t.Errorf("ResumeRun(%v) accepted an answer to an untriggered follow-up", answers)
		}
	}
}

// allPaths must find exactly the distinct question sequences of a bank; the
// acceptance tests rely on it to cover every path.
func TestAllPathsFindsEveryPath(t *testing.T) {
	var got []string
	for _, p := range allPaths(t, chainBank(t)) {
		got = append(got, p.String())
	}
	want := []string{
		"q1 → f1 → f2 → q2",
		"q1 → f1 → q2",
		"q1 → q2 → f3",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("paths =\n%v\nwant\n%v", got, want)
	}
}
