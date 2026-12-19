package frontend

import (
	"strconv"
	"testing"
)

// Acceptance test for US-07's frontend criterion (docs/user-stories.md); the
// others are in internal/quiz/us07_acceptance_test.go.

// AC: Shown visually (bars or similar).
func TestUS07_ShownVisuallyAsBars(t *testing.T) {
	// The page's areas are the server's, in order, with its scores.
	runNode(t, newSite(t), nil, `^US-07 AC2:`)

	// The bar is a <meter> of 0–100, so screen readers get the value too.
	page := parsePage(t, "index.html")
	if !isInside(page.byID(t, "result-screen"), page.byID(t, "result-areas")) {
		t.Error("#result-areas is not on the result screen")
	}

	// In a browser, 360 px wide: four named bars, as long as their scores.
	areaNames := map[string][]string{
		"en": {"Sleep", "Training", "Wellbeing", "Stress"},
		"sl": {"Spanje", "Trening", "Počutje", "Stres"}, // US-20
	}
	for _, w := range layoutWalks(t) {
		names := areaNames[w.Lang]
		r := resultScreen(t, w)
		if len(r.Areas) != len(names) {
			t.Fatalf("pick %s: %d areas shown, want %d", w.Pick, len(r.Areas), len(names))
		}
		track := 0.0
		for i, a := range r.Areas {
			if a.Name != names[i] {
				t.Errorf("pick %s: area %d is %q, want %q", w.Pick, i+1, a.Name, names[i])
			}
			if a.Bar == nil {
				t.Errorf("pick %s: %s has no bar", w.Pick, a.Name)
				continue
			}
			score, err := strconv.Atoi(a.Score)
			if err != nil || score < 0 || score > 100 {
				t.Errorf("pick %s: %s score %q, want 0–100", w.Pick, a.Name, a.Score)
			}
			if a.Bar.Max != 100 || a.Bar.Value != float64(score) {
				t.Errorf("pick %s: %s bar = %v of %v, want %d of 100", w.Pick, a.Name, a.Bar.Value, a.Bar.Max, score)
			}
			if a.Bar.Height < 4 || a.Bar.Width < 200 {
				t.Errorf("pick %s: %s bar is %.0f×%.0f px, too small to see", w.Pick, a.Name, a.Bar.Width, a.Bar.Height)
			}
			if i == 0 {
				track = a.Bar.Width
			} else if a.Bar.Width != track {
				t.Errorf("pick %s: %s bar is %.0f px wide, the others %.0f: bars must share one scale", w.Pick, a.Name, a.Bar.Width, track)
			}
		}
	}
}

// resultScreen is the result's details as the browser showed them at the
// end of a layout walk's quiz (before it goes back, US-18).
func resultScreen(t *testing.T, w layoutWalk) *layoutResult {
	t.Helper()
	for _, s := range w.Screens {
		if s.Name == "result" && s.Result != nil {
			return s.Result
		}
	}
	t.Fatalf("pick %s: the walk did not reach the result screen", w.Pick)
	return nil
}
