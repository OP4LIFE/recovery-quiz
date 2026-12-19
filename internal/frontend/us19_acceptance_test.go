package frontend

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Acceptance tests for US-19: "Share or save my result"
// (docs/user-stories.md). One test per acceptance criterion.
//
// Sharing is client-only (docs/post-mvp-plan.md): web/share.js makes a text
// summary from the result the page already holds and hands it to the
// device's share sheet or the clipboard; saving is the browser's Print with
// a print layout in styles.css. The behaviour runs in JavaScript against
// this same server ("US-19 ACn" in js/us19.test.js); here: the page has the
// buttons and main.js wires them, the print layout, and in a headless
// browser 360 px wide the layout walks (testdata/us05_layout.js) tap Share
// and Copy result on every result, in every language, through stand-ins
// for the share sheet and the clipboard.

// shareTexts are the texts the shared summary and its message must have,
// by language: the medical note (the summary's last line), the share
// sheet's title and the message after a copy.
var shareTexts = map[string]struct{ note, title, copied string }{
	"en": {
		note:   "Not medical advice: this quiz does not replace a doctor's advice.",
		title:  "Recovery Quiz",
		copied: "Copied. Paste it wherever you want to keep or send it.",
	},
	"sl": {
		note:   "To ni zdravniški nasvet: kviz ne nadomešča nasveta zdravnika.",
		title:  "Kviz o regeneraciji",
		copied: "Kopirano. Prilepite ga, kamor ga želite shraniti ali poslati.",
	},
}

// AC1: The result screen lets me copy or share a short text summary (total,
// areas, suggestions, disclaimer line) in my language.
func TestUS19_AC1_CopyOrShareASummaryInMyLanguage(t *testing.T) {
	runNode(t, newSite(t), nil, `^US-19 AC1:`)

	page := parsePage(t, "index.html")
	screen := page.byID(t, "result-screen")
	actions := page.byID(t, "share-actions")
	if !isInside(screen, actions) {
		t.Fatal("#share-actions is not on the result screen")
	}
	buttons := actions.byTag("button")
	want := []struct{ id, key string }{{"share-button", "share"}, {"copy-button", "copy"}, {"print-button", "print"}}
	if len(buttons) != len(want) {
		t.Fatalf("%d buttons in #share-actions, want %d", len(buttons), len(want))
	}
	for i, w := range want {
		b := buttons[i]
		if b.attrs["id"] != w.id || b.attrs["data-i18n"] != w.key {
			t.Errorf("button %d = #%s (data-i18n %q), want #%s (%q)", i, b.attrs["id"], b.attrs["data-i18n"], w.id, w.key)
		}
		// A tap target like Back and Change answers (US-05).
		if b.attrs["class"] != "secondary" || b.attrs["type"] != "button" {
			t.Errorf("#%s has class %q and type %q, want secondary and button", w.id, b.attrs["class"], b.attrs["type"])
		}
	}
	// Share waits for main.js to find a share sheet.
	if _, hidden := page.byID(t, "share-button").attr("hidden"); !hidden {
		t.Error("#share-button is not hidden on load; main.js shows it only where the device can share")
	}
	status := page.byID(t, "share-status")
	if !isInside(screen, status) || status.attrs["role"] != "status" {
		t.Error("#share-status is not a status on the result screen")
	}
	if _, hidden := status.attr("hidden"); !hidden {
		t.Error("#share-status is not hidden on load")
	}

	main := readWeb(t, "main.js")
	for _, want := range []string{
		`shareButton.hidden = !canShare(navigator);`,
		`copyButton.disabled = state.busy || !canCopy(navigator);`,
		`shareButton.addEventListener("click", () => sendSummary(shareSummary));`,
		`copyButton.addEventListener("click", () => sendSummary(copySummary));`,
		// The summary is the result on the page, in its language.
		`showShareStatus(await how(navigator, shareData(result, language)));`,
	} {
		if !strings.Contains(main, want) {
			t.Errorf("main.js does not contain %q", want)
		}
	}

	t.Run("in a browser 360 px wide", func(t *testing.T) {
		for _, w := range layoutWalks(t) {
			s, texts := w.Share, shareTexts[w.Lang]
			if s == nil {
				t.Fatalf("%s: the walk did not share the result", w.Pick)
			}
			if !s.ShareShown {
				t.Errorf("%s: no Share button, though the browser could share", w.Pick)
			}
			if s.Title != texts.title {
				t.Errorf("%s: shared with title %q, want %q", w.Pick, s.Title, texts.title)
			}
			if s.Copied != s.Text {
				t.Errorf("%s: Copy result copied %q, Share shared %q: want the same summary", w.Pick, s.Copied, s.Text)
			}
			if s.Status != texts.copied {
				t.Errorf("%s: after copying, the page says %q, want %q", w.Pick, s.Status, texts.copied)
			}
			// The summary is what the screen shows: the total, each area's
			// score and each suggestion, then the medical note.
			lines := strings.Split(s.Text, "\n")
			if !regexp.MustCompile(`\b\d{1,3}/100\b`).MatchString(lines[0]) {
				t.Errorf("%s: the summary does not open with the total: %q", w.Pick, lines[0])
			}
			r := resultScreen(t, w)
			for _, a := range r.Areas {
				if !slices.Contains(lines, a.Name+": "+a.Score+"/100") {
					t.Errorf("%s: the summary has no line %q:\n%s", w.Pick, a.Name+": "+a.Score+"/100", s.Text)
				}
			}
			for i, sg := range r.Suggestions {
				if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasSuffix(l, ". "+sg.Text) }) {
					t.Errorf("%s: the summary does not have suggestion %d, %q:\n%s", w.Pick, i+1, sg.Text, s.Text)
				}
			}
			if lines[len(lines)-1] != texts.note {
				t.Errorf("%s: the summary ends %q, want the medical note %q", w.Pick, lines[len(lines)-1], texts.note)
			}
			// Short: a headline, the areas, the suggestions and the note.
			if n := len(lines); n > 16 {
				t.Errorf("%s: the summary has %d lines; keep it short", w.Pick, n)
			}
		}
	})
}

// printHides are the only things the print layout hides: the controls and
// the messages around the result. Everything else on the result screen
// (total, label, areas, suggestions, the medical note) prints.
var printHides = []string{"button", ".languages", ".share-actions", ".error", ".notice"}

// AC2: The result screen prints cleanly, so it can be saved as a PDF.
func TestUS19_AC2_PrintsCleanlyAsPDF(t *testing.T) {
	if !strings.Contains(readWeb(t, "main.js"), `printButton.addEventListener("click", () => window.print());`) {
		t.Error("main.js does not open the browser's Print (which saves as PDF) from #print-button")
	}

	var print []cssRule
	for _, r := range parseCSS(t, "styles.css") {
		if r.media == "print" {
			print = append(print, r)
		}
	}
	if len(print) == 0 {
		t.Fatal("styles.css has no @media print layout")
	}
	selectors := func(r cssRule) []string {
		var out []string
		for _, s := range strings.Split(r.selector, ",") {
			out = append(out, strings.TrimSpace(s))
		}
		return out
	}
	hidden := map[string]bool{}
	avoid := map[string]bool{}
	for _, r := range print {
		hides := regexp.MustCompile(`none|hidden|^0$`)
		for _, prop := range []string{"display", "visibility", "opacity", "height", "max-height"} {
			if v, ok := r.decls[prop]; ok && hides.MatchString(v) && !(prop == "max-height" && v == "none") {
				for _, s := range selectors(r) {
					if !slices.Contains(printHides, s) {
						t.Errorf("@media print hides %s (%s: %s): only %v may be hidden when printing", s, prop, v, printHides)
					}
					hidden[s] = true
				}
			}
			if prop == "display" && r.decls[prop] != "" && r.decls[prop] != "none" {
				t.Errorf("@media print sets %s { display: %s }: keep the screen's layout", r.selector, r.decls[prop])
			}
		}
		if r.decls["break-inside"] == "avoid" {
			for _, s := range selectors(r) {
				avoid[s] = true
			}
		}
	}
	for _, s := range printHides {
		if !hidden[s] {
			t.Errorf("@media print does not hide %s", s)
		}
	}
	// An area, a suggestion or the medical note is never split across two
	// pages.
	for _, s := range []string{".area", ".suggestion", ".disclaimer"} {
		if !avoid[s] {
			t.Errorf("@media print does not keep %s on one page (break-inside: avoid)", s)
		}
	}
	// Black on white, without the screen's card.
	body := map[string]string{}
	for _, r := range print {
		if slices.Contains(selectors(r), "body") {
			for k, v := range r.decls {
				body[k] = v
			}
		}
	}
	if !reflect.DeepEqual(body, map[string]string{"background": "#fff", "color": "#000"}) {
		t.Errorf("@media print body = %v, want black text on white", body)
	}
	// The language twins and [hidden] keep working in print: no print rule
	// overrides them.
	for _, r := range print {
		if strings.Contains(r.selector, "[hidden]") || strings.Contains(r.selector, "data-lang") {
			t.Errorf("@media print rule %q touches [hidden] or the language twins", r.selector)
		}
	}
}

// AC3: Sharing sends nothing to the server and never exposes the session
// ID.
func TestUS19_AC3_SharingSendsNothingAndNeverExposesTheSessionID(t *testing.T) {
	runNode(t, newSite(t), nil, `^US-19 AC3:`)

	// share.js builds the summary from the result alone and talks to no
	// server: it imports only the texts and the result view.
	share := readWeb(t, "share.js")
	imports := regexp.MustCompile(`(?m)^\s*import\s[^;]*?from\s+"([^"]+)"`).FindAllStringSubmatch(share, -1)
	var got []string
	for _, m := range imports {
		got = append(got, m[1])
	}
	if want := []string{"./i18n.js", "./result.js"}; !reflect.DeepEqual(got, want) {
		t.Errorf("share.js imports %v, want only %v", got, want)
	}
	network := regexp.MustCompile(`\bfetch\b|XMLHttpRequest|sendBeacon|WebSocket|EventSource|\blocation\b|localStorage|sessionStorage|\bsessionId\b|\burl\s*:`)
	if m := network.FindString(share); m != "" {
		t.Errorf("share.js uses %q: sharing makes no request and shares no link or session", m)
	}
	// main.js's share action reads only the result and the language.
	main := readWeb(t, "main.js")
	body := regexp.MustCompile(`(?s)async function sendSummary\(how\) \{\n(.*?)\n\}\n`).FindStringSubmatch(main)
	if body == nil {
		t.Fatal("main.js has no sendSummary(how)")
	}
	if m := regexp.MustCompile(`\bapi\b|\bfetch\b|session|location`).FindString(body[1]); m != "" {
		t.Errorf("main.js's sendSummary uses %q: it shares the result on the page only", m)
	}

	t.Run("in a browser 360 px wide", func(t *testing.T) {
		for _, w := range layoutWalks(t) {
			s := w.Share
			if s == nil {
				t.Fatalf("%s: the walk did not share the result", w.Pick)
			}
			if s.Requests != 0 {
				t.Errorf("%s: sharing and copying made %d requests, want none", w.Pick, s.Requests)
			}
			if want := []string{"text", "title"}; !reflect.DeepEqual(s.Keys, want) {
				t.Errorf("%s: the share sheet was handed %v, want only %v (no url)", w.Pick, s.Keys, want)
			}
			if !s.KeptSession {
				t.Errorf("%s: the page kept no session ID, so the walk could not look for it", w.Pick)
			}
			if s.ExposesSession {
				t.Errorf("%s: what was shared or copied holds the session ID", w.Pick)
			}
			if strings.Contains(s.Text, "http") || strings.Contains(s.Text, "/sessions") {
				t.Errorf("%s: the summary holds a link:\n%s", w.Pick, s.Text)
			}
		}
	})
}
