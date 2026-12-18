package quiz

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"testing"
)

// Acceptance tests for US-07: "Scores per area" (docs/user-stories.md).
// One test per acceptance criterion, run against the real question bank.
//
// allPaths fixes every question sequence and trigger answer; scoredRuns then
// varies the other answers (best, worst and several mixes) on each path, so
// the scores are checked over a wide spread of answers on every path.
//
// These tests pin the domain contract: GET /sessions/{id}/result returns
// Score as is, and the frontend draws one bar per area from it
// (internal/frontend/us07_acceptance_test.go).

// chooser picks the answer to q, the i-th question of the run.
type chooser struct {
	name string
	pick func(q Question, i int) Option
}

var choosers = []chooser{
	{"best", func(q Question, _ int) Option { return extreme(q, true) }},
	{"worst", func(q Question, _ int) Option { return extreme(q, false) }},
	{"first", func(q Question, _ int) Option { return q.Options[0] }},
	{"last", func(q Question, _ int) Option { return q.Options[len(q.Options)-1] }},
	{"rotate", func(q Question, i int) Option { return q.Options[i%len(q.Options)] }},
	{"rotate+1", func(q Question, i int) Option { return q.Options[(i+1)%len(q.Options)] }},
	{"rotate+2", func(q Question, i int) Option { return q.Options[(i+2)%len(q.Options)] }},
}

// extreme is the highest- or lowest-scoring option of q (the first on a tie).
func extreme(q Question, best bool) Option {
	pick := q.Options[0]
	for _, o := range q.Options[1:] {
		if (best && o.Points > pick.Points) || (!best && o.Points < pick.Points) {
			pick = o
		}
	}
	return pick
}

// scoredRun is a finished run of the real bank and how it was made.
type scoredRun struct {
	name string
	run  *Run
}

// scoredRuns returns, for every path and every chooser, a finished run that
// gives the path's answers to trigger questions (so the path stays the same)
// and the chooser's answer to every other question.
func scoredRuns(t *testing.T) []scoredRun {
	t.Helper()
	bank := DefaultBank()
	triggers := make(map[string]bool)
	for _, q := range bank.Questions() {
		if q.ShowIf != nil {
			triggers[q.ShowIf.QuestionID] = true
		}
	}
	var out []scoredRun
	for _, p := range allPaths(t, bank) {
		for _, c := range choosers {
			r := NewRun(bank)
			for i := 0; !r.Done(); i++ {
				q, _ := r.Current()
				v := c.pick(q, i).Value
				if triggers[q.ID] {
					v, _ = p.answerTo(q.ID)
				}
				mustSubmit(t, r, q.ID, v)
			}
			out = append(out, scoredRun{name: fmt.Sprintf("%s [%s]", p, c.name), run: r})
		}
	}
	return out
}

// expectedAreaScore recomputes an area score from scratch, in floating point:
// 100 × points earned ÷ points possible over the questions asked, rounded
// half up.
func expectedAreaScore(t *testing.T, bank *Bank, answers []Answer, area Area) int {
	t.Helper()
	earned, possible := 0.0, 0.0
	for _, a := range answers {
		q, _ := bank.Question(a.QuestionID)
		if q.Area != area {
			continue
		}
		o, _ := q.Option(a.Value)
		earned += float64(o.Points)
		best := 0
		for _, opt := range q.Options {
			best = max(best, opt.Points)
		}
		possible += float64(best)
	}
	if possible == 0 {
		t.Fatalf("area %q has no question on this path", area)
	}
	return int(math.Floor(100*earned/possible + 0.5))
}

// AC: A separate 0–100 score for sleep, training, wellbeing and stress.
func TestUS07_SeparateScoreForEachArea(t *testing.T) {
	bank := DefaultBank()
	reached := make(map[Area]map[string]bool) // which of "0", "mid", "100" each area reaches
	for _, a := range Areas {
		reached[a] = make(map[string]bool)
	}

	for _, sr := range scoredRuns(t) {
		s, err := sr.run.Score()
		if err != nil {
			t.Fatalf("%s: %v", sr.name, err)
		}
		// Exactly the four areas, each once, always in the same order.
		if len(s.Areas) != len(Areas) {
			t.Fatalf("%s: %d area scores, want %d: %+v", sr.name, len(s.Areas), len(Areas), s.Areas)
		}
		for i, as := range s.Areas {
			if as.Area != Areas[i] {
				t.Errorf("%s: area %d is %q, want %q", sr.name, i, as.Area, Areas[i])
			}
			if as.Score < 0 || as.Score > 100 {
				t.Errorf("%s: %s score %d is outside 0-100", sr.name, as.Area, as.Score)
			}
			if want := expectedAreaScore(t, bank, sr.run.Answers(), as.Area); as.Score != want {
				t.Errorf("%s: %s score = %d, want %d", sr.name, as.Area, as.Score, want)
			}
			switch {
			case as.Score == 0:
				reached[as.Area]["0"] = true
			case as.Score == 100:
				reached[as.Area]["100"] = true
			default:
				reached[as.Area]["mid"] = true
			}
		}
	}

	// Always taking the best answer gives 100 in every area, always taking
	// the worst gives 0: the full range is reachable.
	for _, c := range choosers[:2] {
		r := NewRun(bank)
		for i := 0; !r.Done(); i++ {
			q, _ := r.Current()
			mustSubmit(t, r, q.ID, c.pick(q, i).Value)
		}
		s, err := r.Score()
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]int{"best": 100, "worst": 0}[c.name]
		for _, as := range s.Areas {
			if as.Score != want {
				t.Errorf("always %s answers: %s = %d, want %d", c.name, as.Area, as.Score, want)
			}
		}
	}

	// Every area spans the whole range, so the scores tell areas apart.
	for _, a := range Areas {
		for _, k := range []string{"0", "mid", "100"} {
			if !reached[a][k] {
				t.Errorf("area %q never scores %s on any tested run", a, k)
			}
		}
	}
}

// AC (part of the first): each area score depends only on that area's
// answers, so a weak area shows up as a weak score where it belongs ("so
// that I know what to work on").
func TestUS07_AreaScoreReflectsOnlyItsOwnAnswers(t *testing.T) {
	bank := DefaultBank()
	for _, sr := range scoredRuns(t) {
		answers := sr.run.Answers()
		base, err := sr.run.Score()
		if err != nil {
			t.Fatal(err)
		}
		for i, a := range answers {
			q, _ := bank.Question(a.QuestionID)
			for _, o := range q.Options {
				changed := append([]Answer(nil), answers...)
				changed[i].Value = o.Value
				r, err := ResumeRun(bank, changed)
				if err != nil || !r.Done() {
					continue // a different trigger answer changes the path
				}
				s, err := r.Score()
				if err != nil {
					t.Fatal(err)
				}
				for j, as := range s.Areas {
					if as.Area != q.Area && as.Score != base.Areas[j].Score {
						t.Errorf("%s: changing %q to %q moved %s from %d to %d",
							sr.name, q.ID, o.Value, as.Area, base.Areas[j].Score, as.Score)
					}
				}
			}
		}
	}
}

// AC: Shown visually (bars or similar).
//
// The bars are drawn by the frontend (internal/frontend/us07_acceptance_test.go).
// This pins what it gets: one entry
// per area, in a fixed order, with an integer 0-100 that can be used as a bar
// length directly, and nothing about points or tags.
func TestUS07_ScoresAreReadyToDrawAsBars(t *testing.T) {
	checkFields(t, reflect.TypeOf(Score{}), []string{"Areas", "Label", "Total"})
	checkFields(t, reflect.TypeOf(AreaScore{}), []string{"Area", "Score"})

	for _, sr := range scoredRuns(t) {
		s, err := sr.run.Score()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Total int    `json:"total"`
			Label string `json:"label"`
			Areas []struct {
				Area  string `json:"area"`
				Score int    `json:"score"`
			} `json:"areas"`
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&got); err != nil {
			t.Fatalf("%s: result JSON %s: %v", sr.name, raw, err)
		}
		for i, a := range got.Areas {
			if a.Area != string(Areas[i]) || a.Score < 0 || a.Score > 100 {
				t.Errorf("%s: bar %d = %+v, want area %q with 0-100", sr.name, i, a, Areas[i])
			}
		}
	}
}

// AC: The overall score follows from the area scores by a documented formula
// (a weighted average).
//
// The formula is documented on Score and in docs/mvp-plan.md:
// total = round(Σ weight × area score ÷ Σ weight), from the rounded area
// scores. This recomputes it independently, in floating point.
func TestUS07_TotalIsWeightedAverageOfAreaScores(t *testing.T) {
	for _, sr := range scoredRuns(t) {
		s, err := sr.run.Score()
		if err != nil {
			t.Fatal(err)
		}
		sum, weights := 0.0, 0.0
		lo, hi := 100, 0
		for _, as := range s.Areas {
			w := float64(areaWeights[as.Area])
			sum += w * float64(as.Score)
			weights += w
			lo, hi = min(lo, as.Score), max(hi, as.Score)
		}
		want := int(math.Floor(sum/weights + 0.5))
		if s.Total != want {
			t.Errorf("%s: total = %d, want %d from areas %+v", sr.name, s.Total, want, s.Areas)
		}
		if s.Total != TotalFrom(s.Areas) {
			t.Errorf("%s: total %d differs from TotalFrom = %d", sr.name, s.Total, TotalFrom(s.Areas))
		}
		// A weighted average lies between the weakest and the strongest area.
		if s.Total < lo || s.Total > hi {
			t.Errorf("%s: total %d is outside the area range %d-%d", sr.name, s.Total, lo, hi)
		}
	}
}
