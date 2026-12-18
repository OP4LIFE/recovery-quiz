package quiz

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

// Unit tests for scoring (US-07), on small banks so they do not depend on the
// real quiz content.

// pointsQ is a single-choice question whose options "o0", "o1", ... score the
// given points.
func pointsQ(id string, area Area, points ...int) Question {
	q := Question{ID: id, Area: area, Kind: KindSingleChoice, Text: id + "?"}
	for i, p := range points {
		v := "o" + string(rune('0'+i))
		q.Options = append(q.Options, Option{Value: v, Label: v, Points: p})
	}
	return q
}

// scoreBank has questions with different maximums, so rounding shows:
// sleep max 3+2=5, training max 3, wellbeing max 1, stress max 3.
func scoreBank(t *testing.T) *Bank {
	return mustBank(t,
		pointsQ("s1", AreaSleep, 0, 1, 2, 3),
		pointsQ("s2", AreaSleep, 0, 2),
		pointsQ("t1", AreaTraining, 0, 1, 3),
		pointsQ("w1", AreaWellbeing, 0, 1),
		pointsQ("x1", AreaStress, 0, 2, 3),
	)
}

// finished answers every question of bank in order with the given values
// and returns the finished run.
func finished(t *testing.T, bank *Bank, values ...string) *Run {
	t.Helper()
	r := NewRun(bank)
	for _, v := range values {
		mustSubmit(t, r, currentID(t, r), v)
	}
	if !r.Done() {
		t.Fatalf("run not finished after %v", values)
	}
	return r
}

func mustScore(t *testing.T, r *Run) Score {
	t.Helper()
	s, err := r.Score()
	if err != nil {
		t.Fatalf("Score: %v", err)
	}
	return s
}

func TestRoundDiv(t *testing.T) {
	tests := []struct{ n, d, want int }{
		{0, 3, 0},
		{1, 3, 0},    // 0.33
		{1, 2, 1},    // 0.5 rounds up
		{3, 2, 2},    // 1.5 rounds up
		{100, 3, 33}, // 33.33
		{200, 3, 67}, // 66.67
		{150, 3, 50},
		{4, 10, 0},
		{5, 10, 1},
		{300, 3, 100},
	}
	for _, tt := range tests {
		if got := roundDiv(tt.n, tt.d); got != tt.want {
			t.Errorf("roundDiv(%d, %d) = %d, want %d", tt.n, tt.d, got, tt.want)
		}
	}
}

func TestAreaWeightsCoverEveryArea(t *testing.T) {
	if len(areaWeights) != len(Areas) {
		t.Errorf("areaWeights has %d entries, want one per area (%d)", len(areaWeights), len(Areas))
	}
	for _, a := range Areas {
		if w := areaWeights[a]; w <= 0 {
			t.Errorf("area %q has weight %d, want > 0", a, w)
		}
	}
}

func TestTotalFrom(t *testing.T) {
	scores := func(s ...int) []AreaScore {
		out := make([]AreaScore, len(s))
		for i, v := range s {
			out[i] = AreaScore{Area: Areas[i], Score: v}
		}
		return out
	}
	tests := []struct {
		name  string
		areas []AreaScore
		want  int
	}{
		{"all best", scores(100, 100, 100, 100), 100},
		{"all worst", scores(0, 0, 0, 0), 0},
		{"all equal", scores(73, 73, 73, 73), 73},
		{"one area full", scores(100, 0, 0, 0), 25},
		{"rounds down below .5", scores(100, 100, 0, 1), 50}, // 50.25
		{"rounds half up", scores(50, 51, 50, 51), 51},       // 50.5
		{"mixed", scores(80, 33, 100, 67), 70},               // 70
		{"no areas", nil, 0},
		{"unknown area ignored", append(scores(40), AreaScore{Area: "diet", Score: 100}), 40},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := TotalFrom(tt.areas); got != tt.want {
				t.Errorf("TotalFrom(%v) = %d, want %d", tt.areas, got, tt.want)
			}
		})
	}
}

func TestScore(t *testing.T) {
	tests := []struct {
		name      string
		values    []string // s1, s2, t1, w1, x1
		wantAreas [4]int   // sleep, training, wellbeing, stress
		wantTotal int
	}{
		{"best", []string{"o3", "o1", "o2", "o1", "o2"}, [4]int{100, 100, 100, 100}, 100},
		{"worst", []string{"o0", "o0", "o0", "o0", "o0"}, [4]int{0, 0, 0, 0}, 0},
		// sleep 4/5, training 1/3, wellbeing 1/1, stress 2/3.
		{"mixed", []string{"o2", "o1", "o1", "o1", "o1"}, [4]int{80, 33, 100, 67}, 70},
		// sleep 1/5, training 3/3, wellbeing 0/1, stress 0/3.
		{"one strong area", []string{"o1", "o0", "o2", "o0", "o0"}, [4]int{20, 100, 0, 0}, 30},
		// sleep 3/5 = 60: two questions add up within an area.
		{"area sums its questions", []string{"o3", "o0", "o0", "o0", "o0"}, [4]int{60, 0, 0, 0}, 15},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := mustScore(t, finished(t, scoreBank(t), tt.values...))
			want := Score{Total: tt.wantTotal, Label: LabelFor(tt.wantTotal)}
			for i, a := range Areas {
				want.Areas = append(want.Areas, AreaScore{Area: a, Score: tt.wantAreas[i]})
			}
			if !reflect.DeepEqual(s, want) {
				t.Errorf("Score = %+v, want %+v", s, want)
			}
		})
	}
}

// A follow-up counts towards the maximum only when it is asked, so a skipped
// one neither helps nor hurts.
func TestScoreCountsOnlyAskedQuestions(t *testing.T) {
	bank := mustBank(t,
		pointsQ("s1", AreaSleep, 0, 2),
		pointsQ("t1", AreaTraining, 0, 2), // o0 triggers t2
		Question{
			ID: "t2", Area: AreaTraining, Kind: KindSingleChoice, Text: "t2?",
			ShowIf:  &Condition{QuestionID: "t1", Values: []string{"o0"}},
			Options: []Option{{Value: "o0", Label: "o0", Points: 0}, {Value: "o1", Label: "o1", Points: 6}},
		},
		pointsQ("w1", AreaWellbeing, 0, 2),
		pointsQ("x1", AreaStress, 0, 2),
	)
	tests := []struct {
		name         string
		values       []string
		wantTraining int
	}{
		{"follow-up skipped, best trigger", []string{"o1", "o1", "o1", "o1"}, 100}, // 2/2
		{"follow-up asked, best", []string{"o1", "o0", "o1", "o1", "o1"}, 75},      // 6/8
		{"follow-up asked, worst", []string{"o1", "o0", "o0", "o1", "o1"}, 0},      // 0/8
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := mustScore(t, finished(t, bank, tt.values...))
			if got := s.Areas[1]; got != (AreaScore{Area: AreaTraining, Score: tt.wantTraining}) {
				t.Errorf("training = %+v, want %d", got, tt.wantTraining)
			}
		})
	}
}

func TestScoreRequiresFinishedRun(t *testing.T) {
	bank := scoreBank(t)
	for n := 0; n < bank.Len(); n++ {
		r := NewRun(bank)
		for i := 0; i < n; i++ {
			mustSubmit(t, r, currentID(t, r), "o0")
		}
		before, answers := r.Step(), r.Answers()
		s, err := r.Score()
		if !errors.Is(err, ErrNotFinished) {
			t.Errorf("after %d answers: error = %v, want %v", n, err, ErrNotFinished)
		}
		if !reflect.DeepEqual(s, Score{}) {
			t.Errorf("after %d answers: got a score %+v with the error", n, s)
		}
		if !reflect.DeepEqual(r.Step(), before) || !reflect.DeepEqual(r.Answers(), answers) {
			t.Errorf("after %d answers: Score changed the run", n)
		}
	}
}

// A bank with an area that has no question cannot be scored. That is a
// content bug, so it must not look like a client error.
func TestScoreFailsForAreaWithoutQuestions(t *testing.T) {
	r := finished(t, testBank(t), "b", "b", "b") // no wellbeing question
	_, err := r.Score()
	if err == nil {
		t.Fatal("Score succeeded without a wellbeing question")
	}
	for _, domain := range []error{ErrNotFinished, ErrFinished, ErrInvalidOption, ErrNotCurrentQuestion} {
		if errors.Is(err, domain) {
			t.Errorf("error %v wraps client error %v", err, domain)
		}
	}
}

// Score only reads the run and gives the same result every time, also after
// the run is rebuilt from its stored answers (US-13).
func TestScoreIsRepeatableAndReadOnly(t *testing.T) {
	bank := scoreBank(t)
	r := finished(t, bank, "o2", "o1", "o1", "o0", "o1")
	answers := r.Answers()
	first := mustScore(t, r)
	for i := 0; i < 3; i++ {
		if again := mustScore(t, r); !reflect.DeepEqual(again, first) {
			t.Fatalf("Score changed between calls: %+v, then %+v", first, again)
		}
	}
	if !reflect.DeepEqual(r.Answers(), answers) || !r.Done() {
		t.Error("Score changed the run")
	}
	resumed, err := ResumeRun(bank, answers)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustScore(t, resumed); !reflect.DeepEqual(got, first) {
		t.Errorf("recomputed score = %+v, want %+v", got, first)
	}

	// The returned slice is a copy: changing it does not change the next result.
	first.Areas[0].Score = 999
	if got := mustScore(t, r); got.Areas[0].Score == 999 {
		t.Error("Score returned shared state")
	}
}

func TestScoreJSON(t *testing.T) {
	s := mustScore(t, finished(t, scoreBank(t), "o2", "o1", "o1", "o1", "o1"))
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"total":70,"label":"fair","areas":[{"area":"sleep","score":80},{"area":"training","score":33},{"area":"wellbeing","score":100},{"area":"stress","score":67}]}`
	if string(raw) != want {
		t.Errorf("JSON = %s\nwant   %s", raw, want)
	}
}

func TestLabelFor(t *testing.T) {
	tests := []struct {
		total int
		want  Label
	}{
		{-1, LabelNeedsAttention},
		{0, LabelNeedsAttention},
		{30, LabelNeedsAttention},
		{49, LabelNeedsAttention},
		{50, LabelFair},
		{70, LabelFair},
		{74, LabelFair},
		{75, LabelGood},
		{100, LabelGood},
		{101, LabelGood},
	}
	for _, tt := range tests {
		if got := LabelFor(tt.total); got != tt.want {
			t.Errorf("LabelFor(%d) = %q, want %q", tt.total, got, tt.want)
		}
	}
}

// The bands must start at 0, rise strictly, stay inside 0-100 and use each
// label once, so every total has exactly one label and a higher total never
// gets a worse one.
func TestLabelBands(t *testing.T) {
	if len(labelBands) == 0 || labelBands[0].Min != 0 {
		t.Fatalf("first band must start at 0: %+v", labelBands)
	}
	seen := make(map[Label]bool)
	for i, b := range labelBands {
		if i > 0 && b.Min <= labelBands[i-1].Min {
			t.Errorf("band %d (min %d) does not start above band %d (min %d)", i, b.Min, i-1, labelBands[i-1].Min)
		}
		if b.Min < 0 || b.Min > 100 {
			t.Errorf("band %d starts at %d, outside 0-100", i, b.Min)
		}
		if b.Label == "" || seen[b.Label] {
			t.Errorf("band %d label %q is empty or repeated", i, b.Label)
		}
		seen[b.Label] = true
	}
	want := []Label{LabelNeedsAttention, LabelFair, LabelGood}
	if len(labelBands) != len(want) {
		t.Fatalf("%d bands, want %d", len(labelBands), len(want))
	}
	for i, l := range want {
		if labelBands[i].Label != l {
			t.Errorf("band %d is %q, want %q (worst to best)", i, labelBands[i].Label, l)
		}
	}
}

// Label codes are part of the API (the client picks its text by them), so
// they must never change.
func TestLabelCodesAreStable(t *testing.T) {
	for l, want := range map[Label]string{
		LabelNeedsAttention: "needs_attention",
		LabelFair:           "fair",
		LabelGood:           "good",
	} {
		if string(l) != want {
			t.Errorf("label code %q, want %q", l, want)
		}
	}
}
