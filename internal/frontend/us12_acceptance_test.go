package frontend

import (
	"strings"
	"testing"
)

// Acceptance test for US-12's frontend criterion (docs/user-stories.md); the
// others are in internal/api/us12_acceptance_test.go.
//
// The behaviour runs in JavaScript against this same server ("US-12 AC4" in
// js/us12.test.js): with every request held in flight, the app is busy and
// further taps on Start or on any option send nothing. Here: main.js
// disables every button while the app is busy, and ignores clicks on a
// disabled option.

// AC: The frontend disables the button while a request is in flight.
func TestUS12_FrontendDisablesButtonsWhileInFlight(t *testing.T) {
	runNode(t, newSite(t), nil, `^US-12 AC4:`)

	main := readWeb(t, "main.js")
	for _, want := range []string{
		"startButton.disabled = state.busy;",
		"resumeRetry.disabled = state.busy;",
		"backButton.disabled = state.busy;",
		"changeButton.disabled = state.busy;",
		"restartButton.disabled = state.busy;",
		// US-19: share, copy and print on the result screen.
		"shareButton.disabled = state.busy;",
		"copyButton.disabled = state.busy || !canCopy(navigator);",
		"printButton.disabled = state.busy;",
		// US-20: the language switch on the start screen.
		"for (const b of languageButtons) {",
		"b.disabled = state.busy;",
		// The tapped option shows that it is being sent.
		`b.classList.toggle("sending", state.answering === b.value);`,
		// A click that still reaches a disabled option does nothing.
		"if (b && !b.disabled) {",
	} {
		if !strings.Contains(main, want) {
			t.Errorf("main.js does not contain %q", want)
		}
	}

	// Every button on the page is one of those: a new button must be
	// disabled while busy too, and added here.
	page := parsePage(t, "index.html")
	known := map[string]bool{"start-button": true, "resume-retry": true, "back-button": true, "change-button": true, "restart-button": true,
		"language-en": true, "language-sl": true, "share-button": true, "copy-button": true, "print-button": true}
	for _, b := range page.byTag("button") {
		if !known[b.attrs["id"]] {
			t.Errorf("index.html has a button #%s that this test does not know is disabled while busy", b.attrs["id"])
		}
	}
}
