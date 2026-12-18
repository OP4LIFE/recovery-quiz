package quiz

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Acceptance tests for US-15: "Tests" (docs/user-stories.md). One test per
// acceptance criterion, run against the real question bank.
//
// The unit tests (score_test.go, branch_test.go, run_test.go) check the rules
// on small synthetic banks, and US-03/06/07/11/13 check their own criteria.
// These tests are the regression net for changing rules: they pin hand-worked
// scores and the exact question sequence of every path in the real bank, so a
// content or rule change that moves a score or adds a branch fails here with
// a readable message, before the golden files (result_golden_test.go) are
// even looked at.
//
// Idempotency is pinned at the domain level only: a repeated or conflicting
// answer is refused and changes nothing, and the stored answers say which
// of the two it was. US-12 builds on it: Run.Repeat tells the two apart
// (repeat_test.go), and the storage tests are in internal/api
// (us12_acceptance_test.go: an identical repeat returns the same response, a
// different answer is a 409, concurrent answers store exactly one) and in the
// session.Store contract, which also runs against DynamoDB Local.

// us15Run plays answers through a new run of the real bank and checks that
// it finishes exactly after the last one.
func us15Run(t *testing.T, answers []Answer) *Run {
	t.Helper()
	r := NewRun(DefaultBank())
	for i, a := range answers {
		if err := r.Submit(a.QuestionID, a.Value); err != nil {
			t.Fatalf("answer %d %s=%s: %v", i, a.QuestionID, a.Value, err)
		}
	}
	if !r.Done() {
		q, _ := r.Current()
		t.Fatalf("run not finished after %d answers; next is %q", len(answers), q.ID)
	}
	return r
}

// answersOf builds answers from "questionID=value" pairs.
func answersOf(pairs ...string) []Answer {
	out := make([]Answer, len(pairs))
	for i, p := range pairs {
		id, v, _ := strings.Cut(p, "=")
		out[i] = Answer{QuestionID: id, Value: v}
	}
	return out
}

// AC: Table-driven Go tests for scoring: best case, worst case, mixed case
// and boundary values (0 / 100).
func TestUS15_ScoringCases(t *testing.T) {
	t.Run("worked examples", func(t *testing.T) {
		// Each expected score is worked out by hand from content.go, so a
		// change to points, weights or rounding shows up as a plain number.
		tests := []struct {
			name      string
			answers   []Answer
			wantAreas [4]int // sleep, training, wellbeing, stress
			wantTotal int
			wantLabel Label
		}{
			{
				// The best answer to every question; ties pick the first
				// (training_sessions=1_2), which leads to the 10-question path.
				name: "best case",
				answers: answersOf(
					"sleep_hours=7_to_9", "sleep_quality=5", "screens_before_bed=rarely",
					"training_sessions=1_2", "training_intensity=mostly_easy", "recovery_routine=always",
					"energy_level=5", "muscle_soreness=never",
					"stress_level=1", "unwind_time=daily",
				),
				wantAreas: [4]int{100, 100, 100, 100}, wantTotal: 100, wantLabel: LabelGood,
			},
			{
				// The worst answer to every question: training_sessions=6_plus
				// scores 0 and opens every training follow-up (11 questions).
				name: "worst case",
				answers: answersOf(
					"sleep_hours=under_6", "sleep_quality=1", "screens_before_bed=daily",
					"training_sessions=6_plus", "rest_days=none", "training_intensity=all_hard", "recovery_routine=never",
					"energy_level=1", "muscle_soreness=almost_always",
					"stress_level=5", "unwind_time=rarely",
				),
				wantAreas: [4]int{0, 0, 0, 0}, wantTotal: 0, wantLabel: LabelNeedsAttention,
			},
			{
				// Someone who does not train cannot score 0 for training:
				// "None" is worth 1 of 3 and no follow-up is asked.
				name: "worst case without training",
				answers: answersOf(
					"sleep_hours=under_6", "sleep_quality=1", "screens_before_bed=daily",
					"training_sessions=0",
					"energy_level=1", "muscle_soreness=almost_always",
					"stress_level=5", "unwind_time=rarely",
				),
				// training 1/3 = 33.3; total 33/4 = 8.25.
				wantAreas: [4]int{0, 33, 0, 0}, wantTotal: 8, wantLabel: LabelNeedsAttention,
			},
			{
				// sleep 1+2+2 = 5/10, training 1/3, wellbeing 2+2 = 4/7,
				// stress 2+2 = 4/7. Total 197/4 = 49.25: just under "fair".
				name: "mixed, no training",
				answers: answersOf(
					"sleep_hours=6_to_7", "sleep_quality=3", "screens_before_bed=sometimes",
					"training_sessions=0",
					"energy_level=3", "muscle_soreness=sometimes",
					"stress_level=3", "unwind_time=few_times_week",
				),
				wantAreas: [4]int{50, 33, 57, 57}, wantTotal: 49, wantLabel: LabelNeedsAttention,
			},
			{
				// The same total rounds half up across the label boundary:
				// sleep 5/10, training 1/3, wellbeing 1+1 = 2/7 (28.6),
				// stress 3+3 = 6/7 (85.7). Total 198/4 = 49.5 → 50.
				name: "mixed, total rounds half up to fair",
				answers: answersOf(
					"sleep_hours=6_to_7", "sleep_quality=3", "screens_before_bed=sometimes",
					"training_sessions=0",
					"energy_level=2", "muscle_soreness=often",
					"stress_level=2", "unwind_time=daily",
				),
				wantAreas: [4]int{50, 33, 29, 86}, wantTotal: 50, wantLabel: LabelFair,
			},
			{
				// sleep 3+3+1 = 7/10, training 2+2+1+2 = 7/12 (58.3),
				// wellbeing 3+1 = 4/7 (57.1), stress 3+3 = 6/7 (85.7).
				// Total 271/4 = 67.75.
				name: "mixed, trains often",
				answers: answersOf(
					"sleep_hours=7_to_9", "sleep_quality=4", "screens_before_bed=often",
					"training_sessions=4_5", "rest_days=one", "training_intensity=mostly_hard", "recovery_routine=often",
					"energy_level=4", "muscle_soreness=often",
					"stress_level=2", "unwind_time=daily",
				),
				wantAreas: [4]int{70, 58, 57, 86}, wantTotal: 68, wantLabel: LabelFair,
			},
			{
				// Three perfect areas and stress at 0: total 300/4 = 75
				// exactly, the lowest "good".
				name: "three perfect areas, one zero",
				answers: answersOf(
					"sleep_hours=7_to_9", "sleep_quality=5", "screens_before_bed=rarely",
					"training_sessions=3", "training_intensity=mixed", "recovery_routine=always",
					"energy_level=5", "muscle_soreness=never",
					"stress_level=5", "unwind_time=rarely",
				),
				wantAreas: [4]int{100, 100, 100, 0}, wantTotal: 75, wantLabel: LabelGood,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				s, err := us15Run(t, tt.answers).Score()
				if err != nil {
					t.Fatal(err)
				}
				want := Score{Total: tt.wantTotal, Label: tt.wantLabel}
				for i, a := range Areas {
					want.Areas = append(want.Areas, AreaScore{Area: a, Score: tt.wantAreas[i]})
				}
				if !reflect.DeepEqual(s, want) {
					t.Errorf("Score =\n  %+v\nwant\n  %+v", s, want)
				}
			})
		}
	})

	// 0 and 100 are exact: an area scores 100 only when every answer in it
	// was its question's best, and 0 only when every answer earned nothing.
	// Rounding must never push an imperfect area to 100 or a non-empty one
	// to 0 (that would need an area worth more than 200 points). The same
	// holds for the total, over the areas.
	t.Run("boundaries 0 and 100 are exact", func(t *testing.T) {
		bank := DefaultBank()
		for _, sr := range scoredRuns(t) {
			s, err := sr.run.Score()
			if err != nil {
				t.Fatalf("%s: %v", sr.name, err)
			}
			perfect := make(map[Area]bool, len(Areas))
			empty := make(map[Area]bool, len(Areas))
			for _, a := range Areas {
				perfect[a], empty[a] = true, true
			}
			for _, a := range sr.run.Answers() {
				q, _ := bank.Question(a.QuestionID)
				o, _ := q.Option(a.Value)
				if o.Points != q.MaxPoints() {
					perfect[q.Area] = false
				}
				if o.Points != 0 {
					empty[q.Area] = false
				}
			}
			allPerfect, allEmpty := true, true
			for _, as := range s.Areas {
				if as.Score < 0 || as.Score > 100 {
					t.Errorf("%s: %s = %d, outside 0–100", sr.name, as.Area, as.Score)
				}
				if (as.Score == 100) != perfect[as.Area] {
					t.Errorf("%s: %s = %d, but every answer best = %v", sr.name, as.Area, as.Score, perfect[as.Area])
				}
				if (as.Score == 0) != empty[as.Area] {
					t.Errorf("%s: %s = %d, but every answer worth 0 = %v", sr.name, as.Area, as.Score, empty[as.Area])
				}
				allPerfect = allPerfect && perfect[as.Area]
				allEmpty = allEmpty && empty[as.Area]
			}
			if (s.Total == 100) != allPerfect {
				t.Errorf("%s: total = %d, but every area perfect = %v", sr.name, s.Total, allPerfect)
			}
			if (s.Total == 0) != allEmpty {
				t.Errorf("%s: total = %d, but every area 0 = %v", sr.name, s.Total, allEmpty)
			}
		}
	})

	t.Run("label boundaries", func(t *testing.T) {
		tests := []struct {
			total int
			want  Label
		}{
			{0, LabelNeedsAttention}, {49, LabelNeedsAttention},
			{50, LabelFair}, {74, LabelFair},
			{75, LabelGood}, {100, LabelGood},
		}
		for _, tt := range tests {
			if got := LabelFor(tt.total); got != tt.want {
				t.Errorf("LabelFor(%d) = %q, want %q", tt.total, got, tt.want)
			}
		}
	})

	// The real bank never leaves an area unasked, so a finished run of it
	// always has a score for each area (an empty area is a content bug; see
	// TestScoreFailsForAreaWithoutQuestions for how it is reported).
	t.Run("no area is ever left without questions", func(t *testing.T) {
		bank := DefaultBank()
		for _, p := range allPaths(t, bank) {
			asked := make(map[Area]bool)
			for _, a := range p.answers {
				q, _ := bank.Question(a.QuestionID)
				asked[q.Area] = true
			}
			for _, area := range Areas {
				if !asked[area] {
					t.Errorf("no %s question on path %s", area, p)
				}
			}
		}
	})
}

// us15Paths is every path through the real bank, by question sequence. Only
// training_sessions branches today. A new branch or follow-up adds a path or
// changes one, and then this table must be updated on purpose.
var us15Paths = []struct {
	name      string
	triggers  []string // training_sessions values that lead here
	questions []string
}{
	{
		name:     "does not train",
		triggers: []string{"0"},
		questions: []string{
			"sleep_hours", "sleep_quality", "screens_before_bed",
			"training_sessions",
			"energy_level", "muscle_soreness",
			"stress_level", "unwind_time",
		},
	},
	{
		name:     "trains up to 3 times a week",
		triggers: []string{"1_2", "3"},
		questions: []string{
			"sleep_hours", "sleep_quality", "screens_before_bed",
			"training_sessions", "training_intensity", "recovery_routine",
			"energy_level", "muscle_soreness",
			"stress_level", "unwind_time",
		},
	},
	{
		name:     "trains 4 or more times a week",
		triggers: []string{"4_5", "6_plus"},
		questions: []string{
			"sleep_hours", "sleep_quality", "screens_before_bed",
			"training_sessions", "rest_days", "training_intensity", "recovery_routine",
			"energy_level", "muscle_soreness",
			"stress_level", "unwind_time",
		},
	},
}

// AC: Tests for branching: the follow-up question appears or doesn't, and the
// question count stays within 8–12 on every path.
func TestUS15_Branching(t *testing.T) {
	bank := DefaultBank()
	paths := allPaths(t, bank)

	t.Run("every path is the expected sequence", func(t *testing.T) {
		seen := make(map[string]bool)
		for _, p := range paths {
			v, _ := p.answerTo("training_sessions")
			found := false
			for _, want := range us15Paths {
				for _, trig := range want.triggers {
					if trig != v {
						continue
					}
					found = true
					seen[want.name] = true
					if got := p.questionIDs(); !reflect.DeepEqual(got, want.questions) {
						t.Errorf("training_sessions=%s (%s):\n got  %v\n want %v", v, want.name, got, want.questions)
					}
				}
			}
			if !found {
				t.Errorf("path not in us15Paths, add it on purpose: %s", p)
			}
		}
		for _, want := range us15Paths {
			if !seen[want.name] {
				t.Errorf("expected path %q was never taken", want.name)
			}
		}
		// Every option of training_sessions is in exactly one table entry.
		q, _ := bank.Question("training_sessions")
		var listed []string
		for _, want := range us15Paths {
			listed = append(listed, want.triggers...)
		}
		var values []string
		for _, o := range q.Options {
			values = append(values, o.Value)
		}
		if !reflect.DeepEqual(listed, values) {
			t.Errorf("us15Paths triggers %v, want every training_sessions option once, in order: %v", listed, values)
		}
	})

	t.Run("each follow-up appears exactly when triggered", func(t *testing.T) {
		for _, q := range bank.Questions() {
			if q.ShowIf == nil {
				continue
			}
			var shown, hidden int
			for _, p := range paths {
				switch {
				case asks(p, q.ID) && triggered(p, q):
					shown++
				case !asks(p, q.ID) && !triggered(p, q):
					hidden++
				case asks(p, q.ID):
					t.Errorf("%s asked without its trigger on: %s", q.ID, p)
				default:
					t.Errorf("%s not asked though triggered on: %s", q.ID, p)
				}
			}
			if shown == 0 || hidden == 0 {
				t.Errorf("%s: shown on %d paths, hidden on %d; a follow-up must do both", q.ID, shown, hidden)
			}
		}
	})

	t.Run("every question is reachable", func(t *testing.T) {
		for _, q := range bank.Questions() {
			reached := false
			for _, p := range paths {
				reached = reached || asks(p, q.ID)
			}
			if !reached {
				t.Errorf("%s is never asked on any path", q.ID)
			}
		}
	})

	t.Run("8 to 12 questions on every path", func(t *testing.T) {
		for _, p := range paths {
			n := len(p.answers)
			if n < MinQuestions || n > MaxQuestions {
				t.Errorf("%d questions, want %d–%d: %s", n, MinQuestions, MaxQuestions, p)
			}
			// The progress total the client saw agrees with the length and
			// never grew.
			for i, s := range p.steps {
				if s.Progress.Answered != i {
					t.Errorf("%s: step %d says %d answered", p, i, s.Progress.Answered)
				}
				if s.Progress.Total < n || s.Progress.Total > MaxQuestions {
					t.Errorf("%s: step %d total %d, path has %d (max %d)", p, i, s.Progress.Total, n, MaxQuestions)
				}
				if i > 0 && s.Progress.Total > p.steps[i-1].Progress.Total {
					t.Errorf("%s: total grew at step %d", p, i)
				}
			}
			if last := p.steps[len(p.steps)-1]; !last.Done || last.Progress.Total != n {
				t.Errorf("%s: final step %+v, want done with total %d", p, last, n)
			}
		}
	})
}

// runState is everything a refused answer must leave alone.
type runState struct {
	Step    Step
	Answers []Answer
	Result  *Result // only when finished
}

func stateOf(t *testing.T, r *Run) runState {
	t.Helper()
	s := runState{Step: r.Step(), Answers: r.Answers()}
	if r.Done() {
		res, err := r.Result(ScoringVersion)
		if err != nil {
			t.Fatal(err)
		}
		s.Result = &res
	}
	return s
}

// otherValue is an option of q other than v.
func otherValue(q Question, v string) string {
	for _, o := range q.Options {
		if o.Value != v {
			return o.Value
		}
	}
	return ""
}

// AC: Tests for validation and idempotency (an invalid answer, a duplicate
// answer, a conflicting answer).
//
// At every step of every path, each kind of bad answer is refused with its
// error and leaves the run exactly as it was.
func TestUS15_ValidationAndIdempotency(t *testing.T) {
	bank := DefaultBank()

	type attempt struct {
		name    string
		id, val string
		wantErr error
	}
	// attempts lists the bad answers to try on r, which has given answers.
	attempts := func(r *Run, answers []Answer) []attempt {
		// After the last answer every submit is ErrFinished.
		late := ErrNotCurrentQuestion
		if r.Done() {
			late = ErrFinished
		}
		var out []attempt
		if q, ok := r.Current(); ok {
			out = append(out,
				attempt{"invalid option", q.ID, "not_an_option", ErrInvalidOption},
				attempt{"empty option", q.ID, "", ErrInvalidOption},
				attempt{"option label as value", q.ID, q.Options[0].Label, ErrInvalidOption},
			)
		} else {
			out = append(out, attempt{"answer after finish", "sleep_hours", "7_to_9", ErrFinished})
		}
		for _, a := range answers {
			q, _ := bank.Question(a.QuestionID)
			out = append(out,
				attempt{"duplicate " + a.QuestionID, a.QuestionID, a.Value, late},
				attempt{"conflicting " + a.QuestionID, a.QuestionID, otherValue(q, a.Value), late},
			)
		}
		return out
	}

	for _, p := range allPaths(t, bank) {
		for n := 0; n <= len(p.answers); n++ {
			given := p.answers[:n]
			for _, at := range attempts(us15Resume(t, given), given) {
				r := us15Resume(t, given)
				before := stateOf(t, r)
				err := r.Submit(at.id, at.val)
				where := fmt.Sprintf("%s after %d answers of %s", at.name, n, p)
				if !errors.Is(err, at.wantErr) {
					t.Errorf("%s: error = %v, want %v", where, err, at.wantErr)
				}
				if after := stateOf(t, r); !reflect.DeepEqual(after, before) {
					t.Errorf("%s: run changed:\nbefore %+v\nafter  %+v", where, before, after)
				}
			}
		}
	}

	// A duplicate and a conflict get the same error, so the caller tells
	// them apart from the stored answers. M3 needs this: an identical
	// repeat is idempotent (same response again), a conflict is a 409.
	t.Run("stored answers tell a duplicate from a conflict", func(t *testing.T) {
		for _, p := range allPaths(t, bank) {
			r := us15Resume(t, p.answers)
			for _, a := range p.answers {
				q, _ := bank.Question(a.QuestionID)
				for _, v := range []string{a.Value, otherValue(q, a.Value)} {
					_ = r.Submit(a.QuestionID, v)
					stored, ok := storedAnswer(r, a.QuestionID)
					if !ok || stored != a.Value {
						t.Errorf("%s: stored %s=%q after resubmitting %q, want %q", p, a.QuestionID, stored, v, a.Value)
					}
				}
			}
		}
	})

	// Replaying the same stored answers any number of times gives the same
	// run and result: rebuilding a session is idempotent.
	t.Run("replaying stored answers is idempotent", func(t *testing.T) {
		for _, p := range allPaths(t, bank) {
			first := stateOf(t, us15Resume(t, p.answers))
			for i := 0; i < 3; i++ {
				if again := stateOf(t, us15Resume(t, p.answers)); !reflect.DeepEqual(again, first) {
					t.Fatalf("%s: replay %d differs:\nfirst %+v\nagain %+v", p, i, first, again)
				}
			}
		}
	})

	// A stored record with a duplicate or conflicting answer in it is
	// refused, not trusted (ResumeRun runs the same checks as Submit).
	t.Run("stored record with a repeated answer is refused", func(t *testing.T) {
		for _, p := range allPaths(t, bank) {
			for i, a := range p.answers[:len(p.answers)-1] {
				q, _ := bank.Question(a.QuestionID)
				for _, v := range []string{a.Value, otherValue(q, a.Value)} {
					bad := append(append([]Answer(nil), p.answers[:i+1]...), Answer{QuestionID: a.QuestionID, Value: v})
					bad = append(bad, p.answers[i+1:]...)
					if _, err := ResumeRun(bank, bad); !errors.Is(err, ErrNotCurrentQuestion) {
						t.Errorf("%s: record repeating %s=%s: error = %v, want %v", p, a.QuestionID, v, err, ErrNotCurrentQuestion)
					}
				}
			}
		}
	})
}

func us15Resume(t *testing.T, answers []Answer) *Run {
	t.Helper()
	r, err := ResumeRun(DefaultBank(), answers)
	if err != nil {
		t.Fatalf("replaying %v: %v", answers, err)
	}
	return r
}

// storedAnswer is the answer r has recorded for id.
func storedAnswer(r *Run, id string) (string, bool) {
	for _, a := range r.Answers() {
		if a.QuestionID == id {
			return a.Value, true
		}
	}
	return "", false
}
