package quiz

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

// testBank is a small three-question bank, so these tests do not depend on
// the real quiz content.
func testBank(t *testing.T) *Bank {
	t.Helper()
	mk := func(id string, area Area) Question {
		return Question{
			ID: id, Area: area, Kind: KindSingleChoice, Text: id + "?",
			Options: []Option{
				{Value: "a", Label: "A", Points: 0, Tags: []Tag{"t_" + Tag(id)}},
				{Value: "b", Label: "B", Points: 2},
			},
		}
	}
	b, err := NewBank([]Question{mk("q1", AreaSleep), mk("q2", AreaTraining), mk("q3", AreaStress)})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func mustSubmit(t *testing.T, r *Run, id, value string) {
	t.Helper()
	if err := r.Submit(id, value); err != nil {
		t.Fatalf("Submit(%q, %q): %v", id, value, err)
	}
}

func currentID(t *testing.T, r *Run) string {
	t.Helper()
	q, ok := r.Current()
	if !ok {
		t.Fatal("run is finished, expected a current question")
	}
	return q.ID
}

func TestNewRunStartsAtFirstQuestion(t *testing.T) {
	r := NewRun(testBank(t))
	if got := currentID(t, r); got != "q1" {
		t.Errorf("current = %q, want q1", got)
	}
	if r.Done() {
		t.Error("new run is done")
	}
	if got, want := r.Progress(), (Progress{Answered: 0, Total: 3}); got != want {
		t.Errorf("progress = %+v, want %+v", got, want)
	}
	if len(r.Answers()) != 0 {
		t.Errorf("new run has answers: %v", r.Answers())
	}
}

func TestSubmitWalksQuestionsInBankOrder(t *testing.T) {
	r := NewRun(testBank(t))
	for i, id := range []string{"q1", "q2", "q3"} {
		if got := currentID(t, r); got != id {
			t.Fatalf("step %d: current = %q, want %q", i, got, id)
		}
		mustSubmit(t, r, id, "b")
		if got, want := r.Progress(), (Progress{Answered: i + 1, Total: 3}); got != want {
			t.Errorf("after %q: progress = %+v, want %+v", id, got, want)
		}
	}
	if !r.Done() {
		t.Fatal("run not done after answering every question")
	}
	if _, ok := r.Current(); ok {
		t.Error("finished run still has a current question")
	}
	want := []Answer{{"q1", "b"}, {"q2", "b"}, {"q3", "b"}}
	if got := r.Answers(); !reflect.DeepEqual(got, want) {
		t.Errorf("answers = %v, want %v", got, want)
	}
}

func TestSubmitRefusals(t *testing.T) {
	tests := []struct {
		name    string
		prepare func(t *testing.T, r *Run) // answers given before the bad one
		id      string
		value   string
		wantErr error
	}{
		{name: "skip ahead", id: "q2", value: "a", wantErr: ErrNotCurrentQuestion},
		{name: "last question first", id: "q3", value: "a", wantErr: ErrNotCurrentQuestion},
		{name: "unknown question", id: "nope", value: "a", wantErr: ErrNotCurrentQuestion},
		{name: "empty question ID", id: "", value: "a", wantErr: ErrNotCurrentQuestion},
		{
			name:    "already answered question",
			prepare: func(t *testing.T, r *Run) { mustSubmit(t, r, "q1", "a") },
			id:      "q1", value: "b", wantErr: ErrNotCurrentQuestion,
		},
		{name: "unknown option", id: "q1", value: "c", wantErr: ErrInvalidOption},
		{name: "empty option", id: "q1", value: "", wantErr: ErrInvalidOption},
		{name: "option label instead of value", id: "q1", value: "A", wantErr: ErrInvalidOption},
		{
			name: "finished run",
			prepare: func(t *testing.T, r *Run) {
				for _, id := range []string{"q1", "q2", "q3"} {
					mustSubmit(t, r, id, "a")
				}
			},
			id: "q3", value: "a", wantErr: ErrFinished,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := NewRun(testBank(t))
			if tt.prepare != nil {
				tt.prepare(t, r)
			}
			before := r.Step()
			beforeAnswers := r.Answers()

			err := r.Submit(tt.id, tt.value)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Submit(%q, %q) error = %v, want %v", tt.id, tt.value, err, tt.wantErr)
			}
			if after := r.Step(); !reflect.DeepEqual(after, before) {
				t.Errorf("step changed after a refused answer:\nbefore %+v\nafter  %+v", before, after)
			}
			if after := r.Answers(); !reflect.DeepEqual(after, beforeAnswers) {
				t.Errorf("answers changed after a refused answer: %v → %v", beforeAnswers, after)
			}
		})
	}
}

func TestRunReturnsCopies(t *testing.T) {
	b := testBank(t)
	r := NewRun(b)

	q, _ := r.Current()
	q.ID = "changed"
	q.Options[0].Value = "changed"
	q.Options[0].Tags[0] = "changed"
	if got := currentID(t, r); got != "q1" {
		t.Errorf("changing the returned question changed the run: current = %q", got)
	}
	if orig, _ := b.Question("q1"); orig.Options[0].Value != "a" || orig.Options[0].Tags[0] != "t_q1" {
		t.Errorf("changing the returned question changed the bank: %+v", orig.Options[0])
	}

	mustSubmit(t, r, "q1", "a")
	as := r.Answers()
	as[0].Value = "changed"
	if got := r.Answers()[0].Value; got != "a" {
		t.Errorf("changing the returned answers changed the run: %q", got)
	}
}

func TestResumeRunMatchesLiveRun(t *testing.T) {
	b := testBank(t)
	live := NewRun(b)
	mustSubmit(t, live, "q1", "a")
	mustSubmit(t, live, "q2", "b")

	resumed, err := ResumeRun(b, live.Answers())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(resumed.Step(), live.Step()) {
		t.Errorf("resumed step %+v, live step %+v", resumed.Step(), live.Step())
	}
	if !reflect.DeepEqual(resumed.Answers(), live.Answers()) {
		t.Errorf("resumed answers %v, live answers %v", resumed.Answers(), live.Answers())
	}
}

func TestResumeRunEmptyIsNewRun(t *testing.T) {
	b := testBank(t)
	r, err := ResumeRun(b, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.Step(), NewRun(b).Step()) {
		t.Errorf("resuming no answers gave %+v", r.Step())
	}
}

func TestResumeRunRefusesBadRecords(t *testing.T) {
	tests := []struct {
		name    string
		answers []Answer
		wantErr error
	}{
		{"out of order", []Answer{{"q2", "a"}}, ErrNotCurrentQuestion},
		{"gap", []Answer{{"q1", "a"}, {"q3", "a"}}, ErrNotCurrentQuestion},
		{"duplicate", []Answer{{"q1", "a"}, {"q1", "a"}}, ErrNotCurrentQuestion},
		{"removed question", []Answer{{"gone", "a"}}, ErrNotCurrentQuestion},
		{"removed option", []Answer{{"q1", "gone"}}, ErrInvalidOption},
		{"too many", []Answer{{"q1", "a"}, {"q2", "a"}, {"q3", "a"}, {"q3", "a"}}, ErrFinished},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := ResumeRun(testBank(t), tt.answers)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if r != nil {
				t.Error("a run was returned along with the error")
			}
		})
	}
}

func TestStepWhileAsking(t *testing.T) {
	r := NewRun(testBank(t))
	mustSubmit(t, r, "q1", "a")
	want := Step{
		Question: &ClientQuestion{
			ID: "q2", Kind: KindSingleChoice, Text: "q2?",
			Options: []ClientOption{{Value: "a", Label: "A"}, {Value: "b", Label: "B"}},
		},
		Progress: Progress{Answered: 1, Total: 3},
		Back:     "q1",
	}
	if got := r.Step(); !reflect.DeepEqual(got, want) {
		t.Errorf("step = %+v, want %+v", got, want)
	}
}

func TestStepWhenDone(t *testing.T) {
	r := NewRun(testBank(t))
	for _, id := range []string{"q1", "q2", "q3"} {
		mustSubmit(t, r, id, "b")
	}
	want := Step{Done: true, Progress: Progress{Answered: 3, Total: 3}, Back: "q3"}
	if got := r.Step(); !reflect.DeepEqual(got, want) {
		t.Errorf("step = %+v, want %+v", got, want)
	}
}

// The JSON shape is the API contract with the frontend; changing it must be
// a deliberate decision, so it is pinned here.
func TestStepJSON(t *testing.T) {
	r := NewRun(testBank(t))
	got, err := json.Marshal(r.Step())
	if err != nil {
		t.Fatal(err)
	}
	want := `{"done":false,"question":{"id":"q1","kind":"single_choice","text":"q1?",` +
		`"options":[{"value":"a","label":"A"},{"value":"b","label":"B"}]},` +
		`"progress":{"answered":0,"total":3}}`
	if string(got) != want {
		t.Errorf("JSON =\n%s\nwant\n%s", got, want)
	}

	for _, id := range []string{"q1", "q2", "q3"} {
		mustSubmit(t, r, id, "a")
	}
	got, err = json.Marshal(r.Step())
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"done":true,"progress":{"answered":3,"total":3},"back":"q3"}`; string(got) != want {
		t.Errorf("finished JSON =\n%s\nwant\n%s", got, want)
	}
}
