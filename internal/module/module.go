// Package module defines what a service reader is, and how it is run safely.
package module

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
)

// Module reads one service. Read never fails: a problem is reported through
// the status and messages of the document, so that it reaches the reader.
type Module interface {
	Read(ctx context.Context) contract.Document
}

// Preparer is a module that works in the background when its answer is long to
// find. Prepare waits for the end of this work.
type Preparer interface {
	Prepare(ctx context.Context)
}

// Prepare waits for the modules that work in the background. Somebody who
// checks a configuration wants the whole answer, not the first one.
func Prepare(ctx context.Context, runners []*Runner) {
	for _, r := range runners {
		if p, ok := r.Module.(Preparer); ok {
			p.Prepare(ctx)
		}
	}
}

// Factory builds a module from its settings. It must reject unknown settings.
type Factory func(settings json.RawMessage) (Module, error)

// Runner isolates a module: a crash or a hang in one never stops the others.
type Runner struct {
	ID      string
	Type    string
	Module  Module
	Timeout time.Duration
	// MinInterval caps how often the source is really read.
	MinInterval time.Duration

	mu   sync.Mutex
	last contract.Document
	busy chan struct{} // closed when the read in progress ends
}

// Document returns a recent reading, taking a new one if needed.
func (r *Runner) Document(ctx context.Context) contract.Document {
	r.mu.Lock()
	if r.busy == nil {
		if !r.last.ReadAt.IsZero() && time.Since(r.last.ReadAt) < r.MinInterval {
			defer r.mu.Unlock()
			return r.last
		}
		r.busy = make(chan struct{})
		// The reading outlives the request: others may be waiting for it.
		go r.read(r.busy) // #nosec G118 -- it has its own time limit
	}
	busy := r.busy
	r.mu.Unlock()

	timer := time.NewTimer(r.Timeout)
	defer timer.Stop()
	select {
	case <-busy:
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.last
	case <-timer.C:
	case <-ctx.Done():
	}
	return r.failure(contract.Text{
		"en": "Reading this service takes too long.",
		"fr": "La lecture de ce service prend trop de temps.",
	})
}

func (r *Runner) read(done chan struct{}) {
	ctx, cancel := context.WithTimeout(context.Background(), r.Timeout)
	defer cancel()
	doc := r.safeRead(ctx)
	doc.Contract, doc.ID, doc.Module = contract.Version, r.ID, r.Type
	if err := doc.Validate(); err != nil {
		slog.Error("module produced an invalid document", "module", r.ID, "error", err)
		doc = r.failure(internalError)
	}
	r.mu.Lock()
	r.last, r.busy = doc, nil
	r.mu.Unlock()
	close(done)
}

var internalError = contract.Text{
	"en": "The module failed. The log of Faraman on this machine has the details.",
	"fr": "Le module a échoué. Le journal de Faraman sur cette machine donne le détail.",
}

func (r *Runner) safeRead(ctx context.Context) (doc contract.Document) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("module crashed", "module", r.ID, "panic", p)
			doc = r.failure(internalError)
		}
	}()
	return r.Module.Read(ctx)
}

func (r *Runner) failure(why contract.Text) contract.Document {
	return contract.Document{
		Contract: contract.Version, ID: r.ID, Module: r.Type,
		Title:    contract.Text{"en": r.ID},
		Service:  contract.Service{Name: r.Type},
		ReadAt:   time.Now().UTC(),
		Status:   contract.StatusUnavailable,
		Messages: []contract.Text{why},
	}
}
