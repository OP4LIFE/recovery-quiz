package frontend

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"recoveryquiz/internal/session"
)

// Acceptance tests for US-01: "Start without registration"
// (docs/user-stories.md). One test per acceptance criterion, against the
// files in web/ and, through Handler, the real API and question bank.
//
// What happens in the browser when Start is clicked (one session per click,
// busy state, errors, retry) is tested in js/app.test.js and js/api.test.js,
// which TestJavaScript runs.

// AC: The landing page shows a short intro, the time estimate (2–3 min) and
// a Start button.
func TestUS01_LandingPageShowsIntroTimeEstimateAndStart(t *testing.T) {
	page := parsePage(t, "index.html")
	start := page.byID(t, "start-screen")
	if _, hidden := start.attr("hidden"); hidden {
		t.Error("the start screen is hidden when the page loads")
	}
	for _, other := range page.byTag("section") {
		if other == start {
			continue
		}
		if _, hidden := other.attr("hidden"); !hidden {
			id, _ := other.attr("id")
			t.Errorf("section %q is visible when the page loads; only the start screen may be", id)
		}
	}

	if h1 := start.byTag("h1"); len(h1) != 1 || h1[0].allText() == "" {
		t.Error("the start screen has no heading")
	}
	intro := start.find(func(n *node) bool { return n.attrs["class"] == "intro" })
	if len(intro) != 1 {
		t.Fatalf("%d intro paragraphs, want 1", len(intro))
	}
	words := len(strings.Fields(intro[0].allText()))
	if words < 15 || words > 60 {
		t.Errorf("the intro has %d words; keep it short (15–60): %q", words, intro[0].allText())
	}
	for _, area := range []string{"sleep", "training", "wellbeing", "stress"} {
		if !strings.Contains(strings.ToLower(intro[0].allText()), area) {
			t.Errorf("the intro does not mention %s", area)
		}
	}

	if got := page.byID(t, "time-estimate").allText(); !strings.Contains(got, "2–3 min") {
		t.Errorf("time estimate = %q, want it to say 2–3 min", got)
	}

	button := page.byID(t, "start-button")
	if button.tag != "button" || button.allText() != "Start" {
		t.Errorf("start button = <%s>%s, want <button>Start", button.tag, button.allText())
	}
	if typ, _ := button.attr("type"); typ != "button" {
		t.Errorf("start button type = %q, want button (it submits nothing)", typ)
	}
	if !isInside(start, button) {
		t.Error("the Start button is not on the start screen")
	}
	// The button is wired to the start action (whose behaviour js/app.test.js
	// covers).
	main := readWeb(t, "main.js")
	if !regexp.MustCompile(`startButton\.addEventListener\("click", \(\) => app\.start\(\)\)`).MatchString(main) {
		t.Error(`main.js does not wire the Start button: want startButton.addEventListener("click", () => app.start())`)
	}
}

// AC: No login, email, name, age or any other personal data is asked for.
func TestUS01_NoPersonalDataIsAskedFor(t *testing.T) {
	page := parsePage(t, "index.html")

	// Nothing to type into: answers are buttons (US-02), so there is no field
	// that personal data could go in.
	for _, tag := range []string{"form", "input", "textarea", "select"} {
		if n := page.byTag(tag); len(n) > 0 {
			t.Errorf("the page has a <%s>: nothing about the user may be asked for", tag)
		}
	}
	if n := page.find(func(n *node) bool { _, ok := n.attr("contenteditable"); return ok }); len(n) > 0 {
		t.Error("the page has a contenteditable element")
	}
	fields := regexp.MustCompile(`createElement\("(input|textarea|select|form)"\)|\bprompt\(|document\.cookie|navigator\.(geolocation|userAgent)`)
	for _, name := range webFiles(t, ".js") {
		if m := fields.FindString(readWeb(t, name)); m != "" {
			t.Errorf("%s uses %s: nothing about the user may be asked for or collected", name, m)
		}
	}

	// No sign-in and no request for personal details anywhere in the copy.
	asks := regexp.MustCompile(`(?i)\b(log ?in|sign ?in|password|e-?mail|your name|full name|date of birth|birthday|your age|how old|gender|phone|address)\b`)
	if m := asks.FindString(page.allText()); m != "" {
		t.Errorf("the page text mentions %q; the quiz asks for nothing about the user", m)
	}
	for _, name := range webFiles(t, ".js") {
		if m := asks.FindString(readWeb(t, name)); m != "" {
			t.Errorf("%s mentions %q; the quiz asks for nothing about the user", name, m)
		}
	}

	// And nothing leaves for a third party: every resource is on this origin,
	// and the CSP makes the browser enforce it.
	for _, n := range page.find(func(n *node) bool { return n.attrs["src"] != "" || n.attrs["href"] != "" }) {
		for _, a := range []string{"src", "href"} {
			if v := n.attrs[a]; strings.Contains(v, "//") {
				t.Errorf("<%s %s=%q> loads from another origin", n.tag, a, v)
			}
		}
	}
	csp := page.find(func(n *node) bool {
		return n.tag == "meta" && strings.EqualFold(n.attrs["http-equiv"], "Content-Security-Policy")
	})
	if len(csp) != 1 || !strings.Contains(csp[0].attrs["content"], "default-src 'self'") {
		t.Error("the page has no Content-Security-Policy with default-src 'self'")
	}
}

// AC: Clicking Start creates an anonymous session on the server.
//
// The click sending POST /sessions with no body, cookies or identifying
// headers is tested in js/api.test.js, and against this same server in its
// contract test. Here: that request, on the page's own origin, creates a
// session at the first question, and what is stored holds nothing about the
// user.
func TestUS01_StartCreatesAnAnonymousSession(t *testing.T) {
	s := newSite(t)

	// The page and the API are on one origin, so the page's relative
	// "/sessions" reaches the API. Its only body is the language chosen on
	// the start screen (US-20), nothing about the user.
	if !strings.Contains(readWeb(t, "api.js"), `request("POST", "/sessions", language === undefined ? undefined : { language })`) {
		t.Fatal(`api.js does not start a session with request("POST", "/sessions", … { language })`)
	}
	res, body := s.do(t, http.MethodPost, "/sessions")
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("POST /sessions = %d, want 201: %s", res.StatusCode, body)
	}
	var st session.State
	if err := json.Unmarshal([]byte(body), &st); err != nil {
		t.Fatal(err)
	}
	if st.Done || st.Question == nil || st.Progress.Answered != 0 {
		t.Errorf("a new session is not at its first question: %s", body)
	}

	stored, err := s.store.Get(context.Background(), st.SessionID)
	if err != nil {
		t.Fatalf("the session is not stored: %v", err)
	}
	if len(stored.Answers) != 0 {
		t.Errorf("a new session has answers: %v", stored.Answers)
	}

	// A session holds only answers and bookkeeping. Adding a field (an IP
	// address, a user agent, a user ID) must be a deliberate change to this
	// list and to US-09's privacy promise.
	var fields []string
	typ := reflect.TypeOf(session.Session{})
	for i := range typ.NumField() {
		fields = append(fields, typ.Field(i).Name)
	}
	sort.Strings(fields)
	// Language (US-20) is the quiz's language the user chose on the start
	// screen, one of two codes: a setting of the quiz, not something about
	// the user, and never read from the browser's headers.
	want := []string{"Answers", "ExpiresAt", "ID", "Language", "ScoringVersion", "Version"}
	if !reflect.DeepEqual(fields, want) {
		t.Errorf("session.Session fields = %v, want %v: sessions store nothing about the user", fields, want)
	}

	// Every Start is a new, unlinked session.
	_, again := s.do(t, http.MethodPost, "/sessions")
	var st2 session.State
	if err := json.Unmarshal([]byte(again), &st2); err != nil {
		t.Fatal(err)
	}
	if st2.SessionID == st.SessionID {
		t.Error("two Starts gave the same session")
	}
}

// isInside reports whether n is a descendant of (or is) ancestor.
func isInside(ancestor, n *node) bool {
	return len(ancestor.find(func(m *node) bool { return m == n })) == 1
}
