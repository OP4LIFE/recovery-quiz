package quiz

import (
	"errors"
	"fmt"
)

// ScoringVersion names the scoring rules this build computes results with
// (US-13): the points of every option, the area weights, the label bands and
// the suggestion rules, with their ranking. A new session stores it, and its
// result is always computed with the version it stored, so a later change to
// the rules never silently changes a result someone has already seen.
//
// Any change that can change a result needs a new version: bump this
// constant and record a new golden file (see result_golden_test.go). The
// golden test fails until that is done, and a released golden file is never
// edited. A version that is no longer computed is refused with
// ErrUnsupportedScoringVersion, never scored with other rules.
//
// Versions are stored forever: never reuse or rename one.
const ScoringVersion = "v1"

// ErrUnsupportedScoringVersion means a stored session asks for a result by
// scoring rules this build does not compute. The run is unchanged.
var ErrUnsupportedScoringVersion = errors.New("this result's scoring version is no longer supported")

// Result is everything a finished run gets back (US-06, US-07, US-08): the
// total with its label, a score per area, the suggestions, and the scoring
// version they were computed with (US-13). In JSON:
//
//	{ total, label, areas[{ area, score }],
//	  suggestions[{ id, text, because[{ questionId, answer, text }] }],
//	  scoringVersion }
type Result struct {
	Score
	Suggestions    []Suggestion `json:"suggestions"`
	ScoringVersion string       `json:"scoringVersion"`
}

// Result computes a finished run's result with the scoring rules of version,
// the version stored with the session. It fails with
// ErrUnsupportedScoringVersion if this build does not compute that version,
// and with ErrNotFinished while questions remain.
//
// It is a pure function of the run's answers and version: no time, no
// randomness and no map iteration order. It only reads the run, so it can be
// called any number of times, and replaying the same answers with ResumeRun
// gives the same result.
func (r *Run) Result(version string) (Result, error) {
	if version != ScoringVersion {
		return Result{}, fmt.Errorf("%w: %q", ErrUnsupportedScoringVersion, version)
	}
	score, err := r.Score()
	if err != nil {
		return Result{}, err
	}
	suggestions, err := r.Suggestions()
	if err != nil {
		return Result{}, err
	}
	return Result{Score: score, Suggestions: suggestions, ScoringVersion: version}, nil
}
