// Command dev runs the whole quiz locally on one origin: the frontend from
// web/ and the API over an in-memory session store, routed as CloudFront
// routes them in AWS. Nothing is persisted; a restart forgets every session.
//
//	go run ./cmd/dev                 http://127.0.0.1:8080
//	go run ./cmd/dev -addr :9000 -web ./web
package main

import (
	"flag"
	"log/slog"
	"net/http"
	"os"

	"recoveryquiz/internal/api"
	"recoveryquiz/internal/frontend"
	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on")
	web := flag.String("web", "web", "directory with the frontend files")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	svc := session.NewService(session.NewMemoryStore(), quiz.DefaultBank())
	h := frontend.Handler(*web, api.NewHandler(svc, log))

	log.Info("serving the quiz", "url", "http://"+*addr, "web", *web)
	if err := http.ListenAndServe(*addr, h); err != nil {
		log.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
