package quiz

import (
	"errors"
	"fmt"
)

// ErrNotFinished means a score was asked for before every question on the
// user's path was answered. The run is unchanged.
var ErrNotFinished = errors.New("the quiz is not finished yet")

// areaWeights is how much each area counts towards the total score. Every
// area counts equally: the quiz has no evidence that one matters more for
// recovery than another, and equal weights are easy to explain. A weight must
// be > 0 (a test checks every area has one). Changing a weight changes
// results, so it needs a new scoring version (US-13).
var areaWeights = map[Area]int{
	AreaSleep:     1,
	AreaTraining:  1,
	AreaWellbeing: 1,
	AreaStress:    1,
}

// AreaScore is the score of one area, 0-100 (US-07).
type AreaScore struct {
	Area  Area `json:"area"`
	Score int  `json:"score"`
}

// Score is a finished run's result: the total and one score per area.
//
// The formula (US-07; also in docs/mvp-plan.md):
//
//   - Area score = round(100 × points earned ÷ points possible), counting only
//     the questions on the user's path, so a skipped follow-up neither helps
//     nor hurts. Points possible is the sum of each asked question's best
//     answer.
//   - Total = round(Σ weight × area score ÷ Σ weight) over the four areas,
//     using the rounded area scores the user sees, so the total can be
//     recomputed from them.
//
// Rounding is half up, in integer arithmetic, so the result is exact and
// deterministic (US-13).
type Score struct {
	Total int `json:"total"`
	// Areas has one entry per area, in the order of Areas.
	Areas []AreaScore `json:"areas"`
}

// Score computes the result of a finished run. It fails with ErrNotFinished
// while questions remain. It only reads the run, so it can be called any
// number of times and always gives the same result for the same answers.
func (r *Run) Score() (Score, error) {
	if !r.Done() {
		return Score{}, ErrNotFinished
	}
	earned := make(map[Area]int, len(Areas))
	possible := make(map[Area]int, len(Areas))
	for _, a := range r.answers {
		q, _ := r.bank.Question(a.QuestionID) // Submit only records known questions
		o, _ := q.Option(a.Value)             // and known options.
		earned[q.Area] += o.Points
		possible[q.Area] += q.MaxPoints()
	}

	s := Score{Areas: make([]AreaScore, 0, len(Areas))}
	for _, area := range Areas {
		if possible[area] == 0 {
			// Every area has an always-asked question in the real bank, so
			// this is a content bug, not something a client can cause.
			return Score{}, fmt.Errorf("quiz: area %q has no answered question to score", area)
		}
		s.Areas = append(s.Areas, AreaScore{Area: area, Score: roundDiv(100*earned[area], possible[area])})
	}
	s.Total = TotalFrom(s.Areas)
	return s, nil
}

// TotalFrom is the total score as the weighted average of area scores, by
// the formula documented on Score. Areas without a weight are ignored; with
// no weighted areas the total is 0.
func TotalFrom(areas []AreaScore) int {
	sum, weights := 0, 0
	for _, a := range areas {
		w := areaWeights[a.Area]
		sum += w * a.Score
		weights += w
	}
	if weights == 0 {
		return 0
	}
	return roundDiv(sum, weights)
}

// roundDiv is n ÷ d rounded half up, for n >= 0 and d > 0.
func roundDiv(n, d int) int {
	return (2*n + d) / (2 * d)
}
