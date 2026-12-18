package frontend

import (
	"strings"
	"testing"
)

// Acceptance test for US-06's frontend part (docs/user-stories.md); the
// criteria themselves are in internal/quiz/us06_acceptance_test.go.

// AC: It is calculated on the server, not in the browser.
func TestUS06_ScoreIsCalculatedOnTheServer(t *testing.T) {
	// The page shows the total and label of GET /result as sent, and
	// resultView shows a total that does not follow from the areas as is.
	runNode(t, newSite(t), nil, `^US-06 AC3:`)

	// main.js shows the total only through resultView.
	main := readWeb(t, "main.js")
	if !strings.Contains(main, "resultTotal.textContent = view.total;") {
		t.Error("main.js does not show resultView's total")
	}
}
