package frontend

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"recoveryquiz/internal/api"
	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
)

// site is the frontend and the API on one origin over a memory store, as
// cmd/dev runs it and CloudFront serves it.
type site struct {
	*httptest.Server
	store *session.MemoryStore
}

func newSite(t *testing.T) *site {
	t.Helper()
	return newSiteWith(t, nil)
}

// newSiteWith is newSite with its handler wrapped by wrap, if not nil.
func newSiteWith(t *testing.T, wrap func(http.Handler) http.Handler) *site {
	t.Helper()
	store := session.NewMemoryStore()
	svc := session.NewService(store, quiz.DefaultBank())
	svc.Now = func() time.Time { return time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC) }
	h := api.NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	var handler http.Handler = Handler(webDir, h)
	if wrap != nil {
		handler = wrap(handler)
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return &site{Server: srv, store: store}
}

func (s *site) do(t *testing.T, method, path string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, s.URL+path, nil)
	if err != nil {
		t.Fatal(err)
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
	return res, string(b)
}

func TestHandlerRoutesLikeCloudFront(t *testing.T) {
	s := newSite(t)
	tests := []struct {
		method, path string
		status       int
		contentType  string // prefix
		contains     string
	}{
		{"GET", "/", 200, "text/html", `id="start-button"`},
		{"GET", "/index.html", 301, "", ""}, // FileServer redirects to /
		{"GET", "/main.js", 200, "text/javascript", "createApp"},
		{"GET", "/app.js", 200, "text/javascript", "export function createApp"},
		{"GET", "/api.js", 200, "text/javascript", "export function createApi"},
		{"GET", "/styles.css", 200, "text/css", ""},
		{"POST", "/sessions", 201, "application/json", `"sessionId"`},
		{"GET", "/sessions/not-an-id", 404, "application/json", "session_not_found"},
		{"GET", "/sessionsx", 404, "application/json", "not_found"}, // /sessions* is the API's, as in CloudFront
		{"GET", "/no-such-file.js", 404, "", ""},
	}
	client := s.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			res, body := s.do(t, tt.method, tt.path)
			if res.StatusCode != tt.status {
				t.Fatalf("status = %d, want %d: %s", res.StatusCode, tt.status, body)
			}
			if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, tt.contentType) {
				t.Errorf("Content-Type = %q, want %s…", ct, tt.contentType)
			}
			if !strings.Contains(body, tt.contains) {
				t.Errorf("body does not contain %q", tt.contains)
			}
		})
	}
}
