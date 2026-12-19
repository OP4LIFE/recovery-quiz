package frontend

import (
	"reflect"
	"strings"
	"testing"
)

// Acceptance test for US-18's frontend criterion (docs/user-stories.md); the
// others are in internal/quiz and internal/api (us18_acceptance_test.go).
//
// The behaviour runs in JavaScript against this same server ("US-18 AC5" in
// js/us18.test.js): Back shows every previous question with the answer
// given, and a change after Back, or from the result, ends at a recomputed
// result. Here: the page has the buttons and main.js draws them and the
// marked answer, and in a headless browser 360 px wide the layout walk
// (testdata/us05_layout.js) goes back from the result through the
// questions, measuring each screen.

// AC: The frontend has a Back button that shows the previous question with
// the given answer marked.
func TestUS18_BackButtonShowsPreviousAnswerMarked(t *testing.T) {
	runNode(t, newSite(t), nil, `^US-18 AC5:`)

	page := parsePage(t, "index.html")
	for _, id := range []string{"back-button", "change-button"} {
		b := page.byID(t, id)
		if b.tag != "button" {
			t.Errorf("#%s is a <%s>, want a button", id, b.tag)
			continue
		}
		if class, _ := b.attr("class"); class != "secondary" {
			t.Errorf("#%s has class %q, want secondary (a tap target of at least 44 px)", id, class)
		}
		if _, hidden := b.attr("hidden"); !hidden {
			t.Errorf("#%s is not hidden on load: there is nothing to go back to yet", id)
		}
	}

	main := readWeb(t, "main.js")
	for _, want := range []string{
		// Shown only when there is a question to go back to.
		`backButton.hidden = !(state.screen === "question" && canGoBack);`,
		`changeButton.hidden = !(state.screen === "result" && canGoBack);`,
		`backButton.addEventListener("click", () => app.back());`,
		`changeButton.addEventListener("click", () => app.back());`,
		// The answer given is marked, for screen readers too.
		`b.setAttribute("aria-pressed", String(o.value === given));`,
	} {
		if !strings.Contains(main, want) {
			t.Errorf("main.js does not contain %q", want)
		}
	}
	css := readWeb(t, "styles.css")
	if !strings.Contains(css, `.option[aria-pressed="true"]`) {
		t.Error(`styles.css does not mark the answer given (.option[aria-pressed="true"])`)
	}

	t.Run("in a browser 360 px wide", func(t *testing.T) {
		for _, w := range layoutWalks(t) {
			backs := 0
			for i, s := range w.Screens {
				question := strings.HasPrefix(s.Name, "question ") || strings.HasPrefix(s.Name, "back ")
				if !question {
					continue
				}
				first := s.Name == "question 1"
				if s.BackButton == nil && !first && s.Name != "back 0" {
					t.Errorf("%s/%s: no Back button", w.Pick, s.Name)
				}
				if s.BackButton != nil && (first || s.Name == "back 0") {
					t.Errorf("%s/%s: a Back button on the first question", w.Pick, s.Name)
				}
				if b := s.BackButton; b != nil && (b.Width < minTapTarget || b.Height < minTapTarget) {
					t.Errorf("%s/%s: Back is %.0f × %.0f px, want at least %d × %d", w.Pick, s.Name, b.Width, b.Height, minTapTarget, minTapTarget)
				}
				if !strings.HasPrefix(s.Name, "back ") {
					if s.Marked != "" {
						t.Errorf("%s/%s: a new question has %q marked", w.Pick, s.Name, s.Marked)
					}
					continue
				}
				backs++
				// The question shown by Back is the one answered before,
				// with the option tapped then marked.
				var asked *layoutScreen
				for j := range w.Screens[:i] {
					if w.Screens[j].Question == s.Question && strings.HasPrefix(w.Screens[j].Name, "question ") {
						asked = &w.Screens[j]
					}
				}
				if asked == nil {
					t.Errorf("%s/%s: Back shows a question that was never asked", w.Pick, s.Name)
				} else if s.Marked == "" || s.Marked != asked.Tapped {
					t.Errorf("%s/%s: marked %q, want the answer given, %q", w.Pick, s.Name, s.Marked, asked.Tapped)
				}
			}
			if backs < 2 {
				t.Errorf("%s: went back %d times, want Change answers and Back to be walked", w.Pick, backs)
			}
			// Keeping every answer leads to the same result.
			last := w.Screens[len(w.Screens)-1]
			if last.Name != "result again" || !reflect.DeepEqual(last.Result, resultScreen(t, w)) {
				t.Errorf("%s: after going back and keeping every answer, the walk ended on %s with %+v, want the same result", w.Pick, last.Name, last.Result)
			}
		}
	})
}
