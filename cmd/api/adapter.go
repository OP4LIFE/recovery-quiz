package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"

	"github.com/aws/aws-lambda-go/events"
)

// lambdaHandler is what lambda.Start runs for an HTTP API.
type lambdaHandler func(context.Context, events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error)

// adapt runs h for API Gateway HTTP API events, so the API is a plain
// http.Handler everywhere else (tests, local servers).
//
// A request that cannot be turned into an *http.Request is answered with a
// 400 here; adapt never returns an error, because Lambda would turn that into
// a 502 without our error body.
func adapt(h http.Handler) lambdaHandler {
	return func(ctx context.Context, e events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
		req, err := toRequest(ctx, e)
		if err != nil {
			return events.APIGatewayV2HTTPResponse{
				StatusCode: http.StatusBadRequest,
				Headers:    map[string]string{"Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store"},
				Body:       `{"error":{"code":"invalid_request","message":"The request could not be read."}}`,
			}, nil
		}
		w := &responseWriter{header: make(http.Header)}
		h.ServeHTTP(w, req)
		return w.response(), nil
	}
}

// toRequest builds the *http.Request API Gateway received. With a named stage
// the raw path starts with it, so it is removed; the $default stage has no
// prefix.
func toRequest(ctx context.Context, e events.APIGatewayV2HTTPRequest) (*http.Request, error) {
	body := []byte(e.Body)
	if e.IsBase64Encoded {
		var err error
		if body, err = base64.StdEncoding.DecodeString(e.Body); err != nil {
			return nil, fmt.Errorf("decoding base64 body: %w", err)
		}
	}
	path := e.RawPath
	if stage := e.RequestContext.Stage; stage != "" && stage != "$default" {
		path = strings.TrimPrefix(path, "/"+stage)
	}
	if path == "" || path[0] != '/' {
		path = "/" + path
	}
	if e.RawQueryString != "" {
		path += "?" + e.RawQueryString
	}
	req, err := http.NewRequestWithContext(ctx, e.RequestContext.HTTP.Method, path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, v := range e.Headers {
		req.Header.Set(k, v)
	}
	req.RequestURI = path
	return req, nil
}

// responseWriter collects a response for API Gateway.
type responseWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *responseWriter) Header() http.Header { return w.header }

func (w *responseWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(b)
}

func (w *responseWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

func (w *responseWriter) response() events.APIGatewayV2HTTPResponse {
	status := w.status
	if status == 0 {
		status = http.StatusOK
	}
	headers := make(map[string]string, len(w.header))
	for k, v := range w.header {
		headers[k] = strings.Join(v, ", ")
	}
	return events.APIGatewayV2HTTPResponse{StatusCode: status, Headers: headers, Body: w.body.String()}
}
