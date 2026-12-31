// Package agent serves the documents of the modules to the interface.
//
// An agent accepts a single request, which has no parameter. It has no way to
// receive a command.
package agent

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/module"
)

// Path is the only path that an agent answers.
const Path = "/v1/documents"

// Handler returns the documents of every module, and the version of this
// program.
func Handler(name, version string, runners []*module.Runner) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+Path, func(w http.ResponseWriter, r *http.Request) {
		answer := Collect(r.Context(), name, runners)
		answer.Version = version
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if err := json.NewEncoder(w).Encode(answer); err != nil {
			slog.Warn("answer interrupted", "error", err)
		}
	})
	return mux
}

// Collect reads all modules at the same time.
func Collect(ctx context.Context, name string, runners []*module.Runner) contract.Envelope {
	e := contract.Envelope{Contract: contract.Version, Agent: name, Documents: make([]contract.Document, len(runners))}
	var wg sync.WaitGroup
	for i, r := range runners {
		wg.Go(func() { e.Documents[i] = r.Document(ctx) })
	}
	wg.Wait()
	return e
}

// Server returns an HTTP server with safe limits.
//
// HTTP/2 is left out: in one connection, someone who is not known yet can open a
// hundred requests, never read the answers, and fill the memory. The pages are
// light enough for HTTP/1.1, and an agent gets one request at a time.
func Server(h http.Handler) *http.Server {
	only := new(http.Protocols)
	only.SetHTTP1(true)
	return &http.Server{
		Protocols:         only,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          slog.NewLogLogger(slog.Default().Handler(), slog.LevelWarn),
	}
}
