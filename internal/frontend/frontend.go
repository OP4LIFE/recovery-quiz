// Package frontend serves the static frontend (web/) and the API on one
// origin, the way CloudFront does in the deployed stack (template.yaml): every
// path that starts with /sessions goes to the API, everything else is a file
// from web/, with index.html at /.
//
// It is for local development (cmd/dev) and for the frontend's tests; in AWS
// CloudFront does this routing. Standard library only.
package frontend

import (
	"net/http"
	"strings"
)

// APIPrefix is the path prefix CloudFront sends to the API (the /sessions*
// behavior in template.yaml).
const APIPrefix = "/sessions"

// Handler returns a handler that sends /sessions* to api and serves every
// other path from the directory webDir.
func Handler(webDir string, api http.Handler) http.Handler {
	files := http.FileServer(http.Dir(webDir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, APIPrefix) {
			api.ServeHTTP(w, r)
			return
		}
		// The deploy uploads with Cache-Control: no-cache, so a new version
		// shows up at once; do the same locally.
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})
}
