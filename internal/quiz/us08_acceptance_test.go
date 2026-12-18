package quiz

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// Acceptance tests for US-08: "Explained suggestions" (docs/user-stories.md).
// One test per acceptance criterion, run against the real question bank over
// scoredRuns (every path, with best, worst and mixed answers; see
// us07_acceptance_test.go).
//
// The HTTP API and the frontend do not exist yet. These tests pin the domain
// contract: M3's GET /sessions/{id}/result must return Run.Suggestions as is
// (id, text, because[]), and M5 must show each suggestion with its "Because
// you answered: ..." list without choosing or reordering anything itself.

// ruleByID looks up a rule of suggestionRules.
func ruleByID(t *testing.T, id string) rule {
	t.Helper()
	for _, ru := range suggestionRules {
		if ru.ID == id {
			return ru
		}
	}
	t.Fatalf("suggestion %q comes from no rule", id)
	return rule{}
}

// firedTagRules are the tag rules that have a matching answer on r.
func firedTagRules(r *Run) []rule {
	var out []rule
	for _, ru := range suggestionRules {
		for _, g := range r.givenAnswers() {
			if len(ru.Tags) > 0 && g.hasAnyTag(ru.Tags) {
				out = append(out, ru)
				break
			}
		}
	}
	return out
}

// AC: Each result has 2–3 suggestions (never fewer than 2, never more than 3).
func TestUS08_TwoToThreeSuggestions(t *testing.T) {
	counts := make(map[int]bool)
	for _, sr := range scoredRuns(t) {
		ss, err := sr.run.Suggestions()
		if err != nil {
			t.Fatalf("%s: %v", sr.name, err)
		}
		if len(ss) < MinSuggestions || len(ss) > MaxSuggestions {
			t.Errorf("%s: %d suggestions %v, want %d-%d", sr.name, len(ss), suggestionIDs(ss), MinSuggestions, MaxSuggestions)
		}
		seen := make(map[string]bool)
		for _, s := range ss {
			if seen[s.ID] {
				t.Errorf("%s: suggestion %q appears twice", sr.name, s.ID)
			}
			seen[s.ID] = true
		}
		counts[len(ss)] = true
	}
	if MinSuggestions != 2 || MaxSuggestions != 3 {
		t.Errorf("bounds are %d-%d, want 2-3", MinSuggestions, MaxSuggestions)
	}
	// Both ends are reached, so neither bound is dead code.
	for _, n := range []int{2, 3} {
		if !counts[n] {
			t.Errorf("no tested run gets %d suggestions", n)
		}
	}
}

// AC: Each suggestion lists the answers that triggered it, e.g. "Because you
// answered: 'Sleep: under 6 hours', 'Screen use before bed: daily'".
func TestUS08_EachSuggestionListsItsTriggeringAnswers(t *testing.T) {
	bank := DefaultBank()

	t.Run("example from the story", func(t *testing.T) {
		r := NewRun(bank)
		for !r.Done() {
			q, _ := r.Current()
			v := extreme(q, true).Value
			switch q.ID {
			case "sleep_hours":
				v = "under_6"
			case "screens_before_bed":
				v = "daily"
			}
			mustSubmit(t, r, q.ID, v)
		}
		got, err := r.Suggestions()
		if err != nil {
			t.Fatal(err)
		}
		var because []string
		for _, s := range got {
			for _, rs := range s.Because {
				because = append(because, rs.Text)
			}
		}
		want := []string{"Sleep per night: Under 6 hours", "Screens before bed: Almost every night"}
		if !reflect.DeepEqual(because, want) {
			t.Errorf("because = %q, want %q", because, want)
		}
	})

	t.Run("every run", func(t *testing.T) {
		for _, sr := range scoredRuns(t) {
			ss, err := sr.run.Suggestions()
			if err != nil {
				t.Fatal(err)
			}
			given := make(map[string]string)
			order := make(map[string]int)
			for i, a := range sr.run.Answers() {
				given[a.QuestionID] = a.Value
				order[a.QuestionID] = i
			}
			for _, s := range ss {
				ru := ruleByID(t, s.ID)
				if len(s.Because) == 0 {
					t.Errorf("%s: %q lists no answers", sr.name, s.ID)
				}
				last := -1
				for _, rs := range s.Because {
					v, ok := given[rs.QuestionID]
					if !ok || v != rs.Answer {
						t.Errorf("%s: %q quotes %s=%s, which was not answered", sr.name, s.ID, rs.QuestionID, rs.Answer)
						continue
					}
					q, _ := bank.Question(rs.QuestionID)
					o, _ := q.Option(rs.Answer)
					if want := q.Topic + ": " + o.Label; rs.Text != want {
						t.Errorf("%s: reason text %q, want %q", sr.name, rs.Text, want)
					}
					if q.Area != ru.Area {
						t.Errorf("%s: %q (%s) quotes %q from %s", sr.name, s.ID, ru.Area, q.ID, q.Area)
					}
					// A tag rule quotes exactly the answers that carry its tags.
					if len(ru.Tags) > 0 && !(givenAnswer{q, o}).hasAnyTag(ru.Tags) {
						t.Errorf("%s: %q quotes %s=%s, which has none of its tags", sr.name, s.ID, q.ID, o.Value)
					}
					if order[rs.QuestionID] <= last {
						t.Errorf("%s: %q lists answers out of order", sr.name, s.ID)
					}
					last = order[rs.QuestionID]
				}
				if len(ru.Tags) > 0 {
					for _, g := range sr.run.givenAnswers() {
						if g.hasAnyTag(ru.Tags) && !containsReason(s.Because, g.question.ID) {
							t.Errorf("%s: %q leaves out triggering answer %s", sr.name, s.ID, g.question.ID)
						}
					}
				}
			}
		}
	})

	t.Run("result shape", func(t *testing.T) {
		checkFields(t, reflect.TypeOf(Suggestion{}), []string{"Because", "ID", "Text"})
		checkFields(t, reflect.TypeOf(Reason{}), []string{"Answer", "QuestionID", "Text"})
		for _, sr := range scoredRuns(t) {
			ss, _ := sr.run.Suggestions()
			raw, err := json.Marshal(ss)
			if err != nil {
				t.Fatal(err)
			}
			var got []struct {
				ID      string `json:"id"`
				Text    string `json:"text"`
				Because []struct {
					QuestionID string `json:"questionId"`
					Answer     string `json:"answer"`
					Text       string `json:"text"`
				} `json:"because"`
			}
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&got); err != nil {
				t.Fatalf("%s: suggestions JSON %s: %v", sr.name, raw, err)
			}
			lower := strings.ToLower(string(raw))
			for _, key := range []string{`"points"`, `"tags"`, `"area"`} {
				if strings.Contains(lower, key) {
					t.Errorf("%s: suggestions JSON contains %s: %s", sr.name, key, raw)
				}
			}
		}
	})
}

func containsReason(rs []Reason, questionID string) bool {
	for _, r := range rs {
		if r.QuestionID == questionID {
			return true
		}
	}
	return false
}

// AC: Suggestions are chosen by clear rules (the weakest areas and specific
// answers first).
//
// The rules are documented on Run.Suggestions. This checks their effect on
// every tested run, independently of how they are coded.
func TestUS08_ChosenByClearRules(t *testing.T) {
	for _, sr := range scoredRuns(t) {
		ss, err := sr.run.Suggestions()
		if err != nil {
			t.Fatal(err)
		}
		score, _ := sr.run.Score()
		areaScore := make(map[Area]int)
		for _, as := range score.Areas {
			areaScore[as.Area] = as.Score
		}
		fired := firedTagRules(sr.run)

		// Specific answers first: tag rules fill the list as far as they
		// can, and a general fallback only fills a gap up to the minimum.
		tagShown, fallbacks := 0, 0
		for i, s := range ss {
			ru := ruleByID(t, s.ID)
			if len(ru.Tags) > 0 {
				tagShown++
				if fallbacks > 0 {
					t.Errorf("%s: tag rule %q comes after a fallback", sr.name, s.ID)
				}
			} else {
				fallbacks++
				for _, prev := range ss[:i] {
					if ruleByID(t, prev.ID).Area == ru.Area {
						t.Errorf("%s: fallback %q repeats an area already covered", sr.name, s.ID)
					}
				}
			}
		}
		if want := min(len(fired), MaxSuggestions); tagShown != want {
			t.Errorf("%s: %d tag suggestions shown, %d fired, want %d", sr.name, tagShown, len(fired), want)
		}
		if fallbacks > 0 && len(ss) != MinSuggestions {
			t.Errorf("%s: fallbacks pad the list to %d, want only up to %d", sr.name, len(ss), MinSuggestions)
		}

		// Weakest areas first: shown tag suggestions go from the weakest
		// area up, and no fired rule left out is in a weaker area than the
		// last one shown.
		lastScore := -1
		for _, s := range ss[:tagShown] {
			sc := areaScore[ruleByID(t, s.ID).Area]
			if sc < lastScore {
				t.Errorf("%s: %v are not ordered from the weakest area", sr.name, suggestionIDs(ss))
			}
			lastScore = sc
		}
		shown := make(map[string]bool)
		for _, s := range ss {
			shown[s.ID] = true
		}
		for _, ru := range fired {
			if !shown[ru.ID] && areaScore[ru.Area] < lastScore {
				t.Errorf("%s: left out %q (%s %d) for weaker-ranked %v",
					sr.name, ru.ID, ru.Area, areaScore[ru.Area], suggestionIDs(ss))
			}
		}
		// Fallbacks go to the weakest areas without a suggestion.
		for _, s := range ss[tagShown:] {
			fa := ruleByID(t, s.ID).Area
			for _, a := range Areas {
				covered := false
				for _, o := range ss {
					covered = covered || ruleByID(t, o.ID).Area == a
				}
				if !covered && areaScore[a] < areaScore[fa] {
					t.Errorf("%s: fallback %q (%s %d) chosen over weaker %s %d",
						sr.name, s.ID, fa, areaScore[fa], a, areaScore[a])
				}
			}
		}

		// Rules, not chance: the same answers always give the same
		// suggestions, also after the run is rebuilt from storage (US-13).
		again, err := ResumeRun(DefaultBank(), sr.run.Answers())
		if err != nil {
			t.Fatal(err)
		}
		ss2, _ := again.Suggestions()
		if !reflect.DeepEqual(ss, ss2) {
			t.Errorf("%s: suggestions differ after replay:\n%+v\n%+v", sr.name, ss, ss2)
		}
	}

	// All-best answers have nothing specific to fix, so the two weakest
	// areas (all at 100, so the first two in area order) get a fallback.
	r := NewRun(DefaultBank())
	for !r.Done() {
		q, _ := r.Current()
		mustSubmit(t, r, q.ID, extreme(q, true).Value)
	}
	ss, err := r.Suggestions()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := suggestionIDs(ss), []string{"keep_sleep", "keep_training"}; !reflect.DeepEqual(got, want) {
		t.Errorf("all best answers: suggestions %v, want %v", got, want)
	}
}

// AC: Suggestions cover general habits only: no diagnoses, medication,
// supplements or doses.
func TestUS08_GeneralHabitsOnly(t *testing.T) {
	fromRules := make(map[string]string)
	for _, ru := range suggestionRules {
		fromRules[ru.ID] = ru.Text
		if m := forbiddenContent.FindString(ru.Text); m != "" {
			t.Errorf("rule %q contains forbidden word %q: %q", ru.ID, m, ru.Text)
		}
	}
	for _, sr := range scoredRuns(t) {
		ss, _ := sr.run.Suggestions()
		for _, s := range ss {
			// Every text shown comes from the reviewed rule table, and so
			// does every quoted answer (from the reviewed question content).
			if s.Text != fromRules[s.ID] {
				t.Errorf("%s: %q has text %q, not the rule's", sr.name, s.ID, s.Text)
			}
			for _, rs := range s.Because {
				if m := forbiddenContent.FindString(rs.Text); m != "" {
					t.Errorf("%s: reason %q contains forbidden word %q", sr.name, rs.Text, m)
				}
			}
		}
	}
}
