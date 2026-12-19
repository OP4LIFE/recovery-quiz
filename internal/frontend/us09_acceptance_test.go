package frontend

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"recoveryquiz/internal/session"
)

// Acceptance tests for US-09: "Medical disclaimer" (docs/user-stories.md).
// One test per acceptance criterion, against the files in web/ and, through
// Handler, the real API over a memory store.
//
// The disclaimer is static text in index.html, a direct child of the start
// and result screens: whenever main.js shows one of those screens, it shows
// the disclaimer too, and nothing in the scripts may touch it.
//
// Since US-20 it is there once per language, as twins: the English one
// (disclaimerIDs) and the Slovenian one (its ID + "-sl"), the last
// children of their screen. styles.css shows the one in the page's
// language; us20_acceptance_test.go checks that in a browser.

// disclaimerIDs are the disclaimer's English elements, one per screen that
// must show it.
var disclaimerIDs = map[string]string{
	"start-screen":  "start-disclaimer",
	"result-screen": "result-disclaimer",
}

// disclaimerLanguages are the languages the disclaimer is in, in the order
// of their twins on each screen; the first is disclaimerIDs.
var disclaimerLanguages = []string{"en", "sl"}

// disclaimerID is the ID of screen's disclaimer in lang.
func disclaimerID(screenID, lang string) string {
	if lang == disclaimerLanguages[0] {
		return disclaimerIDs[screenID]
	}
	return disclaimerIDs[screenID] + "-" + lang
}

// AC: The disclaimer is visible on the start page and on the results page.
func TestUS09_DisclaimerOnStartAndResultScreens(t *testing.T) {
	page := parsePage(t, "index.html")

	texts := map[string][]string{}
	for _, screenID := range []string{"start-screen", "result-screen"} {
		screen := page.byID(t, screenID)
		for i, lang := range disclaimerLanguages {
			d := page.byID(t, disclaimerID(screenID, lang))
			// A direct child, so it is shown exactly when its screen is: no
			// wrapper in between that could be hidden on its own.
			direct := false
			for _, c := range screen.children {
				direct = direct || c == d
			}
			if !direct {
				t.Errorf("#%s is not a direct child of #%s", d.attrs["id"], screenID)
			}
			if _, hidden := d.attr("hidden"); hidden {
				t.Errorf("#%s is hidden", d.attrs["id"])
			}
			if c := d.attrs["class"]; c != "disclaimer" {
				t.Errorf("#%s class = %q, want disclaimer", d.attrs["id"], c)
			}
			if role := d.attrs["role"]; role != "note" {
				t.Errorf("#%s role = %q, want note", d.attrs["id"], role)
			}
			// Its language, for screen readers and for styles.css, which
			// shows the twin in the page's language (US-20).
			if d.attrs["lang"] != lang || d.attrs["data-lang"] != lang {
				t.Errorf("#%s lang = %q, data-lang = %q, want %s", d.attrs["id"], d.attrs["lang"], d.attrs["data-lang"], lang)
			}
			// Last on the screen (its twins after it), so the result's
			// details (US-06–US-08) go above it and never push it off the
			// screen's end.
			if at := len(screen.children) - len(disclaimerLanguages) + i; at < 0 || screen.children[at] != d {
				t.Errorf("#%s is not among the last elements of #%s", d.attrs["id"], screenID)
			}
			texts[lang] = append(texts[lang], d.allText())
		}
	}
	for lang, ts := range texts {
		if ts[0] != ts[1] {
			t.Errorf("the %s disclaimers differ:\nstart:  %q\nresult: %q", lang, ts[0], ts[1])
		}
	}
	want := 2 * len(disclaimerLanguages)
	if n := len(page.find(func(n *node) bool { return n.attrs["class"] == "disclaimer" })); n != want {
		t.Errorf("%d disclaimers on the page, want %d (start and result, in each language)", n, want)
	}

	// main.js shows the start screen on load and the result screen when the
	// quiz is done; that is what makes the disclaimer visible on both.
	main := readWeb(t, "main.js")
	for _, want := range []string{
		`startScreen.hidden = state.screen !== "start";`,
		`resultScreen.hidden = state.screen !== "result";`,
	} {
		if !strings.Contains(main, want) {
			t.Errorf("main.js does not contain %q", want)
		}
	}
	// No script hides, rewrites or removes it: it is static text.
	for _, name := range webFiles(t, ".js") {
		if regexp.MustCompile(`(?i)disclaimer`).MatchString(readWeb(t, name)) {
			t.Errorf("%s refers to the disclaimer; keep it static in index.html", name)
		}
	}
	// And no style hides it or makes it too small to read.
	css := readWeb(t, "styles.css")
	for _, rule := range regexp.MustCompile(`(?s)([^{}]*)\{([^}]*)\}`).FindAllStringSubmatch(css, -1) {
		if !strings.Contains(rule[1], "disclaimer") {
			continue
		}
		hides := regexp.MustCompile(`display:\s*none|visibility:\s*hidden|opacity:\s*0(?:[^.\d]|$)|font-size:\s*0(?:[^.\d]|$)|clip|position:\s*absolute`)
		if m := hides.FindString(rule[2]); m != "" {
			t.Errorf("styles.css rule %q uses %q on the disclaimer", strings.TrimSpace(rule[1]), m)
		}
		if m := regexp.MustCompile(`font-size:\s*([\d.]+)rem`).FindStringSubmatch(rule[2]); m != nil {
			var size float64
			fmt.Sscan(m[1], &size)
			if size < 0.875 {
				t.Errorf("the disclaimer's font-size is %srem; keep it at least 0.875rem", m[1])
			}
		}
	}

	// The page served on the site's root carries it, as CloudFront serves it.
	res, body := newSite(t).do(t, http.MethodGet, "/")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET / = %d", res.StatusCode)
	}
	for _, id := range disclaimerIDs {
		if !strings.Contains(body, `id="`+id+`"`) {
			t.Errorf("the served page has no #%s", id)
		}
	}
}

// AC: The text says the app does not replace a doctor's advice.
func TestUS09_TextSaysItDoesNotReplaceADoctor(t *testing.T) {
	page := parsePage(t, "index.html")
	for _, id := range disclaimerIDs {
		text := page.byID(t, id).allText()
		lower := strings.ToLower(text)
		for _, want := range []string{"not medical advice", "does not replace a doctor's advice"} {
			if !strings.Contains(lower, want) {
				t.Errorf("#%s does not say %q: %q", id, want, text)
			}
		}
		// It leads with the point, in bold, so a skim catches it.
		strong := page.byID(t, id).byTag("strong")
		if len(strong) != 1 || !strings.Contains(strings.ToLower(strong[0].allText()), "not medical advice") {
			t.Errorf("#%s does not start with a bold \"Not medical advice\"", id)
		}
		if words := len(strings.Fields(text)); words > 50 {
			t.Errorf("#%s has %d words; keep it short (≤ 50) so it is read", id, words)
		}
	}
}

// AC: The app stores only anonymous answers, with a session ID and an expiry
// (TTL); no IP addresses or user identifiers in stored data.
//
// Pinned elsewhere too, and kept in step with this promise:
//   - session.Session has only Answers, ExpiresAt, ID, Language (US-20),
//     ScoringVersion and Version (TestUS01_StartCreatesAnAnonymousSession);
//   - the DynamoDB item has exactly those attributes
//     (internal/session/dynamo TestItemLayout), with TTL on expiresAt
//     (cmd/api TestTemplateTableMatchesStore);
//   - no access logs on the HTTP API or CloudFront
//     (cmd/api TestTemplateKeepsSessionIDsOutOfLogs), and the API's logs hold
//     no session ID or client details (internal/api TestHandlerLogsNoSessionID,
//     TestHandlerLogsNoClientDetails).
func TestUS09_StoresOnlyAnonymousAnswersWithIDAndExpiry(t *testing.T) {
	s := newSite(t)
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC) // newSite's clock

	// A browser that sends everything it could identify itself with.
	identity := map[string]string{
		"X-Forwarded-For": "203.0.113.77",
		"X-Real-Ip":       "203.0.113.78",
		"User-Agent":      "US09-Browser/1.0 (fingerprint-zq81)",
		"Cookie":          "uid=us09-user-4471",
		"Referer":         "https://referrer.example/us09-page",
		"Accept-Language": "sl-SI,us09;q=0.9",
		"Authorization":   "Bearer us09-token-5512",
	}
	send := func(method, path, body string) string {
		t.Helper()
		req, err := http.NewRequest(method, s.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range identity {
			req.Header.Set(k, v)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := s.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode >= 300 {
			t.Fatalf("%s %s = %d: %s", method, path, res.StatusCode, b)
		}
		return string(b)
	}

	var st session.State
	if err := json.Unmarshal([]byte(send(http.MethodPost, "/sessions", "")), &st); err != nil {
		t.Fatal(err)
	}
	q := st.Question
	answer, err := json.Marshal(map[string]string{"questionId": q.ID, "value": q.Options[0].Value})
	if err != nil {
		t.Fatal(err)
	}
	send(http.MethodPost, "/sessions/"+st.SessionID+"/answers", string(answer))

	stored, err := s.store.Get(t.Context(), st.SessionID)
	if err != nil {
		t.Fatal(err)
	}

	// The ID is random (UUID v4), not derived from anything about the user.
	if !session.ValidID(stored.ID) {
		t.Errorf("session ID %q is not a UUID v4", stored.ID)
	}
	// The expiry is the TTL from creation: 24 hours, then the data is gone.
	if session.TTL != 24*time.Hour {
		t.Errorf("session.TTL = %v; the start page promises 24 hours", session.TTL)
	}
	if want := now.Add(session.TTL); !stored.ExpiresAt.Equal(want) {
		t.Errorf("ExpiresAt = %v, want %v", stored.ExpiresAt, want)
	}
	if !strings.Contains(parsePage(t, "index.html").allText(), "for 24 hours") {
		t.Error("the start page no longer says answers are kept for 24 hours; keep it in step with session.TTL")
	}
	// The answers are the quiz's own IDs and values, nothing typed.
	if len(stored.Answers) != 1 || stored.Answers[0].QuestionID != q.ID || stored.Answers[0].Value != q.Options[0].Value {
		t.Errorf("stored answers = %+v, want only the one given", stored.Answers)
	}

	// Nothing the browser sent about itself is in what was stored.
	dump := fmt.Sprintf("%#v", stored)
	for name, v := range identity {
		for _, part := range regexp.MustCompile(`[\w.-]{6,}`).FindAllString(v, -1) {
			if strings.Contains(dump, part) {
				t.Errorf("the stored session contains %q from the %s header: %s", part, name, dump)
			}
		}
	}

	// And the server code never reads it: no client address, user agent,
	// cookie or other identifying header anywhere the API or the store runs,
	// so a later change cannot start storing or logging it without failing
	// here.
	reads := regexp.MustCompile(`(?i)RemoteAddr|SourceIP|UserAgent|User-Agent|Forwarded|X-Real-Ip|Referer|Accept-Language|Cookie|Authorization`)
	for _, dir := range []string{"../api", "../session", "../session/dynamo", "../session/storetest", "../quiz", "../../cmd/api"} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 0 {
			t.Fatalf("no Go files in %s", dir)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			src := string(b)
			for _, loc := range reads.FindAllStringIndex(src, -1) {
				line := strings.Count(src[:loc[0]], "\n") + 1
				t.Errorf("%s:%d reads %q: the API keeps nothing about the client", filepath.ToSlash(f), line, src[loc[0]:loc[1]])
			}
		}
	}
}
