package frontend

import (
	"regexp"
	"strings"
	"testing"
)

// Acceptance test for US-11's frontend criterion (docs/user-stories.md); the
// others are in internal/api/us11_acceptance_test.go.
//
// The behaviour runs in JavaScript against this same server ("US-11 AC5" in
// js/us11.test.js): a refused or failed answer keeps the question with an
// error code, and a tap retries. Here: the page has a place for the error on
// the question screen, and main.js turns every code into a friendly sentence
// there, never the code itself.

// AC: The frontend shows a friendly message and lets the user retry.
func TestUS11_FrontendShowsFriendlyMessageAndRetry(t *testing.T) {
	runNode(t, newSite(t), nil, `^US-11 AC5:`)

	// The error is on the question screen, announced to screen readers.
	page := parsePage(t, "index.html")
	errEl := page.byID(t, "question-error")
	if !isInside(page.byID(t, "question-screen"), errEl) {
		t.Error("#question-error is not on the question screen")
	}
	if errEl.attrs["role"] != "alert" {
		t.Errorf("#question-error has role %q, want alert", errEl.attrs["role"])
	}

	main := readWeb(t, "main.js")
	for _, want := range []string{
		// The message is the code's sentence, or a general one: never the code.
		"return code ? messages[code] || fallbackMessage : \"\";",
		`questionError.hidden = !(state.screen === "question" && state.error);`,
		`questionError.textContent = state.screen === "question" ? message(state.error) : "";`,
		// Retrying is tapping an option again: the options are enabled once
		// the failed request is over.
		"b.disabled = state.busy;",
	} {
		if !strings.Contains(main, want) {
			t.Errorf("main.js does not contain %q", want)
		}
	}

	// The codes a failed answer can leave on the question screen each have
	// their own sentence, and every sentence is friendly: plain words, no
	// code, and it says what to do next.
	messages := regexp.MustCompile(`(?m)^  (\w+): "([^"]+)",$`).FindAllStringSubmatch(between(t, main, "const messages = {", "};"), -1)
	got := map[string]string{}
	for _, m := range messages {
		got[m[1]] = m[2]
	}
	fallback := regexp.MustCompile(`const fallbackMessage = "([^"]+)";`).FindStringSubmatch(main)
	if fallback == nil {
		t.Fatal("main.js has no fallbackMessage")
	}
	got["(fallback)"] = fallback[1]
	for _, code := range []string{"network_error", "internal_error", "invalid_option"} {
		if got[code] == "" {
			t.Errorf("main.js has no message for %s", code)
		}
	}
	for code, text := range got {
		if strings.Contains(text, "_") || strings.Contains(strings.ToLower(text), "error") {
			t.Errorf("the message for %s (%q) reads like an error code", code, text)
		}
		if !regexp.MustCompile(`(?i)try again|pick one`).MatchString(text) {
			t.Errorf("the message for %s (%q) does not say what to do next", code, text)
		}
	}
}

// between returns the text of s from after start to before the next end.
func between(t *testing.T, s, start, end string) string {
	t.Helper()
	_, rest, ok := strings.Cut(s, start)
	if !ok {
		t.Fatalf("%q not found", start)
	}
	body, _, ok := strings.Cut(rest, end)
	if !ok {
		t.Fatalf("%q not found after %q", end, start)
	}
	return body
}
