package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/aws/aws-lambda-go/events"

	"recoveryquiz/internal/api"
	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
)

func event(method, rawPath, stage, body string) events.APIGatewayV2HTTPRequest {
	e := events.APIGatewayV2HTTPRequest{RawPath: rawPath, Body: body, Headers: map[string]string{"content-type": "application/json"}}
	e.RequestContext.HTTP.Method = method
	e.RequestContext.Stage = stage
	return e
}

func TestToRequest(t *testing.T) {
	tests := []struct {
		name     string
		e        events.APIGatewayV2HTTPRequest
		wantPath string
		wantBody string
	}{
		{"default stage", event("GET", "/sessions/abc", "$default", ""), "/sessions/abc", ""},
		{"named stage", event("GET", "/prod/sessions/abc", "prod", ""), "/sessions/abc", ""},
		{"no stage", event("POST", "/sessions", "", `{"a":1}`), "/sessions", `{"a":1}`},
		{"stage only", event("POST", "/prod", "prod", ""), "/", ""},
		{"base64 body", func() events.APIGatewayV2HTTPRequest {
			e := event("POST", "/sessions", "$default", base64.StdEncoding.EncodeToString([]byte(`{"x":"é"}`)))
			e.IsBase64Encoded = true
			return e
		}(), "/sessions", `{"x":"é"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := toRequest(context.Background(), tt.e)
			if err != nil {
				t.Fatal(err)
			}
			if req.Method != tt.e.RequestContext.HTTP.Method || req.URL.Path != tt.wantPath {
				t.Errorf("got %s %s, want %s %s", req.Method, req.URL.Path, tt.e.RequestContext.HTTP.Method, tt.wantPath)
			}
			body, _ := io.ReadAll(req.Body)
			if string(body) != tt.wantBody {
				t.Errorf("body %q, want %q", body, tt.wantBody)
			}
			if req.Header.Get("Content-Type") != "application/json" {
				t.Errorf("headers %v", req.Header)
			}
		})
	}
}

// End to end through the adapter: start a session, then load it by ID, as a
// refreshed page does (US-04).
func TestAdaptRoundTrip(t *testing.T) {
	svc := session.NewService(session.NewMemoryStore(), quiz.DefaultBank())
	h := adapt(api.NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil))))
	ctx := context.Background()

	res, err := h(ctx, event("POST", "/sessions", "$default", ""))
	if err != nil || res.StatusCode != http.StatusCreated {
		t.Fatalf("POST: %d %v %s", res.StatusCode, err, res.Body)
	}
	if res.Headers["Content-Type"] != "application/json; charset=utf-8" || res.Headers["Cache-Control"] != "no-store" {
		t.Errorf("headers %v", res.Headers)
	}
	var started session.State
	if err := json.Unmarshal([]byte(res.Body), &started); err != nil {
		t.Fatal(err)
	}

	res, err = h(ctx, event("GET", "/sessions/"+started.SessionID, "$default", ""))
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("GET: %d %v %s", res.StatusCode, err, res.Body)
	}
	var got session.State
	if err := json.Unmarshal([]byte(res.Body), &got); err != nil {
		t.Fatal(err)
	}
	if got.SessionID != started.SessionID || got.Question == nil || got.Question.ID != started.Question.ID {
		t.Errorf("GET = %+v, want %+v", got, started)
	}

	res, err = h(ctx, event("GET", "/sessions/3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d", "$default", ""))
	if err != nil || res.StatusCode != http.StatusNotFound {
		t.Errorf("unknown: %d %v %s", res.StatusCode, err, res.Body)
	}
}

func TestAdaptBadEvent(t *testing.T) {
	h := adapt(http.NotFoundHandler())
	e := event("POST", "/sessions", "$default", "%%%not base64")
	e.IsBase64Encoded = true
	res, err := h(context.Background(), e)
	if err != nil || res.StatusCode != http.StatusBadRequest {
		t.Errorf("got %d %v, want a 400 response and no error", res.StatusCode, err)
	}
	e = event("BAD METHOD", "/sessions", "$default", "")
	if res, err := h(context.Background(), e); err != nil || res.StatusCode != http.StatusBadRequest {
		t.Errorf("bad method: got %d %v", res.StatusCode, err)
	}
}
