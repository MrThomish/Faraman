// Package collector reads the sources regularly and keeps their last answer.
// A source is an agent, or a module run here for a service that has an API.
//
// The interface always calls the agents, never the other way round: an agent
// in an exposed zone needs no way in to the internal network.
package collector

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/MrThomish/faraman/internal/agent"
	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/limit"
	"github.com/MrThomish/faraman/internal/module"
)

// Reason says why a source could not be read. The interface translates it.
type Reason string

const (
	ReasonNone        Reason = ""
	ReasonTimeout     Reason = "timeout"
	ReasonRefused     Reason = "refused"
	ReasonCertificate Reason = "certificate"
	ReasonContract    Reason = "contract"
	ReasonInvalid     Reason = "invalid"
	ReasonNetwork     Reason = "network"
)

// Source is an agent to read at an address, or modules to run here.
type Source struct {
	ID, Name, URL string
	Runners       []*module.Runner
}

// State is what is known of a source.
type State struct {
	Source
	// Failure is empty when the last reading succeeded.
	Failure Reason
	// LastTry and LastSuccess use the clock of the interface.
	LastTry, LastSuccess time.Time
	// Skew is how far the clock of the agent is ahead of the interface.
	Skew time.Duration
	// Version is that of the agent in its last answer. It is empty when the
	// agent does not give it, or when there is no agent.
	Version   string
	Documents []Document
}

// Document is a document with what the collector knows about it.
type Document struct {
	contract.Document
	// Kept is true when Views come from an earlier reading, because the last
	// one gave nothing. KeptFrom is the time of that reading.
	Kept     bool
	KeptFrom time.Time
	// KeptMessages are those that came with these views, and still hold: lines
	// that were left out, for example.
	KeptMessages []contract.Text
}

// Collector reads all the sources.
type Collector struct {
	client  *http.Client
	refresh time.Duration
	// decoding lets one answer be decoded at a time, which bounds the memory
	// that several machines taken over together could use.
	decoding sync.Mutex
	mu       sync.RWMutex
	states   []State
}

// New prepares a collector. Start must then be called.
func New(sources []Source, conf *tls.Config, refresh time.Duration) *Collector {
	c := &Collector{refresh: refresh, client: &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: conf, TLSHandshakeTimeout: 5 * time.Second,
			DialContext:         (&net.Dialer{Timeout: 4 * time.Second}).DialContext,
			MaxIdleConnsPerHost: 1, IdleConnTimeout: 2 * time.Minute,
		},
		// An agent never redirects.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	for _, s := range sources {
		c.states = append(c.states, State{Source: s})
	}
	return c
}

// soon is the first wait after an agent that does not answer yet.
const soon = time.Second

// wait returns the time before the next reading of a source. An agent that
// starts just after the interface, as when an update restarts both, refuses
// the first reading: it is tried again soon, then less and less often.
// Everything else waits for its turn, so that a wrong right or certificate is
// not repeated to a service that counts the refusals.
func (c *Collector) wait(i, tries int) time.Duration {
	c.mu.RLock()
	s := c.states[i]
	c.mu.RUnlock()
	if s.Failure != ReasonRefused || !s.LastSuccess.IsZero() || tries > 5 {
		return c.refresh
	}
	return min(c.refresh, soon<<tries)
}

// Start reads each source now, then regularly until ctx ends.
func (c *Collector) Start(ctx context.Context) {
	for i := range c.states {
		go func() {
			for tries := 0; ; tries++ {
				c.read(ctx, i)
				select {
				case <-ctx.Done():
					return
				case <-time.After(c.wait(i, tries)):
				}
			}
		}()
	}
}

// ReadAll reads every source once.
func (c *Collector) ReadAll(ctx context.Context) {
	var wg sync.WaitGroup
	for i := range c.states {
		wg.Go(func() { c.read(ctx, i) })
	}
	wg.Wait()
}

// States returns what is known now. The result must not be modified.
func (c *Collector) States() []State {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return append([]State(nil), c.states...)
}

func (c *Collector) read(ctx context.Context, i int) {
	c.mu.RLock()
	source := c.states[i].Source
	c.mu.RUnlock()
	envelope, err := c.fetch(ctx, source)
	if ctx.Err() != nil {
		return
	}
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	s := &c.states[i]
	s.LastTry = now
	failure := classify(err)
	if failure != s.Failure {
		if err != nil {
			slog.Warn("source cannot be read", "source", s.ID, "error", err)
		} else {
			slog.Info("source can be read again", "source", s.ID)
		}
	}
	s.Failure = failure
	if err != nil {
		return
	}
	s.Documents = merge(s.Documents, envelope.Documents, s.LastSuccess)
	s.LastSuccess = now
	s.Version = envelope.Version
	s.Skew = 0
	for _, d := range envelope.Documents {
		if skew := d.ReadAt.Sub(now); skew > time.Minute || skew < -time.Minute {
			s.Skew = skew.Round(time.Second)
		}
	}
}

// merge keeps the views of the previous reading when a module has none left.
func merge(old []Document, fresh []contract.Document, oldTime time.Time) []Document {
	out := make([]Document, len(fresh))
	for i, d := range fresh {
		out[i] = Document{Document: d}
		if len(d.Views) > 0 || d.Status == contract.StatusOK {
			continue
		}
		for _, o := range old {
			if o.ID == d.ID && len(o.Views) > 0 {
				out[i].Views, out[i].DataAt = o.Views, o.DataAt
				out[i].Kept, out[i].KeptFrom = true, oldTime
				out[i].KeptMessages = o.Messages
				if o.Kept {
					out[i].KeptFrom, out[i].KeptMessages = o.KeptFrom, o.KeptMessages
				}
			}
		}
	}
	return out
}

var (
	errContract = errors.New("the agent speaks another version of the contract")
	errInvalid  = errors.New("invalid answer")
)

func (c *Collector) fetch(ctx context.Context, s Source) (*contract.Envelope, error) {
	if len(s.Runners) > 0 {
		e := agent.Collect(ctx, s.ID, s.Runners) // the runners check the documents
		return &e, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(s.URL, "/")+agent.Path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errInvalid
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, contract.MaxBytes+1))
	if err != nil {
		return nil, err
	}
	return c.decode(body)
}

func (c *Collector) decode(body []byte) (*contract.Envelope, error) {
	if len(body) > contract.MaxBytes || !limit.JSON(body, contract.MaxObjects, contract.MaxValues) {
		return nil, errors.Join(errInvalid, errors.New("the answer is too large"))
	}
	c.decoding.Lock()
	defer c.decoding.Unlock()
	// The version is read first: the rest may be laid out differently.
	var v struct {
		Contract string `json:"contract"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		return nil, errors.Join(errInvalid, err)
	}
	if v.Contract != contract.Version {
		return nil, errContract
	}
	e := new(contract.Envelope)
	if err := json.Unmarshal(body, e); err != nil {
		return nil, errors.Join(errInvalid, err)
	}
	if len(e.Documents) > contract.MaxDocuments || e.Version != "" && !contract.ValidVersion(e.Version) {
		return nil, errInvalid
	}
	seen := map[string]bool{}
	for i := range e.Documents {
		if err := e.Documents[i].Validate(); err != nil {
			return nil, errors.Join(errInvalid, err)
		}
		if seen[e.Documents[i].ID] {
			return nil, errInvalid
		}
		seen[e.Documents[i].ID] = true
	}
	return e, nil
}

func classify(err error) Reason {
	var (
		timeout  net.Error
		verify   *tls.CertificateVerificationError
		alert    tls.AlertError
		record   tls.RecordHeaderError
		unknown  x509.UnknownAuthorityError
		hostname x509.HostnameError
		op       *net.OpError
	)
	switch {
	case err == nil:
		return ReasonNone
	case errors.Is(err, errContract):
		return ReasonContract
	case errors.Is(err, errInvalid):
		return ReasonInvalid
	case errors.As(err, &timeout) && timeout.Timeout():
		return ReasonTimeout
	case errors.As(err, &verify), errors.As(err, &alert), errors.As(err, &record),
		errors.As(err, &unknown), errors.As(err, &hostname), strings.Contains(err.Error(), "remote error: tls:"):
		return ReasonCertificate
	case errors.As(err, &op) && op.Op == "dial" && strings.Contains(err.Error(), "refused"):
		return ReasonRefused
	}
	return ReasonNetwork
}
