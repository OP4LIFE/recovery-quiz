package frontend

import (
	"context"
	"html"
	"html/template"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A headless Chromium-based browser (Chrome, Chromium or Edge) for the
// layout tests (US-05): Node has no layout engine, so sizes on a 360 px
// screen can only be measured in a real browser.
//
// Like Node, it is optional: the tests that need it skip when no browser is
// found. Set CHROME to a browser's path to choose one, and REQUIRE_BROWSER=1
// to fail instead of skipping.

// browserOrSkip returns the path of a Chromium-based browser, or skips t.
func browserOrSkip(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("CHROME"); p != "" {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("CHROME=%s: %v", p, err)
		}
		return p
	}
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "chrome", "msedge", "microsoft-edge"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	var known []string
	switch runtime.GOOS {
	case "windows":
		for _, dir := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LocalAppData")} {
			if dir != "" {
				known = append(known,
					filepath.Join(dir, "Google", "Chrome", "Application", "chrome.exe"),
					filepath.Join(dir, "Microsoft", "Edge", "Application", "msedge.exe"))
			}
		}
	case "darwin":
		known = []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		}
	}
	for _, p := range known {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	why := "no Chrome, Chromium or Edge found (set CHROME to its path)"
	if os.Getenv("REQUIRE_BROWSER") != "" {
		t.Fatal(why)
	}
	t.Skip(why + "; the layout tests need a headless browser")
	return ""
}

// framePath is a test page that shows the quiz in an iframe of a given size
// (?width=&height=, CSS pixels), passing its other query parameters on to the
// quiz page. A browser window cannot be made as narrow as a phone everywhere
// (headless Chrome on Windows keeps it at least 500 px wide), but an iframe
// can: inside it, the viewport, media queries and layout are those of a
// screen that size. A message the quiz page posts to its parent is written
// into the test page as #frame-report, where browse can read it.
const framePath = "/__test/frame.html"

var framePage = template.Must(template.New("frame").Parse(`<!DOCTYPE html>
<html><head><meta charset="utf-8"></head>
<body style="margin:0">
<iframe src="{{.Src}}" style="border:0;display:block;width:{{.Width}}px;height:{{.Height}}px"></iframe>
<script>
addEventListener("message", (e) => {
  if (e.origin !== location.origin) return;
  const pre = document.createElement("pre");
  pre.id = "frame-report";
  pre.textContent = String(e.data);
  document.body.append(pre);
});
</script>
</body></html>
`))

// withScript wraps a site's handler so that the page at / (as the handler
// serves it) also loads the module at scriptPath (after main.js), served
// from the file src, and so
// that framePath serves the frame page. The quiz page's CSP allows the
// script: it is on the same origin.
func withScript(scriptPath, src string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case framePath:
				q := r.URL.Query()
				width, err1 := strconv.Atoi(q.Get("width"))
				height, err2 := strconv.Atoi(q.Get("height"))
				if err1 != nil || err2 != nil {
					http.Error(w, "width and height are required", http.StatusBadRequest)
					return
				}
				q.Del("width")
				q.Del("height")
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				framePage.Execute(w, map[string]any{"Src": "/?" + q.Encode(), "Width": width, "Height": height})
			case "/":
				// The page next serves (web/index.html locally, the live
				// one through a proxy), whole and uncompressed, with the
				// script added.
				in := r.Clone(r.Context())
				for _, h := range []string{"Accept-Encoding", "If-Modified-Since", "If-None-Match", "Range"} {
					in.Header.Del(h)
				}
				rec := httptest.NewRecorder()
				next.ServeHTTP(rec, in)
				page := rec.Body.String()
				if rec.Code != http.StatusOK || !strings.Contains(page, "</body>") {
					http.Error(w, "the quiz page is missing: "+strconv.Itoa(rec.Code), http.StatusBadGateway)
					return
				}
				tag := `<script type="module" src="` + scriptPath + `"></script>`
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Cache-Control", "no-store")
				w.Write([]byte(strings.Replace(page, "</body>", tag+"\n</body>", 1)))
			case scriptPath:
				js, err := os.ReadFile(src)
				if err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
				w.Write(js)
			default:
				next.ServeHTTP(w, r)
			}
		})
	}
}

// browse opens url in a fresh headless browser profile, waits for the page
// and its scripts to settle and returns the text of the element #id, which a
// script must have added.
func browse(t *testing.T, browser, url, id string) string {
	t.Helper()
	// Not t.TempDir: the browser's helper processes can hold the profile a
	// moment after it exits, and that must not fail the test.
	profile, err := os.MkdirTemp("", "rq-browser-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(profile) })

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, browser,
		"--headless=new",
		"--disable-gpu",
		"--user-data-dir="+profile,
		"--window-size=1024,1024",
		"--force-device-scale-factor=1",
		"--hide-scrollbars",
		// Nothing but the test server: no sync, updates, pings or other
		// background traffic from a test browser.
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-extensions",
		"--disable-sync",
		"--disable-background-networking",
		"--disable-component-update",
		"--disable-default-apps",
		"--no-pings",
		"--metrics-recording-only",
		// Virtual time: timers run as fast as the page lets them, while
		// requests to the test server are waited for.
		"--virtual-time-budget=60000",
		"--dump-dom",
		url,
	)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		t.Fatalf("the browser did not finish %s in time", url)
	}
	if err != nil {
		stderr := ""
		if ee, ok := err.(*exec.ExitError); ok {
			stderr = string(ee.Stderr)
		}
		t.Fatalf("%s: %v\n%s", browser, err, stderr)
	}
	m := regexp.MustCompile(`(?s)<[a-z]+ id="` + regexp.QuoteMeta(id) + `"[^>]*>(.*?)</[a-z]+>`).FindStringSubmatch(string(out))
	if m == nil {
		t.Fatalf("the page at %s has no #%s after its scripts ran:\n%.2000s", url, id, out)
	}
	return html.UnescapeString(m[1])
}
