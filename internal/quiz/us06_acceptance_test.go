package quiz

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

// Acceptance tests for US-06: "Overall score" (docs/user-stories.md).
// One test per acceptance criterion, run against the real question bank over
// scoredRuns (every path, with best, worst and mixed answers; see
// us07_acceptance_test.go).
//
// These tests pin the domain contract: GET /sessions/{id}/result returns
// Score's total and label as is, and the frontend shows them without
// computing anything itself (internal/frontend/us06_acceptance_test.go).

// AC: The score is an integer from 0 to 100.
func TestUS06_ScoreIsIntegerFrom0To100(t *testing.T) {
	if k := reflect.TypeOf(Score{}.Total).Kind(); k != reflect.Int {
		t.Fatalf("Score.Total is a %s, want int", k)
	}
	totals := make(map[int]bool)
	for _, sr := range scoredRuns(t) {
		s, err := sr.run.Score()
		if err != nil {
			t.Fatalf("%s: %v", sr.name, err)
		}
		if s.Total < 0 || s.Total > 100 {
			t.Errorf("%s: total %d is outside 0-100", sr.name, s.Total)
		}
		totals[s.Total] = true

		// In JSON it is a plain integer, not a float or a string.
		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]json.RawMessage
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := json.Unmarshal(got["total"], &n); err != nil || n != s.Total {
			t.Errorf("%s: JSON total %s, want integer %d", sr.name, got["total"], s.Total)
		}
	}

	// Both ends are reachable and the total spreads in between, so it tells
	// users apart.
	for _, want := range []int{0, 100} {
		if !totals[want] {
			t.Errorf("no tested run has a total of %d", want)
		}
	}
	if len(totals) < 10 {
		t.Errorf("only %d distinct totals over all tested runs: %v", len(totals), totals)
	}
}

// AC: It comes with a short label (e.g. Needs attention / Fair / Good).
func TestUS06_ScoreComesWithShortLabel(t *testing.T) {
	rank := map[Label]int{LabelNeedsAttention: 0, LabelFair: 1, LabelGood: 2}
	reached := make(map[Label]bool)
	type seen struct {
		total int
		label Label
	}
	var all []seen

	for _, sr := range scoredRuns(t) {
		s, err := sr.run.Score()
		if err != nil {
			t.Fatalf("%s: %v", sr.name, err)
		}
		if _, ok := rank[s.Label]; !ok {
			t.Errorf("%s: label %q is not one of the known labels", sr.name, s.Label)
		}
		if s.Label != LabelFor(s.Total) {
			t.Errorf("%s: label %q for total %d, want %q", sr.name, s.Label, s.Total, LabelFor(s.Total))
		}
		if len(s.Label) > 20 {
			t.Errorf("%s: label %q is not short", sr.name, s.Label)
		}
		reached[s.Label] = true
		all = append(all, seen{s.Total, s.Label})

		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Label *string `json:"label"`
		}
		if err := json.Unmarshal(raw, &got); err != nil || got.Label == nil || *got.Label != string(s.Label) {
			t.Errorf("%s: result JSON %s has no label %q", sr.name, raw, s.Label)
		}
	}

	// Every label occurs on real runs.
	for l := range rank {
		if !reached[l] {
			t.Errorf("label %q never occurs on any tested run", l)
		}
	}
	// A higher total never gets a worse label.
	for _, a := range all {
		for _, b := range all {
			if a.total > b.total && rank[a.label] < rank[b.label] {
				t.Fatalf("total %d is %q but lower total %d is %q", a.total, a.label, b.total, b.label)
			}
		}
	}
	// Every possible total has a label.
	for total := 0; total <= 100; total++ {
		if _, ok := rank[LabelFor(total)]; !ok {
			t.Errorf("total %d has no known label: %q", total, LabelFor(total))
		}
	}
}

// AC: It is calculated on the server, not in the browser.
//
// The browser only ever gets Step while answering, and Step carries nothing
// to compute a score from (no points or areas; pinned field by field in
// US-10's tests). The score exists only as Run.Score, computed in Go from the
// stored answers, and only once the run is finished. M3 must return it from
// GET /sessions/{id}/result; the frontend displays that response as is.
func TestUS06_ScoreIsCalculatedOnTheServer(t *testing.T) {
	// Nothing the client sees during the quiz holds a score or its inputs.
	checkFields(t, reflect.TypeOf(Step{}), []string{"Back", "Done", "Progress", "Question"})
	checkFields(t, reflect.TypeOf(ClientQuestion{}), []string{"Answer", "ID", "Kind", "Options", "Text"})
	checkFields(t, reflect.TypeOf(ClientOption{}), []string{"Label", "Value"})

	for _, sr := range scoredRuns(t) {
		answers := sr.run.Answers()
		want, err := sr.run.Score()
		if err != nil {
			t.Fatalf("%s: %v", sr.name, err)
		}

		// The server can recompute the result from the stored answers alone
		// (what M3 keeps in DynamoDB), and gets the same total and label.
		r, err := ResumeRun(DefaultBank(), answers)
		if err != nil {
			t.Fatalf("%s: resume: %v", sr.name, err)
		}
		got, err := r.Score()
		if err != nil {
			t.Fatalf("%s: %v", sr.name, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: recomputed %+v, want %+v", sr.name, got, want)
		}

		// No score before the end: a partial run is refused, so there is no
		// partial total for a client to show or extrapolate from.
		partial, err := ResumeRun(DefaultBank(), answers[:len(answers)-1])
		if err != nil {
			t.Fatalf("%s: resume partial: %v", sr.name, err)
		}
		if _, err := partial.Score(); !errors.Is(err, ErrNotFinished) {
			t.Errorf("%s: score of an unfinished run: err = %v, want ErrNotFinished", sr.name, err)
		}
	}
}
