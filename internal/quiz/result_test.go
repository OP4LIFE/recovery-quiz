package quiz

import (
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"testing"
)

// finishedRun answers every question of the real bank with its first option.
func finishedRun(t *testing.T) *Run {
	t.Helper()
	r := NewRun(DefaultBank())
	for !r.Done() {
		q, _ := r.Current()
		mustSubmit(t, r, q.ID, q.Options[0].Value)
	}
	return r
}

func TestResult(t *testing.T) {
	r := finishedRun(t)
	got, err := r.Result(ScoringVersion)
	if err != nil {
		t.Fatal(err)
	}
	score, err := r.Score()
	if err != nil {
		t.Fatal(err)
	}
	suggestions, err := r.Suggestions()
	if err != nil {
		t.Fatal(err)
	}
	want := Result{Score: score, Suggestions: suggestions, ScoringVersion: ScoringVersion}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Result = %+v, want %+v", got, want)
	}
}

func TestResultRefusesOtherVersions(t *testing.T) {
	for _, v := range []string{"", "v0", "v2", "V1", " v1", "v1 ", "1"} {
		t.Run(v, func(t *testing.T) {
			if v == ScoringVersion {
				t.Skip("the current version")
			}
			for name, r := range map[string]*Run{"finished": finishedRun(t), "new": NewRun(DefaultBank())} {
				before := r.Answers()
				_, err := r.Result(v)
				if !errors.Is(err, ErrUnsupportedScoringVersion) {
					t.Errorf("%s run: Result(%q) error = %v, want ErrUnsupportedScoringVersion", name, v, err)
				}
				if !reflect.DeepEqual(r.Answers(), before) {
					t.Errorf("%s run: Result(%q) changed the answers", name, v)
				}
			}
		})
	}
}

func TestResultNotFinished(t *testing.T) {
	r := NewRun(DefaultBank())
	for i := 0; i < 3; i++ {
		if _, err := r.Result(ScoringVersion); !errors.Is(err, ErrNotFinished) {
			t.Fatalf("after %d answers: error = %v, want ErrNotFinished", i, err)
		}
		q, _ := r.Current()
		mustSubmit(t, r, q.ID, q.Options[0].Value)
	}
}

// The JSON shape is the GET /sessions/{id}/result body in docs/mvp-plan.md.
func TestResultJSONShape(t *testing.T) {
	res, err := finishedRun(t).Result(ScoringVersion)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := []string{"areas", "label", "scoringVersion", "suggestions", "total"}
	if !reflect.DeepEqual(keys, want) {
		t.Errorf("JSON keys = %v, want %v", keys, want)
	}
	var v string
	if err := json.Unmarshal(fields["scoringVersion"], &v); err != nil || v != ScoringVersion {
		t.Errorf("JSON scoringVersion = %s, want %q", fields["scoringVersion"], ScoringVersion)
	}

	// It decodes back to the same result, so a stored copy can be compared
	// with a recomputed one.
	var back Result
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, res) {
		t.Errorf("JSON round trip = %+v, want %+v", back, res)
	}
}
