package collector

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MrThomish/faraman/internal/agent"
	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/module"
	"github.com/MrThomish/faraman/internal/pki"
)

type fake struct{ read func() contract.Document }

func (f fake) Read(context.Context) contract.Document { return f.read() }

func good() contract.Document {
	return contract.Document{
		Title: contract.Text{"en": "Test"}, Status: contract.StatusOK, ReadAt: time.Now(),
		Views: []contract.View{{ID: "v", Title: contract.Text{"en": "V"}, Kind: contract.KindTable,
			Columns: []contract.Column{{ID: "a", Title: contract.Text{"en": "A"}, Type: contract.TypeText}},
			Rows:    [][]string{{"x"}}}},
	}
}

type lab struct {
	ca     pki.Pair
	client *tls.Config
}

func pair(t *testing.T, p pki.Pair, err error) tls.Certificate {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	c, err := tls.X509KeyPair(p.Cert, p.Key)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func newLab(t *testing.T) *lab {
	ca, err := pki.NewAuthority(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := pki.Pool(ca.Cert)
	p, err := pki.NewClient(ca, "faraman-interface", time.Now())
	return &lab{ca, pki.ClientTLS(pool, pair(t, p, err))}
}

func (l *lab) serve(t *testing.T, h http.Handler) string {
	t.Helper()
	return l.serveOn(t, "127.0.0.1:0", h)
}

func (l *lab) serveOn(t *testing.T, address string, h http.Handler) string {
	t.Helper()
	pool, _ := pki.Pool(l.ca.Cert)
	p, err := pki.NewServer(l.ca, "agent", []string{"127.0.0.1"}, time.Now())
	s := httptest.NewUnstartedServer(h)
	_ = s.Listener.Close()
	s.Listener = listen(t, address)
	s.TLS = pki.AgentTLS(pool, pair(t, p, err), "faraman-interface")
	s.StartTLS()
	t.Cleanup(s.Close)
	return s.URL
}

func listen(t *testing.T, address string) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func runner(id string, m module.Module) *module.Runner {
	return &module.Runner{ID: id, Type: "fake", Module: m, Timeout: 200 * time.Millisecond}
}

func one(t *testing.T, conf *tls.Config, url string) State {
	t.Helper()
	c := New([]Source{{ID: "s", Name: "S", URL: url}}, conf, time.Hour)
	c.ReadAll(t.Context())
	return c.States()[0]
}

func TestOneFailingModuleDoesNotStopTheOthers(t *testing.T) {
	l := newLab(t)
	url := l.serve(t, agent.Handler("a", "test", []*module.Runner{
		runner("good", fake{good}),
		runner("crash", fake{func() contract.Document { panic("boom") }}),
		runner("hang", fake{func() contract.Document { time.Sleep(time.Second); return good() }}),
		runner("invalid", fake{func() contract.Document { d := good(); d.Views[0].Rows[0] = nil; return d }}),
	}))
	s := one(t, l.client, url)
	if s.Failure != ReasonNone || len(s.Documents) != 4 {
		t.Fatalf("failure %q, %d documents", s.Failure, len(s.Documents))
	}
	for i, d := range s.Documents {
		want := contract.StatusUnavailable
		if i == 0 {
			want = contract.StatusOK
		}
		if d.Status != want {
			t.Errorf("%s: %s, want %s", d.ID, d.Status, want)
		}
	}
}

func TestModulesRunWithoutAgent(t *testing.T) {
	broken := false
	c := New([]Source{{ID: "s", Runners: []*module.Runner{runner("m", fake{func() contract.Document {
		if broken {
			panic("boom")
		}
		return good()
	}})}}}, nil, time.Hour)
	c.ReadAll(t.Context())
	if s := c.States()[0]; s.Failure != ReasonNone || len(s.Documents) != 1 || s.Documents[0].Status != contract.StatusOK {
		t.Fatalf("%+v", s)
	}
	broken = true
	c.ReadAll(t.Context())
	if d := c.States()[0].Documents[0]; !d.Kept || d.Status != contract.StatusUnavailable {
		t.Errorf("%+v", d)
	}
}

func TestLastKnownDataIsKeptAndMarked(t *testing.T) {
	l := newLab(t)
	broken := false
	h := agent.Handler("a", "test", []*module.Runner{runner("m", fake{func() contract.Document {
		if broken {
			return contract.Document{Title: contract.Text{"en": "Test"}, Status: contract.StatusUnavailable, ReadAt: time.Now()}
		}
		return good()
	}})})
	down := false
	url := l.serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		h.ServeHTTP(w, r)
	}))
	c := New([]Source{{ID: "s", URL: url}}, l.client, time.Hour)
	c.ReadAll(t.Context())
	first := c.States()[0].LastSuccess
	time.Sleep(30 * time.Millisecond) // the clock of Windows moves in steps

	broken = true
	c.ReadAll(t.Context())
	c.ReadAll(t.Context())
	d := c.States()[0].Documents[0]
	if !d.Kept || len(d.Views) != 1 || !d.KeptFrom.Equal(first) || d.Status != contract.StatusUnavailable {
		t.Errorf("module failure: %+v", d)
	}

	down = true
	time.Sleep(30 * time.Millisecond)
	c.ReadAll(t.Context())
	s := c.States()[0]
	if s.Failure != ReasonInvalid || len(s.Documents) != 1 || !s.LastTry.After(s.LastSuccess) {
		t.Errorf("source failure: %+v", s)
	}
}

// What was said of data still holds when only that data is left.
func TestMessagesOfKeptDataAreKept(t *testing.T) {
	doc := good()
	doc.Status, doc.Messages = contract.StatusPartial, []contract.Text{{"en": "2 lines left out"}}
	c := New([]Source{{ID: "s", Runners: []*module.Runner{runner("m", fake{func() contract.Document { return doc }})}}}, nil, time.Hour)
	c.ReadAll(t.Context())
	doc = contract.Document{Title: contract.Text{"en": "Test"}, Status: contract.StatusUnavailable, ReadAt: time.Now(),
		Messages: []contract.Text{{"en": "stopped"}}}
	for range 2 {
		c.ReadAll(t.Context())
		d := c.States()[0].Documents[0]
		if len(d.Messages) != 1 || d.Messages[0]["en"] != "stopped" || len(d.KeptMessages) != 1 || d.KeptMessages[0]["en"] != "2 lines left out" {
			t.Errorf("%v, kept %v", d.Messages, d.KeptMessages)
		}
	}
}

// An update restarts the interface and the agent of one machine, in any order.
func TestAgentThatStartsLaterIsReadSoon(t *testing.T) {
	l := newLab(t)
	free := listen(t, "127.0.0.1:0")
	address := free.Addr().String()
	_ = free.Close()
	c := New([]Source{{ID: "s", URL: "https://" + address}}, l.client, time.Hour)
	c.Start(t.Context())
	until := func(done func(State) bool) State {
		t.Helper()
		for range 200 {
			if s := c.States()[0]; done(s) {
				return s
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("nothing after 10 seconds: %+v", c.States()[0])
		return State{}
	}
	if s := until(func(s State) bool { return !s.LastTry.IsZero() }); s.Failure != ReasonRefused {
		t.Fatalf("no agent yet: %+v", s)
	}
	l.serveOn(t, address, agent.Handler("a", "test", []*module.Runner{runner("m", fake{good})}))
	until(func(s State) bool { return !s.LastSuccess.IsZero() })
}

func TestOnlyAnAbsentAgentIsTriedAgainSoon(t *testing.T) {
	c := New([]Source{{ID: "s"}}, nil, 30*time.Second)
	for _, test := range []struct {
		state State
		tries int
		want  time.Duration
	}{
		{State{Failure: ReasonRefused}, 0, time.Second},
		{State{Failure: ReasonRefused}, 3, 8 * time.Second},
		{State{Failure: ReasonRefused}, 5, 30 * time.Second},
		{State{Failure: ReasonRefused}, 1000, 30 * time.Second},
		{State{Failure: ReasonRefused, LastSuccess: time.Now()}, 0, 30 * time.Second},
		{State{Failure: ReasonCertificate}, 0, 30 * time.Second},
		{State{LastSuccess: time.Now()}, 0, 30 * time.Second},
	} {
		c.states[0] = test.state
		if got := c.wait(0, test.tries); got != test.want {
			t.Errorf("%s after %d tries: %v instead of %v", test.state.Failure, test.tries, got, test.want)
		}
	}
}

func TestOnlyTheInterfaceCanReadAnAgent(t *testing.T) {
	l := newLab(t)
	url := l.serve(t, agent.Handler("a", "test", []*module.Runner{runner("m", fake{good})}))
	pool, _ := pki.Pool(l.ca.Cert)

	server, err := pki.NewServer(l.ca, "agent", []string{"faraman-interface"}, time.Now())
	other, err2 := pki.NewClient(l.ca, "someone", time.Now())
	stranger := newLab(t)
	strangerPair := stranger.client.Clone()
	strangerPair.RootCAs = pool
	for name, conf := range map[string]*tls.Config{
		"no certificate":       {RootCAs: pool, MinVersion: tls.VersionTLS13},
		"agent certificate":    pki.ClientTLS(pool, pair(t, server, err)),
		"other client":         pki.ClientTLS(pool, pair(t, other, err2)),
		"another authority":    strangerPair,
		"agent is not trusted": stranger.client,
	} {
		if s := one(t, conf, url); s.Failure != ReasonCertificate || len(s.Documents) > 0 {
			t.Errorf("%s: failure %q, %d documents", name, s.Failure, len(s.Documents))
		}
	}
	if s := one(t, l.client, url); s.Failure != ReasonNone {
		t.Errorf("the interface itself: %q", s.Failure)
	}
}

func TestAgentAcceptsNoCommand(t *testing.T) {
	h := agent.Handler("a", "test", []*module.Runner{runner("m", fake{good})})
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, agent.Path, nil))
		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: %d", method, w.Code)
		}
	}
}

func TestDoubtfulAnswersAreRefused(t *testing.T) {
	l := newLab(t)
	envelope := func(change func(*contract.Envelope)) string {
		d := good()
		d.Contract, d.ID = contract.Version, "m"
		e := contract.Envelope{Contract: contract.Version, Documents: []contract.Document{d}}
		change(&e)
		b, _ := json.Marshal(e)
		return string(b)
	}
	for name, c := range map[string]struct {
		body string
		want Reason
	}{
		"right":            {envelope(func(*contract.Envelope) {}), ReasonNone},
		"not JSON":         {"<html>", ReasonInvalid},
		"newer contract":   {`{"contract":"faraman/2","documents":"other"}`, ReasonContract},
		"invalid document": {envelope(func(e *contract.Envelope) { e.Documents[0].Title = nil }), ReasonInvalid},
		"duplicate":        {envelope(func(e *contract.Envelope) { e.Documents = append(e.Documents, e.Documents[0]) }), ReasonInvalid},
		"path in an id":    {envelope(func(e *contract.Envelope) { e.Documents[0].ID = "../x" }), ReasonInvalid},
		"text as version":  {envelope(func(e *contract.Envelope) { e.Version = "1.0 <b>" }), ReasonInvalid},
		"too many documents": {envelope(func(e *contract.Envelope) {
			for i := range contract.MaxDocuments {
				d := e.Documents[0]
				d.ID = fmt.Sprint("m", i)
				e.Documents = append(e.Documents, d)
			}
		}), ReasonInvalid},
		"long version": {envelope(func(e *contract.Envelope) { e.Version = strings.Repeat("1", 64) }), ReasonInvalid},
	} {
		url := l.serve(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(c.body)) }))
		if s := one(t, l.client, url); s.Failure != c.want {
			t.Errorf("%s: %q, want %q", name, s.Failure, c.want)
		}
	}
	if s := one(t, l.client, "https://127.0.0.1:1"); s.Failure != ReasonRefused {
		t.Errorf("closed port: %q", s.Failure)
	}
}

// What would fill the memory is refused before it is decoded.
func TestAnswersTooLarge(t *testing.T) {
	c := New(nil, nil, time.Hour)
	const right = `{"contract":"faraman/1","documents":[]}`
	if _, err := c.decode([]byte(right + strings.Repeat(" ", contract.MaxBytes-len(right)))); err != nil {
		t.Errorf("the largest answer allowed: %v", err)
	}
	for name, body := range map[string]string{
		"bytes":   right + strings.Repeat(" ", contract.MaxBytes-len(right)+1),
		"values":  `{"contract":"faraman/1","documents":[` + strings.Repeat("[],", contract.MaxValues) + `[]]}`,
		"objects": `{"contract":"faraman/1","documents":[` + strings.Repeat("{},", contract.MaxObjects) + `{}]}`,
	} {
		if _, err := c.decode([]byte(body)); err == nil || !strings.Contains(err.Error(), "too large") {
			t.Errorf("too many %s: %v", name, err)
		}
	}
}

// The agent and the interface are updated one after the other.
func TestVersionOfTheAgent(t *testing.T) {
	l := newLab(t)
	runners := []*module.Runner{runner("m", fake{good})}
	for _, version := range []string{"0.3.0", "0.4.0-rc.1+dev", "dev-0a1b2c3", "dev", ""} {
		if s := one(t, l.client, l.serve(t, agent.Handler("a", version, runners))); s.Failure != ReasonNone || s.Version != version {
			t.Errorf("%q becomes %q, failure %q", version, s.Version, s.Failure)
		}
	}
}

func TestClockSkewIsNoticed(t *testing.T) {
	l := newLab(t)
	url := l.serve(t, agent.Handler("a", "test", []*module.Runner{runner("m", fake{func() contract.Document {
		d := good()
		d.ReadAt = time.Now().Add(-10 * time.Minute)
		return d
	}})}))
	if s := one(t, l.client, url); !strings.HasPrefix(s.Skew.String(), "-10m") && !strings.HasPrefix(s.Skew.String(), "-9m5") {
		t.Errorf("skew = %s", s.Skew)
	}
}
