package frontend

import (
	"strings"
	"testing"
)

// Acceptance test for US-08's frontend part (docs/user-stories.md); the
// criteria themselves are in internal/quiz/us08_acceptance_test.go.

// AC: Each suggestion lists the answers that triggered it, e.g. "Because
// you answered: 'Sleep: under 6 hours', ...".
func TestUS08_EachSuggestionListsItsTriggeringAnswers(t *testing.T) {
	runNode(t, newSite(t), nil, `^US-08 AC2:`)

	// In a browser, 360 px wide: 2–3 suggestions, each with its reasons.
	because := map[string]string{
		"en": "Because you answered: “",
		"sl": "Ker ste odgovorili: “", // US-20
	}
	for _, w := range layoutWalks(t) {
		r := resultScreen(t, w)
		if n := len(r.Suggestions); n < 2 || n > 3 {
			t.Errorf("pick %s: %d suggestions shown, want 2–3", w.Pick, n)
		}
		for i, s := range r.Suggestions {
			if strings.TrimSpace(s.Text) == "" {
				t.Errorf("pick %s: suggestion %d has no text", w.Pick, i+1)
			}
			if !strings.HasPrefix(s.Because, because[w.Lang]) {
				t.Errorf("pick %s: suggestion %d does not say which answers led to it: %q", w.Pick, i+1, s.Because)
			}
		}
	}
}
