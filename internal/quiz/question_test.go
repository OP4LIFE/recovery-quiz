package quiz

import (
	"strings"
	"testing"
)

// validQuestion returns a fresh, valid question that each test case can break
// in one specific way.
func validQuestion() Question {
	return Question{
		ID:   "q",
		Area: AreaSleep,
		Kind: KindSingleChoice,
		Text: "Question?",
		Options: []Option{
			{Value: "a", Label: "A", Points: 0, Tags: []Tag{"t"}},
			{Value: "b", Label: "B", Points: 2},
		},
	}
}

func scaleQuestion(n int) Question {
	q := validQuestion()
	q.Kind = KindScale
	q.Options = nil
	for i := 1; i <= n; i++ {
		v := string(rune('0' + i))
		q.Options = append(q.Options, Option{Value: v, Label: v, Points: i - 1})
	}
	return q
}

func TestQuestionValidate(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(q *Question)
		wantErr string // substring; empty means valid
	}{
		{name: "valid single choice", mutate: func(q *Question) {}},
		{name: "valid scale", mutate: func(q *Question) { *q = scaleQuestion(5) }},
		{name: "empty ID", mutate: func(q *Question) { q.ID = "" }, wantErr: "empty ID"},
		{name: "empty text", mutate: func(q *Question) { q.Text = "" }, wantErr: "empty text"},
		{name: "unknown area", mutate: func(q *Question) { q.Area = "nutrition" }, wantErr: "unknown area"},
		{name: "empty area", mutate: func(q *Question) { q.Area = "" }, wantErr: "unknown area"},
		{name: "free text kind is not allowed", mutate: func(q *Question) { q.Kind = "free_text" }, wantErr: "unknown kind"},
		{name: "empty kind", mutate: func(q *Question) { q.Kind = "" }, wantErr: "unknown kind"},
		{name: "no options", mutate: func(q *Question) { q.Options = nil }, wantErr: "at least 2 options"},
		{name: "one option", mutate: func(q *Question) { q.Options = q.Options[:1] }, wantErr: "at least 2 options"},
		{name: "empty option value", mutate: func(q *Question) { q.Options[0].Value = "" }, wantErr: "empty value"},
		{name: "duplicate option value", mutate: func(q *Question) { q.Options[1].Value = "a" }, wantErr: "duplicate option value"},
		{name: "empty option label", mutate: func(q *Question) { q.Options[1].Label = "" }, wantErr: "empty label"},
		{name: "negative points", mutate: func(q *Question) { q.Options[0].Points = -1 }, wantErr: "negative points"},
		{name: "empty tag", mutate: func(q *Question) { q.Options[0].Tags = []Tag{""} }, wantErr: "empty tag"},
		{name: "all options score zero", mutate: func(q *Question) { q.Options[1].Points = 0 }, wantErr: "cannot be scored"},
		{name: "scale too short", mutate: func(q *Question) { *q = scaleQuestion(2) }, wantErr: "scale must have"},
		{name: "scale too long", mutate: func(q *Question) { *q = scaleQuestion(8) }, wantErr: "scale must have"},
		{name: "scale values out of order", mutate: func(q *Question) {
			*q = scaleQuestion(3)
			q.Options[0].Value, q.Options[1].Value = q.Options[1].Value, q.Options[0].Value
		}, wantErr: "scale option 0 must have value \"1\""},
		{name: "scale values not numeric", mutate: func(q *Question) {
			*q = scaleQuestion(3)
			q.Options[2].Value = "high"
		}, wantErr: "scale option 2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := validQuestion()
			tt.mutate(&q)
			err := q.Validate()
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("Validate() = %v, want nil", err)
			case tt.wantErr != "" && err == nil:
				t.Fatalf("Validate() = nil, want error containing %q", tt.wantErr)
			case tt.wantErr != "" && !strings.Contains(err.Error(), tt.wantErr):
				t.Fatalf("Validate() = %q, want error containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestQuestionOption(t *testing.T) {
	q := validQuestion()

	o, ok := q.Option("a")
	if !ok || o.Value != "a" || o.Points != 0 {
		t.Fatalf(`Option("a") = %+v, %v; want option a`, o, ok)
	}
	for _, v := range []string{"", "c", "A", " a"} {
		if _, ok := q.Option(v); ok {
			t.Errorf("Option(%q) found an option; values must match exactly", v)
		}
	}

	// The returned option must not share its tags with the question.
	o.Tags[0] = "changed"
	if again, _ := q.Option("a"); again.Tags[0] != "t" {
		t.Errorf("changing a returned option changed the question: tag = %q", again.Tags[0])
	}
}

func TestQuestionMaxPoints(t *testing.T) {
	tests := []struct {
		name   string
		points []int
		want   int
	}{
		{"max last", []int{0, 1, 3}, 3},
		{"max first", []int{4, 1, 0}, 4},
		{"max in the middle", []int{0, 3, 2}, 3},
		{"all equal", []int{2, 2}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := Question{}
			for _, p := range tt.points {
				q.Options = append(q.Options, Option{Points: p})
			}
			if got := q.MaxPoints(); got != tt.want {
				t.Errorf("MaxPoints() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestNewBankRejectsBadInput(t *testing.T) {
	bad := validQuestion()
	bad.Text = ""
	tests := []struct {
		name    string
		qs      []Question
		wantErr string
	}{
		{"nil", nil, "no questions"},
		{"empty", []Question{}, "no questions"},
		{"invalid question", []Question{validQuestion(), bad}, "empty text"},
		{"duplicate ID", []Question{validQuestion(), validQuestion()}, "duplicate question ID"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := NewBank(tt.qs)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("NewBank() = %v, %v; want error containing %q", b, err, tt.wantErr)
			}
		})
	}
}

func TestBankLookup(t *testing.T) {
	q1 := validQuestion()
	q2 := validQuestion()
	q2.ID, q2.Area = "q2", AreaStress
	b, err := NewBank([]Question{q1, q2})
	if err != nil {
		t.Fatal(err)
	}

	if b.Len() != 2 {
		t.Errorf("Len() = %d, want 2", b.Len())
	}
	if got, ok := b.Question("q2"); !ok || got.ID != "q2" {
		t.Errorf(`Question("q2") = %+v, %v`, got, ok)
	}
	if _, ok := b.Question("missing"); ok {
		t.Error(`Question("missing") found a question`)
	}
	if got := b.InArea(AreaStress); len(got) != 1 || got[0].ID != "q2" {
		t.Errorf("InArea(stress) = %+v, want only q2", got)
	}
	if got := b.InArea(AreaTraining); len(got) != 0 {
		t.Errorf("InArea(training) = %+v, want none", got)
	}
}

// The bank must be immutable: neither the input slice nor anything an
// accessor returns can change it afterwards.
func TestBankIsImmutable(t *testing.T) {
	input := []Question{validQuestion()}
	b, err := NewBank(input)
	if err != nil {
		t.Fatal(err)
	}

	input[0].Text = "changed input"
	input[0].Options[0].Points = 99

	qs := b.Questions()
	qs[0].Text = "changed copy"
	qs[0].Options[1].Value = "changed"
	qs[0].Options[0].Tags[0] = "changed"

	q, _ := b.Question("q")
	q.Options[0].Label = "changed"

	inArea := b.InArea(AreaSleep)
	inArea[0].Options[0].Points = 42

	got, _ := b.Question("q")
	want := validQuestion()
	if got.Text != want.Text ||
		got.Options[0].Points != want.Options[0].Points ||
		got.Options[0].Label != want.Options[0].Label ||
		got.Options[0].Tags[0] != want.Options[0].Tags[0] ||
		got.Options[1].Value != want.Options[1].Value {
		t.Fatalf("bank changed after build: got %+v, want %+v", got, want)
	}
}
