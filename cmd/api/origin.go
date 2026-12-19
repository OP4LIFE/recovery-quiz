package main

import (
	"crypto/subtle"
	"net/http"
)

// originHeader is the header CloudFront adds to every request it sends to the
// API (template.yaml, OriginCustomHeaders on the API origin only). Its value
// is ORIGIN_SECRET, which is never in the repository (US-21).
const originHeader = "X-Origin-Verify"

// forbiddenBody is the response to a request that did not come through
// CloudFront. Like every API error it is a fixed sentence that echoes nothing.
const forbiddenBody = `{"error":{"code":"forbidden","message":"Requests must come through the site."}}`

// requireOrigin answers 403 to every request whose originHeader is not
// secret, before next sees it, so a caller of the public execute-api URL
// cannot skip the throttles and the AWS WAF limits at the edge (US-21). It
// reads nothing about the client (US-09): only a value CloudFront itself sets.
//
// An empty secret refuses everything: a function deployed without one fails
// closed instead of open.
func requireOrigin(secret string, next http.Handler) http.Handler {
	want := []byte(secret)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Values(originHeader)
		if len(want) == 0 || len(got) != 1 || subtle.ConstantTimeCompare([]byte(got[0]), want) != 1 {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(forbiddenBody))
			return
		}
		// The handler has no use for the value: keep it out of its reach.
		r.Header.Del(originHeader)
		next.ServeHTTP(w, r)
	})
}
