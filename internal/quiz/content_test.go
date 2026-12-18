package quiz

import (
	"regexp"
	"strings"
	"testing"
)

// These tests guard the built-in question content (US-02). They are written
// as invariants, not as a copy of the content, so editing wording or points
// does not break them, but breaking a rule does.

func TestDefaultBankIsValid(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("DefaultBank() panicked: %v", r)
		}
	}()
	DefaultBank()
}

// Every area must have at least two questions, so one answer alone never
// decides an area score. (That a run covers all areas at all is US-02's
// acceptance test.)
func TestDefaultBankCoversAllAreas(t *testing.T) {
	b := DefaultBank()
	for _, a := range Areas {
		if got := len(b.InArea(a)); got < 2 {
			t.Errorf("area %q has %d questions, want at least 2", a, got)
		}
	}
	for _, q := range b.Questions() {
		if !q.Area.Valid() {
			t.Errorf("question %q has unknown area %q", q.ID, q.Area)
		}
	}
}

// Every question has a 0-point answer, so the worst answers give an area score
// of exactly 0 (and the best give exactly 100, by MaxPoints). The 0/100
// boundaries in US-06, US-07 and US-15 depend on this.
func TestDefaultBankEveryQuestionCanScoreZero(t *testing.T) {
	for _, q := range DefaultBank().Questions() {
		minPts := q.Options[0].Points
		for _, o := range q.Options {
			minPts = min(minPts, o.Points)
		}
		if minPts != 0 {
			t.Errorf("question %q: lowest option is worth %d points, want 0", q.ID, minPts)
		}
	}
}

// Every tag in the content is declared, and every declared tag is used.
// A misspelled tag would otherwise make a suggestion rule silently never fire.
func TestDefaultBankTagsMatchKnownTags(t *testing.T) {
	known := make(map[Tag]bool, len(KnownTags))
	for _, tag := range KnownTags {
		if known[tag] {
			t.Errorf("KnownTags lists %q twice", tag)
		}
		known[tag] = true
	}

	used := make(map[Tag]bool)
	for _, q := range DefaultBank().Questions() {
		for _, o := range q.Options {
			for _, tag := range o.Tags {
				if !known[tag] {
					t.Errorf("question %q option %q uses undeclared tag %q", q.ID, o.Value, tag)
				}
				used[tag] = true
			}
		}
	}
	for _, tag := range KnownTags {
		if !used[tag] {
			t.Errorf("tag %q is declared but no option uses it", tag)
		}
	}
}

// Tags flag a weak answer, so the best answer to a question must never carry
// one: otherwise a perfect score could still produce a "fix this" suggestion.
func TestDefaultBankBestAnswersHaveNoTags(t *testing.T) {
	for _, q := range DefaultBank().Questions() {
		maxPts := q.MaxPoints()
		for _, o := range q.Options {
			if o.Points == maxPts && len(o.Tags) > 0 {
				t.Errorf("question %q: best option %q carries tags %v", q.ID, o.Value, o.Tags)
			}
		}
	}
}

// Question IDs and option values are stored in sessions. Removing or renaming
// one would break sessions that are in progress and results already given.
// Add to this list when new content is released; never remove from it.
func TestReleasedIDsAreStable(t *testing.T) {
	released := map[string][]string{
		"sleep_hours":        {"under_6", "6_to_7", "7_to_9", "over_9"},
		"sleep_quality":      {"1", "2", "3", "4", "5"},
		"screens_before_bed": {"rarely", "sometimes", "often", "daily"},
		"training_sessions":  {"0", "1_2", "3", "4_5", "6_plus"},
		"rest_days":          {"none", "one", "two_plus"},
		"training_intensity": {"mostly_easy", "mixed", "mostly_hard", "all_hard"},
		"recovery_routine":   {"always", "often", "rarely", "never"},
		"energy_level":       {"1", "2", "3", "4", "5"},
		"muscle_soreness":    {"never", "sometimes", "often", "almost_always"},
		"stress_level":       {"1", "2", "3", "4", "5"},
		"unwind_time":        {"daily", "few_times_week", "once_week", "rarely"},
	}
	b := DefaultBank()
	for id, values := range released {
		q, ok := b.Question(id)
		if !ok {
			t.Errorf("released question %q is missing", id)
			continue
		}
		for _, v := range values {
			if _, ok := q.Option(v); !ok {
				t.Errorf("released option %q of question %q is missing", v, id)
			}
		}
	}
}

// The quiz covers general habits only: no diagnoses, medication, supplements
// or doses (US-08), and it never asks for personal data (US-01, US-09).
func TestDefaultBankHasNoForbiddenContent(t *testing.T) {
	for _, q := range DefaultBank().Questions() {
		texts := []string{q.Text, q.Topic}
		for _, o := range q.Options {
			texts = append(texts, o.Label)
		}
		for _, s := range texts {
			if m := forbiddenContent.FindString(s); m != "" {
				t.Errorf("question %q contains forbidden word %q in %q", q.ID, m, s)
			}
		}
	}
}

// forbiddenContent matches words that have no place in a quiz about general
// habits: diagnoses, medication, supplements, doses (US-08) and personal data
// (US-01, US-09). Question content and suggestion texts are checked with it.
var forbiddenContent = regexp.MustCompile(`(?i)\b(` + strings.Join([]string{
	`diagnos\w*`, `disorder`, `disease`, `insomnia`, `apnea`, `depress\w*`, `anxiety`,
	`medic\w*`, `drugs?`, `pills?`, `prescri\w*`, `supplements?`, `doses?`, `dosage`, `mg`,
	`melatonin`, `vitamins?`, `caffeine`, `alcohol`,
	`name`, `e-?mail`, `age`, `birth\w*`, `address`, `phone number`, `weight`, `height`,
}, "|") + `)\b`)

// Every built-in question has a short topic, so a suggestion can quote
// "Topic: answer" instead of the whole question (US-08). Topics are unique, so
// two quoted answers never look like the same question.
func TestDefaultBankEveryQuestionHasATopic(t *testing.T) {
	seen := make(map[string]string)
	for _, q := range DefaultBank().Questions() {
		if q.Topic == "" {
			t.Errorf("question %q has no topic", q.ID)
			continue
		}
		if other, ok := seen[q.Topic]; ok {
			t.Errorf("questions %q and %q share the topic %q", other, q.ID, q.Topic)
		}
		seen[q.Topic] = q.ID
	}
}

// The question order is part of the quiz and must not change from one call to
// the next (US-13).
func TestDefaultBankOrderIsStable(t *testing.T) {
	want := defaultQuestions()
	for i := 0; i < 5; i++ {
		got := DefaultBank().Questions()
		if len(got) != len(want) {
			t.Fatalf("got %d questions, want %d", len(got), len(want))
		}
		for j := range want {
			if got[j].ID != want[j].ID {
				t.Fatalf("question %d is %q, want %q", j, got[j].ID, want[j].ID)
			}
		}
	}
}
