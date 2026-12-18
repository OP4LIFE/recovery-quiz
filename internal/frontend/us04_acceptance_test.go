package frontend

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
)

// Acceptance tests for US-04: "Survive a page refresh"
// (docs/user-stories.md). One test per acceptance criterion.
//
// The behaviour is tested in JavaScript, against this same server: each
// criterion runs its "US-04 ACn" test in js/us04.test.js, which drives the
// real app.js, api.js and storage.js through page loads over one
// localStorage. Here, on top of that: the page has what main.js renders the
// states into, and main.js wires the app to the browser the way those tests
// assume. The server side is pinned in internal/api/us04_acceptance_test.go.

// AC: The session ID is kept in localStorage.
func TestUS04_SessionIDIsKeptInLocalStorage(t *testing.T) {
	runNode(t, newSite(t), nil, `^US-04 AC1:`)

	main := readWeb(t, "main.js")
	if !strings.Contains(main, "sessions: createSessionStore(() => window.localStorage)") {
		t.Error("main.js does not give the app a session store over window.localStorage")
	}
	// Only storage.js touches storage, so the ID is kept in one place, under
	// one key, and nothing else about the quiz is kept in the browser.
	storageUse := regexp.MustCompile(`localStorage|sessionStorage|indexedDB|document\.cookie`)
	for _, name := range webFiles(t, ".js") {
		if name == "main.js" || name == "storage.js" {
			continue
		}
		if m := storageUse.FindString(readWeb(t, name)); m != "" {
			t.Errorf("%s uses %s; keep browser storage in storage.js", name, m)
		}
	}
	if m := regexp.MustCompile(`setItem\(`).FindAllString(readWeb(t, "storage.js"), -1); len(m) != 1 {
		t.Errorf("storage.js calls setItem %d times, want once (the session ID)", len(m))
	}
}

// AC: On load, the frontend asks the server for the session state and shows
// the current question (or the result if the quiz is finished).
func TestUS04_LoadShowsCurrentQuestionOrResult(t *testing.T) {
	runNode(t, newSite(t), nil, `^US-04 AC2:`)

	// main.js resumes on load, instead of only painting the start screen,
	// and Try again on a failed load resumes again.
	main := readWeb(t, "main.js")
	for _, want := range []string{
		"\napp.resume();\n",
		`resumeRetry.addEventListener("click", () => app.resume())`,
	} {
		if !strings.Contains(main, want) {
			t.Errorf("main.js does not contain %q", want)
		}
	}

	// Every screen the state can be in exists, hidden until rendered.
	page := parsePage(t, "index.html")
	for _, id := range []string{"resume-screen", "question-screen", "result-screen"} {
		sec := page.byID(t, id)
		if sec.tag != "section" {
			t.Errorf("#%s is a <%s>, want a <section>", id, sec.tag)
		}
		if _, hidden := sec.attr("hidden"); !hidden {
			t.Errorf("#%s is visible when the page loads", id)
		}
	}
	for _, id := range []string{"resume-error", "resume-retry"} {
		if !isInside(page.byID(t, "resume-screen"), page.byID(t, id)) {
			t.Errorf("#%s is not on the resume screen", id)
		}
	}
	if !isInside(page.byID(t, "result-screen"), page.byID(t, "result-total")) {
		t.Error("#result-total is not on the result screen")
	}
}

// AC: An expired or unknown session starts a new quiz cleanly, with a short
// notice.
func TestUS04_ExpiredOrUnknownSessionStartsCleanlyWithNotice(t *testing.T) {
	s := newSite(t)
	// A session that has really expired (by the site's clock), not only an
	// unknown ID: it is still in the store, as it is in DynamoDB until TTL
	// deletes it.
	id, err := session.NewID()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC) // newSite's clock
	err = s.store.Create(context.Background(), session.Session{
		ID: id, ScoringVersion: quiz.ScoringVersion, Version: 1, ExpiresAt: now.Add(-time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	runNode(t, s, []string{"US04_EXPIRED_ID=" + id}, `^US-04 AC3:`)

	page := parsePage(t, "index.html")
	notice := page.byID(t, "start-notice")
	if !isInside(page.byID(t, "start-screen"), notice) {
		t.Error("the notice is not on the start screen")
	}
	if _, hidden := notice.attr("hidden"); !hidden {
		t.Error("the notice is visible when the page loads")
	}
	if role, _ := notice.attr("role"); role != "status" {
		t.Errorf("notice role = %q, want status (a notice, not an alert)", role)
	}

	// The notice is short and says what happened.
	m := regexp.MustCompile(`\[NOTICE_SESSION_EXPIRED\]: "([^"]+)"`).FindStringSubmatch(readWeb(t, "main.js"))
	if m == nil {
		t.Fatal("main.js has no text for NOTICE_SESSION_EXPIRED")
	}
	if words := len(strings.Fields(m[1])); words > 20 {
		t.Errorf("the notice has %d words; keep it short (≤ 20): %q", words, m[1])
	}
	if !strings.Contains(strings.ToLower(m[1]), "expired") {
		t.Errorf("the notice %q does not say the quiz expired", m[1])
	}
}
