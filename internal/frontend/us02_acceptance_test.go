package frontend

import (
	"strings"
	"testing"
)

// Acceptance test for US-02's frontend criterion (docs/user-stories.md); the
// others are in internal/quiz/us02_acceptance_test.go.

// AC: One question per screen, with a progress indicator (e.g. "4 / 10").
func TestUS02_OneQuestionPerScreenWithProgress(t *testing.T) {
	// The real app against the real API, on several paths: each state holds
	// one question with its progress, until the result.
	runNode(t, newSite(t), nil, `^US-02 AC3:`)

	// The question screen has room for exactly one question: one heading,
	// one set of options, and the progress above them, as text and as a bar.
	page := parsePage(t, "index.html")
	screen := page.byID(t, "question-screen")
	if n := len(screen.byTag("h2")); n != 1 {
		t.Errorf("the question screen has %d headings, want 1 (the question)", n)
	}
	for _, id := range []string{"progress", "progress-bar", "question-text", "options"} {
		if !isInside(screen, page.byID(t, id)) {
			t.Errorf("#%s is not on the question screen", id)
		}
	}
	if tag := page.byID(t, "progress-bar").tag; tag != "progress" {
		t.Errorf("#progress-bar is a <%s>, want a <progress>", tag)
	}

	// main.js shows the server's progress, "Question n of total" (in the
	// page's language, US-20), and builds
	// the options of the current question only, replacing the last ones.
	main := readWeb(t, "main.js")
	for _, want := range []string{
		`progress.textContent = t(language, "progress", { n: p.answered + 1, total: p.total });`,
		"progressBar.max = p.total;",
		"progressBar.value = p.answered;",
		"options.replaceChildren(",
	} {
		if !strings.Contains(main, want) {
			t.Errorf("main.js does not contain %q", want)
		}
	}
}
