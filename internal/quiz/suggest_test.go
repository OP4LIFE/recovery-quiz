package quiz

import (
	"errors"
	"reflect"
	"testing"
)

// Unit tests for suggestions (US-08). The ranking tests use a small bank so
// the expected order can be worked out by hand; the rule-table tests guard
// suggestionRules against the real content.

// opt is an option whose value and label are both value.
func opt(value string, points int, tags ...Tag) Option {
	return Option{Value: value, Label: value, Points: points, Tags: tags}
}

func choiceQ(id string, area Area, topic string, opts ...Option) Question {
	return Question{ID: id, Area: area, Kind: KindSingleChoice, Text: id + "?", Topic: topic, Options: opts}
}

// suggestBank has one or two tagged questions per area. Maximums: sleep 3+3,
// training 2, wellbeing 2, stress 2.
func suggestBank(t *testing.T) *Bank {
	return mustBank(t,
		choiceQ("s1", AreaSleep, "Hours", opt("o0", 0, TagShortSleep), opt("o1", 1, TagShortSleep), opt("o2", 3)),
		choiceQ("s2", AreaSleep, "", opt("o0", 0, TagScreensBeforeBed), opt("o1", 3)),
		choiceQ("t1", AreaTraining, "Intensity", opt("o0", 0, TagHighIntensity), opt("o1", 2)),
		choiceQ("w1", AreaWellbeing, "Energy", opt("o0", 0, TagLowEnergy), opt("o1", 2)),
		choiceQ("x1", AreaStress, "Stress", opt("o0", 0, TagHighStress), opt("o1", 1), opt("o2", 2)),
	)
}

func suggestionIDs(ss []Suggestion) []string {
	ids := make([]string, len(ss))
	for i, s := range ss {
		ids[i] = s.ID
	}
	return ids
}

func reasonIDs(s Suggestion) []string {
	ids := make([]string, len(s.Because))
	for i, r := range s.Because {
		ids[i] = r.QuestionID
	}
	return ids
}

func TestSuggestionsRanking(t *testing.T) {
	tests := []struct {
		name    string
		values  []string // answers to s1, s2, t1, w1, x1
		want    []string // suggestion IDs, in order
		reasons [][]string
	}{
		{
			name:    "weakest area first",
			values:  []string{"o1", "o1", "o1", "o1", "o0"}, // sleep 67, stress 0
			want:    []string{"calm_minutes", "sleep_duration"},
			reasons: [][]string{{"x1"}, {"s1"}},
		},
		{
			name:    "equal area scores go in area order",
			values:  []string{"o2", "o1", "o0", "o0", "o2"}, // training 0, wellbeing 0
			want:    []string{"easier_sessions", "daily_energy"},
			reasons: [][]string{{"t1"}, {"w1"}},
		},
		{
			name:    "within an area the answers that lost most points first",
			values:  []string{"o1", "o0", "o1", "o1", "o2"}, // s1 lost 2, s2 lost 3
			want:    []string{"screens_off", "sleep_duration"},
			reasons: [][]string{{"s2"}, {"s1"}},
		},
		{
			name:    "equal losses go in rule order",
			values:  []string{"o0", "o0", "o1", "o1", "o2"}, // both lost 3
			want:    []string{"sleep_duration", "screens_off"},
			reasons: [][]string{{"s1"}, {"s2"}},
		},
		{
			name:    "at most three",
			values:  []string{"o0", "o0", "o0", "o0", "o0"}, // five rules fire, all areas 0
			want:    []string{"sleep_duration", "screens_off", "easier_sessions"},
			reasons: [][]string{{"s1"}, {"s2"}, {"t1"}},
		},
		{
			name:    "one rule fires: a fallback for the weakest other area",
			values:  []string{"o2", "o1", "o0", "o1", "o2"},
			want:    []string{"easier_sessions", "keep_sleep"},
			reasons: [][]string{{"t1"}, {"s1", "s2"}},
		},
		{
			name:    "no rule fires: fallbacks for the two weakest areas",
			values:  []string{"o2", "o1", "o1", "o1", "o2"}, // all 100
			want:    []string{"keep_sleep", "keep_training"},
			reasons: [][]string{{"s1", "s2"}, {"t1"}},
		},
		{
			name:    "fallback quotes only the answers that lost points",
			values:  []string{"o1", "o1", "o1", "o1", "o1"}, // x1=o1 has no tag; sleep 67, stress 50
			want:    []string{"sleep_duration", "keep_stress"},
			reasons: [][]string{{"s1"}, {"x1"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := finished(t, suggestBank(t), tt.values...)
			got, err := r.Suggestions()
			if err != nil {
				t.Fatal(err)
			}
			if ids := suggestionIDs(got); !reflect.DeepEqual(ids, tt.want) {
				t.Fatalf("suggestions = %v, want %v", ids, tt.want)
			}
			for i, s := range got {
				if ids := reasonIDs(s); !reflect.DeepEqual(ids, tt.reasons[i]) {
					t.Errorf("%s: because %v, want %v", s.ID, ids, tt.reasons[i])
				}
			}
		})
	}
}

func TestSuggestionReasonText(t *testing.T) {
	r := finished(t, suggestBank(t), "o0", "o0", "o1", "o1", "o2")
	got, err := r.Suggestions()
	if err != nil {
		t.Fatal(err)
	}
	want := []Suggestion{
		{ID: "sleep_duration", Because: []Reason{{QuestionID: "s1", Answer: "o0", Text: "Hours: o0"}}},
		// s2 has no topic, so its question text is quoted.
		{ID: "screens_off", Because: []Reason{{QuestionID: "s2", Answer: "o0", Text: "s2?: o0"}}},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d suggestions, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].ID != want[i].ID || !reflect.DeepEqual(got[i].Because, want[i].Because) {
			t.Errorf("suggestion %d = %+v, want %+v", i, got[i], want[i])
		}
		if got[i].Text == "" {
			t.Errorf("suggestion %q has no text", got[i].ID)
		}
	}
}

func TestSuggestionsNeedAFinishedRun(t *testing.T) {
	bank := suggestBank(t)
	r := NewRun(bank)
	mustSubmit(t, r, "s1", "o0")
	before := r.Answers()
	if _, err := r.Suggestions(); !errors.Is(err, ErrNotFinished) {
		t.Fatalf("error = %v, want %v", err, ErrNotFinished)
	}
	if !reflect.DeepEqual(r.Answers(), before) || r.Progress().Answered != 1 {
		t.Errorf("Suggestions changed an unfinished run")
	}
}

func TestSuggestionsDoNotChangeTheRun(t *testing.T) {
	r := finished(t, suggestBank(t), "o0", "o1", "o0", "o1", "o0")
	before := r.Answers()
	first, err := r.Suggestions()
	if err != nil {
		t.Fatal(err)
	}
	// A caller editing the result must not affect later results.
	first[0].Because[0].Text = "changed"
	first[0].Because = nil
	second, _ := r.Suggestions()
	if second[0].Because == nil || second[0].Because[0].Text == "changed" {
		t.Errorf("results share memory: %+v", second[0])
	}
	if !reflect.DeepEqual(r.Answers(), before) {
		t.Errorf("Suggestions changed the run's answers")
	}
}

// --- The rule table, against the real content ---

func TestSuggestionRulesAreWellFormed(t *testing.T) {
	known := make(map[Tag]bool, len(KnownTags))
	for _, tag := range KnownTags {
		known[tag] = true
	}
	ids := make(map[string]bool)
	for _, ru := range suggestionRules {
		if ru.ID == "" || ru.Text == "" {
			t.Errorf("rule %+v has no ID or text", ru)
		}
		if ids[ru.ID] {
			t.Errorf("rule ID %q is used twice", ru.ID)
		}
		ids[ru.ID] = true
		if !ru.Area.Valid() {
			t.Errorf("rule %q has unknown area %q", ru.ID, ru.Area)
		}
		for _, tag := range ru.Tags {
			if !known[tag] {
				t.Errorf("rule %q uses undeclared tag %q", ru.ID, tag)
			}
		}
		if m := forbiddenContent.FindString(ru.Text); m != "" {
			t.Errorf("rule %q contains forbidden word %q", ru.ID, m)
		}
	}
}

// Every tag leads to a suggestion; otherwise tagging an answer would do
// nothing.
func TestEveryTagHasARule(t *testing.T) {
	for _, tag := range KnownTags {
		found := false
		for _, ru := range suggestionRules {
			for _, rt := range ru.Tags {
				found = found || rt == tag
			}
		}
		if !found {
			t.Errorf("tag %q triggers no suggestion rule", tag)
		}
	}
}

// Fallbacks make sure there are always MinSuggestions; each area needs
// exactly one, so the choice is unambiguous.
func TestEveryAreaHasOneFallback(t *testing.T) {
	for _, area := range Areas {
		n := 0
		for _, ru := range suggestionRules {
			if len(ru.Tags) == 0 && ru.Area == area {
				n++
			}
		}
		if n != 1 {
			t.Errorf("area %q has %d fallback rules, want 1", area, n)
		}
	}
}

// A rule is ranked by its area's score, so its tags must only appear on
// questions of that area.
func TestRuleAreaMatchesItsTags(t *testing.T) {
	for _, q := range DefaultBank().Questions() {
		for _, o := range q.Options {
			for _, tag := range o.Tags {
				for _, ru := range suggestionRules {
					for _, rt := range ru.Tags {
						if rt == tag && ru.Area != q.Area {
							t.Errorf("rule %q (area %s) uses tag %q, which is on %q in area %s",
								ru.ID, ru.Area, tag, q.ID, q.Area)
						}
					}
				}
			}
		}
	}
}

// Rule IDs are sent to clients, which may show their own text for them.
// Add to this list when a rule is released; never remove from it.
func TestReleasedSuggestionIDsAreStable(t *testing.T) {
	released := []string{
		"sleep_duration", "sleep_environment", "screens_off",
		"start_moving", "rest_days", "easier_sessions", "cool_down",
		"daily_energy", "ease_soreness",
		"calm_minutes", "plan_downtime",
		"keep_sleep", "keep_training", "keep_wellbeing", "keep_stress",
	}
	have := make(map[string]bool)
	for _, ru := range suggestionRules {
		have[ru.ID] = true
	}
	for _, id := range released {
		if !have[id] {
			t.Errorf("released suggestion %q is missing", id)
		}
	}
}
