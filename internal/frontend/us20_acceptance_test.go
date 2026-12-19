package frontend

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"recoveryquiz/internal/quiz"
)

// Acceptance tests for US-20's frontend: "Use the quiz in Slovenian or
// English" (docs/user-stories.md); the domain and API parts are in
// internal/quiz and internal/api (us20_acceptance_test.go).
//
// The behaviour runs in JavaScript against this same server ("US-20 ACn" in
// js/us20.test.js). Here: the page has the switch and the texts, and in a
// headless browser 360 px wide the layout walks (testdata/us05_layout.js)
// take every quiz in Slovenian too, where the US-05 checks (tap targets, no
// sideways scrolling, font sizes) apply to them as to English.

// AC1: the language is chosen on the start screen and kept for the session;
// every question, answer, result and suggestion is shown in it.
func TestUS20_AC1_ChosenOnStartScreenAndKeptForTheSession(t *testing.T) {
	runNode(t, newSite(t), nil, `^US-20 AC1:`)

	// The switch is on the start screen, one button per language of the
	// quiz, each named in its own language, wired to app.setLanguage.
	page := parsePage(t, "index.html")
	sw := page.byID(t, "language-switch")
	if !isInside(page.byID(t, "start-screen"), sw) {
		t.Error("the language switch is not on the start screen")
	}
	buttons := sw.byTag("button")
	if len(buttons) != len(quiz.Languages) {
		t.Fatalf("%d language buttons, want one per language %v", len(buttons), quiz.Languages)
	}
	// Each button names its language in the page's language (data-i18n, so
	// main.js swaps it with the rest of the page): "English" and "Slovene"
	// on an English page, "Angleščina" and "Slovenščina" on a Slovenian
	// one (i18n.js). index.html holds the English names. No button has a
	// lang of its own: its text is in the page's language.
	names := map[string]string{"en": "English", "sl": "Slovene"}
	keys := map[string]string{"en": "languageEn", "sl": "languageSl"}
	i18n := readWeb(t, "i18n.js")
	for _, want := range []string{`languageEn: "Angleščina",`, `languageSl: "Slovenščina",`, `languageSl: "Slovene",`} {
		if !strings.Contains(i18n, want) {
			t.Errorf("i18n.js does not contain %q", want)
		}
	}
	for i, l := range quiz.Languages {
		b := buttons[i]
		if b.attrs["data-language"] != string(l) || b.attrs["id"] != "language-"+string(l) || b.attrs["data-i18n"] != keys[string(l)] {
			t.Errorf("language button %d = %v, want #language-%s with data-language %s and data-i18n %s", i, b.attrs, l, l, keys[string(l)])
		}
		if _, ok := b.attrs["lang"]; ok {
			t.Errorf("the %s button has a lang of its own", l)
		}
		if b.allText() != names[string(l)] {
			t.Errorf("the %s button says %q, want %q", l, b.allText(), names[string(l)])
		}
		if _, ok := b.attrs["aria-pressed"]; !ok {
			t.Errorf("the %s button has no aria-pressed", l)
		}
		if b.attrs["class"] != "language" {
			t.Errorf("the %s button has class %q, want language", l, b.attrs["class"])
		}
	}
	main := readWeb(t, "main.js")
	for _, want := range []string{
		`b.addEventListener("click", () => app.setLanguage(b.dataset.language));`,
		`b.setAttribute("aria-pressed", String(b.dataset.language === state.language));`,
		`document.documentElement.lang = language;`,
		`language: pickLanguage(navigator.languages || [navigator.language]),`,
	} {
		if !strings.Contains(main, want) {
			t.Errorf("main.js does not contain %q", want)
		}
	}
	// A tap target like every other button (US-05).
	if !regexp.MustCompile(`(?s)\.language \{[^}]*min-height: 3rem;`).MatchString(readWeb(t, "styles.css")) {
		t.Error("styles.css gives .language no min-height of 3rem")
	}

	t.Run("in a browser 360 px wide", func(t *testing.T) {
		walked := map[string]bool{}
		for _, w := range layoutWalks(t) {
			walked[w.Lang] = true
			for _, s := range w.Screens {
				if s.Language != w.Lang {
					t.Errorf("%s/%s: the page is in %q, want %q", w.Pick, s.Name, s.Language, w.Lang)
				}
			}
			start, result := w.Screens[0], resultScreen(t, w)
			wantTitle := map[string]string{"en": "Recovery Quiz", "sl": "Kviz o regeneraciji"}[w.Lang]
			if start.Title != wantTitle {
				t.Errorf("%s: the title is %q, want %q", w.Pick, start.Title, wantTitle)
			}
			// The result's suggestions are in the walk's language: they are
			// the server's texts in that language, which must not be
			// English in a Slovenian walk.
			if w.Lang != string(quiz.English) {
				for _, sg := range result.Suggestions {
					if regexp.MustCompile(`\b(the|your|and|a week)\b`).MatchString(sg.Text) {
						t.Errorf("%s: a suggestion reads as English: %q", w.Pick, sg.Text)
					}
				}
			}
		}
		for _, l := range quiz.Languages {
			if !walked[string(l)] {
				t.Errorf("no layout walk in %s", l)
			}
		}
	})
}

// AC2: the same answers give the same scores and suggestion IDs in both
// languages (the language never changes a result).
func TestUS20_AC2_LanguageNeverChangesTheResult(t *testing.T) {
	runNode(t, newSite(t), nil, `^US-20 AC2:`)

	t.Run("in a browser 360 px wide", func(t *testing.T) {
		// The same pick in every language shows the same scores.
		scores := map[string][]string{}
		for _, w := range layoutWalks(t) {
			pick, _, _ := strings.Cut(w.Pick, "/")
			var got []string
			for _, a := range resultScreen(t, w).Areas {
				got = append(got, a.Score)
			}
			if want, ok := scores[pick]; ok && !reflect.DeepEqual(got, want) {
				t.Errorf("%s: area scores %v, in English %v", w.Pick, got, want)
			}
			scores[pick] = got
		}
	})
}

// AC3: every text exists in both languages, question texts still only in Go;
// the disclaimer is shown in both.
//
// That every question, option and suggestion has both texts, and that no
// file outside Go holds a question text in either language, is checked in
// internal/quiz (TestUS20_AC3_EveryTextInBothLanguages,
// TestUS10_BankAndRulesStayOnServer). Here: the page's own texts.
func TestUS20_AC3_EveryTextInBothLanguagesDisclaimerInBoth(t *testing.T) {
	runNode(t, newSite(t), nil, `^US-20 AC3:`)

	// The disclaimer in Slovenian says what the English one says: not
	// medical advice, no replacement for a doctor's advice, lead in bold.
	page := parsePage(t, "index.html")
	for screenID := range disclaimerIDs {
		d := page.byID(t, disclaimerID(screenID, "sl"))
		text := strings.ToLower(d.allText())
		for _, want := range []string{"to ni zdravniški nasvet", "ne nadomešča nasveta zdravnika", "obiščite zdravnika"} {
			if !strings.Contains(text, want) {
				t.Errorf("#%s does not say %q: %q", d.attrs["id"], want, d.allText())
			}
		}
		strong := d.byTag("strong")
		if len(strong) != 1 || !strings.Contains(strings.ToLower(strong[0].allText()), "to ni zdravniški nasvet") {
			t.Errorf("#%s does not start with a bold \"To ni zdravniški nasvet\"", d.attrs["id"])
		}
		if words := len(strings.Fields(text)); words > 50 {
			t.Errorf("#%s has %d words; keep it short (≤ 50) so it is read", d.attrs["id"], words)
		}
	}

	// Only the language picks which twin shows: the one rule that hides a
	// [data-lang] element hides those not in <html lang>, for every
	// language, and nothing hides the twin of the page's language.
	var langRules []cssRule
	for _, r := range parseCSS(t, "styles.css") {
		if strings.Contains(r.selector, "data-lang") {
			langRules = append(langRules, r)
		}
	}
	if len(langRules) != 1 {
		t.Fatalf("%d styles.css rules on [data-lang], want 1", len(langRules))
	}
	r := langRules[0]
	if r.media != "" || len(r.decls) != 1 || r.decls["display"] != "none" {
		t.Errorf("the [data-lang] rule is %+v, want only display: none, always", r)
	}
	var want []string
	for _, l := range quiz.Languages {
		want = append(want, `html[lang="`+string(l)+`"] [data-lang]:not([data-lang="`+string(l)+`"])`)
	}
	if got := strings.Join(strings.Fields(r.selector), " "); got != strings.Join(want, ", ") {
		t.Errorf("the [data-lang] rule's selector is %q, want %q", got, strings.Join(want, ", "))
	}

	t.Run("in a browser 360 px wide", func(t *testing.T) {
		// On the start and result screens, exactly one disclaimer shows:
		// the one in the page's language. No other screen shows one.
		for _, w := range layoutWalks(t) {
			for _, s := range w.Screens {
				var want []string
				if s.Name == "start" || strings.HasPrefix(s.Name, "result") {
					want = []string{w.Lang}
				}
				if !reflect.DeepEqual(s.Notes, want) && !(len(s.Notes) == 0 && len(want) == 0) {
					t.Errorf("%s/%s: disclaimers shown in %v, want %v", w.Pick, s.Name, s.Notes, want)
				}
			}
		}
	})
}

// AC4: the API never reads the browser's language header or any other client
// header for the language (US-09).
//
// The API's side is internal/api's TestUS20_AC4_LanguageNeverFromClientHeaders.
// Here: the page sends the language only as the start's body, reads the
// browser's preference only to open the start screen in it, and never sends
// it anywhere else.
func TestUS20_AC4_LanguageOnlyInTheStartBody(t *testing.T) {
	runNode(t, newSite(t), nil, `^US-20 AC4:`)

	for _, name := range webFiles(t, ".js") {
		src := readWeb(t, name)
		if regexp.MustCompile(`(?i)accept-language|content-language|document\.cookie`).MatchString(src) {
			t.Errorf("%s sets a language header or cookie; the language goes only in the start's body", name)
		}
		if n := strings.Count(src, "navigator.language"); n > 0 && name != "main.js" {
			t.Errorf("%s reads navigator.language; only main.js may, to open the start screen", name)
		}
	}
}
