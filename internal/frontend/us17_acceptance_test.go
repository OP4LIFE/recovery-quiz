package frontend

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"recoveryquiz/internal/quiz"
)

// Acceptance tests for US-17 AC2: "A live URL, or a short screen recording
// of a full run on a phone-sized screen" (docs/user-stories.md). AC1 (no
// secrets in the repository) is in internal/repocheck.
//
// The demo is the live stack (template.yaml, deployed with
// scripts/deploy.sh), linked from the Demo section of README.md. A link
// rather than a recording, because a redeploy keeps it showing the current
// version.
//
//   - TestUS17_AC2_ReadmeLinksTheLiveDemo always runs: the README links one
//     CloudFront site, the way a reviewer opens it.
//   - The others reach the live site, so they run only with LIVE_DEMO=1
//     (DEMO_URL=<SiteUrl> tries another stack): the site serves exactly this
//     commit's web/, and a whole quiz runs on a 360 px screen against the
//     live API and DynamoDB. A redeploy, a stale upload or a dead link fails
//     them. Each run leaves a few anonymous sessions, which expire in 24 h.

// readmePath is the README, from this package's folder.
const readmePath = "../../README.md"

// demoLink is how the README must link the demo: a CloudFront distribution's
// own domain, the stack's SiteUrl. The API's own URL (execute-api) would
// show no page.
var demoLink = regexp.MustCompile(`https://[a-z0-9]+\.cloudfront\.net/?`)

// readmeDemo returns the Demo section of README.md.
func readmeDemo(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatal(err)
	}
	readme := strings.ReplaceAll(string(b), "\r\n", "\n")
	_, rest, ok := strings.Cut(readme, "\n## Demo\n")
	if !ok {
		t.Fatal(`README.md has no "## Demo" section`)
	}
	section, _, _ := strings.Cut(rest, "\n## ")
	return section
}

// demoURL is the live site to check: DEMO_URL, or else the README's link.
func demoURL(t *testing.T) string {
	t.Helper()
	if u := os.Getenv("DEMO_URL"); u != "" {
		return strings.TrimSuffix(u, "/")
	}
	links := demoLink.FindAllString(readmeDemo(t), -1)
	if len(links) == 0 {
		t.Fatal("README.md's Demo section links no CloudFront site")
	}
	return strings.TrimSuffix(links[0], "/")
}

// liveOrSkip skips t unless LIVE_DEMO is set: go test ./... stays offline.
func liveOrSkip(t *testing.T) string {
	t.Helper()
	if os.Getenv("LIVE_DEMO") == "" {
		t.Skip("reaches the live demo: set LIVE_DEMO=1 to run it")
	}
	if testing.Short() {
		t.Skip("reaches the live demo, not in -short mode")
	}
	return demoURL(t)
}

var liveClient = &http.Client{Timeout: 30 * time.Second}

func TestUS17_AC2_ReadmeLinksTheLiveDemo(t *testing.T) {
	demo := readmeDemo(t)

	links := demoLink.FindAllString(demo, -1)
	if len(links) == 0 {
		t.Fatal("the Demo section links no CloudFront site (https://<id>.cloudfront.net, the stack's SiteUrl)")
	}
	for _, l := range links[1:] {
		if strings.TrimSuffix(l, "/") != strings.TrimSuffix(links[0], "/") {
			t.Errorf("the Demo section links two sites, %s and %s: keep one", links[0], l)
		}
	}
	// A clickable Markdown link, not just text.
	if !strings.Contains(demo, "]("+links[0]) {
		t.Errorf("the Demo section names %s but does not link it ([…](%s))", links[0], links[0])
	}
	if strings.Contains(demo, "execute-api") {
		t.Error("the Demo section points at the API's own URL; the demo is the CloudFront site")
	}
	// It says how to see it as on a phone, and how to check it is current.
	for _, want := range []string{"360", "LIVE_DEMO=1", "scripts/deploy.sh", "scripts/smoke.sh"} {
		if !strings.Contains(demo, want) {
			t.Errorf("the Demo section does not mention %q", want)
		}
	}

	b, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatal(err)
	}
	readme := string(b)
	if !strings.Contains(readme, "[Demo](#demo)") {
		t.Error("README.md's Contents line does not link [Demo](#demo)")
	}
	if i, j := strings.Index(readme, "\n## Demo\n"), strings.Index(readme, "\n## "); i != j {
		t.Error("Demo is not the README's first section: a reviewer should find the link first")
	}
}

// The live site serves this commit's frontend, byte for byte: a change to
// web/ that was not deployed fails here.
func TestUS17_AC2_LiveSiteServesThisFrontend(t *testing.T) {
	base := liveOrSkip(t)
	files, err := filepath.Glob(filepath.Join(webDir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("web/ is empty")
	}
	get := func(path string) (*http.Response, []byte) {
		t.Helper()
		res, err := liveClient.Get(base + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		return res, body
	}
	index, err := os.ReadFile(filepath.Join(webDir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if res, body := get("/"); res.StatusCode != http.StatusOK || !bytes.Equal(body, index) {
		t.Errorf("GET / is %d and differs from web/index.html: redeploy with scripts/deploy.sh", res.StatusCode)
	}
	for _, f := range files {
		name := filepath.Base(f)
		local, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		res, body := get("/" + url.PathEscape(name))
		switch {
		case res.StatusCode != http.StatusOK:
			t.Errorf("GET /%s is %d: redeploy with scripts/deploy.sh", name, res.StatusCode)
		case !bytes.Equal(body, local):
			t.Errorf("the live %s differs from web/%s: redeploy with scripts/deploy.sh", name, name)
		}
	}
}

// A whole quiz on a phone-sized screen, against the live API and DynamoDB:
// the walks of the US-05 layout tests (testdata/us05_layout.js, in a 360 px
// frame), with the live site behind a local proxy so that the walking
// script can be added to its page.
func TestUS17_AC2_FullRunOnPhoneSizedScreen(t *testing.T) {
	base := liveOrSkip(t)
	browser := browserOrSkip(t)

	target, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	proxy := &httputil.ReverseProxy{
		// Only the request itself: no X-Forwarded-* headers about the
		// machine running the test.
		Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(target) },
	}
	const script = "/__test/us05_layout.js"
	srv := httptest.NewServer(withScript(script, filepath.Join("testdata", "us05_layout.js"))(proxy))
	t.Cleanup(srv.Close)

	for _, pick := range layoutPicks {
		t.Run(pick, func(t *testing.T) {
			raw := browse(t, browser, srv.URL+framePath+"?width="+strconv.Itoa(phoneWidth)+"&height=740&pick="+pick, "frame-report")
			var w layoutWalk
			if err := json.Unmarshal([]byte(raw), &w); err != nil {
				t.Fatalf("bad report: %v\n%s", err, raw)
			}
			if w.Error != "" {
				t.Fatalf("the run failed on the live site: %s", w.Error)
			}
			questions := 0
			for _, s := range w.Screens {
				if strings.HasPrefix(s.Name, "question ") {
					questions++
				}
				if s.Viewport != phoneWidth {
					t.Errorf("%s: the page was %v px wide, want %d", s.Name, s.Viewport, phoneWidth)
				}
				if s.ScrollWidth > s.ClientWidth {
					t.Errorf("%s: scrolls sideways at %d px (%v > %v)", s.Name, phoneWidth, s.ScrollWidth, s.ClientWidth)
				}
			}
			if questions < quiz.MinQuestions || questions > quiz.MaxQuestions {
				t.Errorf("the live run asked %d questions, want %d–%d", questions, quiz.MinQuestions, quiz.MaxQuestions)
			}
			// The walk goes on from the result (back and forward again,
			// US-18; sharing, US-19), so it ends on a result screen.
			if n := len(w.Screens); n == 0 || w.Screens[0].Name != "start" || !strings.HasPrefix(w.Screens[n-1].Name, "result") {
				t.Errorf("the run did not go from the start screen to the result: %d screens", n)
			}
		})
	}
}
