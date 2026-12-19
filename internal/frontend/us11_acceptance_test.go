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
		// The message is the code's sentence, or a general one, in the
		// page's language (US-20): never the code.
		`return state.error ? t(state.language, messages[state.error] || "errorFallback") : "";`,
		`questionError.hidden = !(state.screen === "question" && state.error);`,
		`questionError.textContent = state.screen === "question" ? message(state) : "";`,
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
	// main.js maps each code to a key of web/i18n.js, which has the
	// sentence in every language (US-20).
	keys := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^  (\w+): "([^"]+)",$`).FindAllStringSubmatch(between(t, main, "const messages = {", "};"), -1) {
		keys[m[1]] = m[2]
	}
	keys["(fallback)"] = "errorFallback"
	for _, code := range []string{"network_error", "internal_error", "invalid_option"} {
		if keys[code] == "" {
			t.Errorf("main.js has no message for %s", code)
		}
	}
	// What to do next, in each language.
	next := map[string]*regexp.Regexp{
		"en": regexp.MustCompile(`(?i)try again|pick one`),
		"sl": regexp.MustCompile(`(?i)poskusite znova|izberite`),
	}
	for lang, re := range next {
		texts := i18nStrings(t, lang)
		for code, key := range keys {
			text := texts[key]
			if text == "" {
				t.Errorf("i18n.js has no %s text %q for %s", lang, key, code)
				continue
			}
			if strings.Contains(text, "_") || strings.Contains(strings.ToLower(text), "error") {
				t.Errorf("the %s message for %s (%q) reads like an error code", lang, code, text)
			}
			if !re.MatchString(text) {
				t.Errorf("the %s message for %s (%q) does not say what to do next", lang, code, text)
			}
		}
	}
}

// i18nStrings reads web/i18n.js's STRINGS for lang: its one-line
// `key: "text",` entries.
func i18nStrings(t *testing.T, lang string) map[string]string {
	t.Helper()
	block := between(t, readWeb(t, "i18n.js"), "\n  "+lang+": {\n", "\n  },")
	out := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^    (\w+):\s+"([^"]*)",$`).FindAllStringSubmatch(block, -1) {
		out[m[1]] = m[2]
	}
	if len(out) == 0 {
		t.Fatalf("no %s strings found in i18n.js", lang)
	}
	return out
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
