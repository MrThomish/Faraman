package mail

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/pem"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/http/httptest"
	netmail "net/mail"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// relay is a small mail server that writes down what it is told.
type relay struct {
	net.Listener
	conf     *tls.Config
	implicit bool // TLS from the first byte
	starttls bool // offers STARTTLS
	methods  string
	reject   string // answer to RCPT, when it is not accepted

	mu       sync.Mutex
	clear    []string // commands received without encryption
	login    string
	from, to string
	message  string
	done     chan struct{}
}

// start returns the relay, with settings that suit it.
func start(t *testing.T, r *relay) *Server {
	t.Helper()
	site := httptest.NewTLSServer(nil) // for its certificate, valid for 127.0.0.1
	site.Close()
	r.conf = &tls.Config{Certificates: site.TLS.Certificates, MinVersion: tls.VersionTLS12}
	var err error
	if r.Listener, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	r.done = make(chan struct{}, 10)
	go func() {
		for {
			c, err := r.Accept()
			if err != nil {
				return
			}
			r.talk(c)
			r.done <- struct{}{}
		}
	}()
	dir := t.TempDir()
	ca, password := filepath.Join(dir, "ca.pem"), filepath.Join(dir, "password")
	block := &pem.Block{Type: "CERTIFICATE", Bytes: site.Certificate().Raw}
	if err := os.WriteFile(ca, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(password, []byte("s3cret pass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &Server{Host: "127.0.0.1", Port: r.Addr().(*net.TCPAddr).Port, CAFile: ca, From: "faraman@example.org", User: "relay-user", PasswordFile: password}
}

func (r *relay) talk(c net.Conn) {
	defer func() { _ = c.Close() }()
	safe := r.implicit
	if safe {
		c = tls.Server(c, r.conf)
	}
	in := bufio.NewReader(c)
	say := func(s string) { _, _ = io.WriteString(c, s+"\r\n") }
	say("220 relay.example.org ESMTP")
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		r.mu.Lock()
		if !safe {
			r.clear = append(r.clear, line)
		}
		verb, rest, _ := strings.Cut(line, " ")
		answer := "250 ok"
		switch strings.ToUpper(verb) {
		case "EHLO":
			answer = "250-relay.example.org\r\n250-AUTH " + r.methods + "\r\n250-8BITMIME\r\n250 SMTPUTF8"
			if r.starttls && !safe {
				answer = "250-relay.example.org\r\n250-STARTTLS\r\n250 SIZE 1000000"
			}
		case "STARTTLS":
			say("220 go on")
			c, safe = tls.Server(c, r.conf), true
			in = bufio.NewReader(c)
			r.mu.Unlock()
			continue
		case "AUTH":
			b, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(rest, "PLAIN "))
			r.login, answer = string(b), "235 welcome"
		case "MAIL":
			r.from = rest
		case "RCPT":
			if r.to = rest; r.reject != "" {
				answer = r.reject
			}
		case "DATA":
			say("354 go on")
			var b strings.Builder
			for {
				l, err := in.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
				b.WriteString(strings.TrimPrefix(l, "."))
			}
			r.message = b.String()
		case "QUIT":
			say("221 bye")
			r.mu.Unlock()
			return
		}
		r.mu.Unlock()
		say(answer)
	}
}

const text = "Bonjour,\n\nÀ bientôt : une ligne très longue, " +
	"qui dépasse largement les soixante-seize caractères que permet cet encodage.\nhttps://faraman.example.org/access?key=ABC\n.\nfin"

func TestSend(t *testing.T) {
	for name, r := range map[string]*relay{
		"tls":      {implicit: true, methods: "PLAIN LOGIN"},
		"starttls": {starttls: true, methods: "PLAIN"},
	} {
		s := start(t, r)
		s.Security = name
		if err := s.Check(); err != nil {
			t.Fatal(err)
		}
		if err := s.Send(t.Context(), "claire@example.org", "Faraman : accès réinitialisé", text); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		<-r.done
		if r.login != "\x00relay-user\x00s3cret pass" || r.from != "FROM:<faraman@example.org>" || r.to != "TO:<claire@example.org>" {
			t.Errorf("%s: %q, %q, %q", name, r.login, r.from, r.to)
		}
		for _, line := range r.clear {
			if strings.HasPrefix(line, "AUTH") || strings.HasPrefix(line, "MAIL") {
				t.Errorf("%s: sent without encryption: %s", name, line)
			}
		}
		m, err := netmail.ReadMessage(strings.NewReader(r.message))
		if err != nil {
			t.Fatal(err)
		}
		subject, _ := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
		body, _ := io.ReadAll(quotedprintable.NewReader(m.Body))
		if subject != "Faraman : accès réinitialisé" || m.Header.Get("To") != "<claire@example.org>" || m.Header.Get("Auto-Submitted") != "auto-generated" {
			t.Errorf("%s: headers %v", name, m.Header)
		}
		if got := strings.TrimSpace(strings.ReplaceAll(string(body), "\r\n", "\n")); got != text {
			t.Errorf("%s: %q", name, got)
		}
		if _, err := m.Header.Date(); err != nil {
			t.Error(err)
		}
		r.message = ""
		if err := s.Test(t.Context()); err != nil || r.message != "" {
			t.Errorf("%s: test: %v", name, err)
		}
	}
}

func TestNothingIsSentToAnUnsafeServer(t *testing.T) {
	try := func(name string, r *relay, change func(*Server), want string) {
		t.Helper()
		s := start(t, r)
		s.Security = "starttls"
		change(s)
		if err := s.Check(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		err := s.Send(t.Context(), "claire@example.org", "s", "secret link")
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && strings.Contains(err.Error(), "claire") {
			t.Errorf("%s: the address is in the error: %v", name, err)
		}
		_ = r.Close()
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.message != "" || r.login != "" && r.reject == "" {
			t.Errorf("%s: something was sent", name)
		}
	}
	none := func(*Server) {}
	try("encryption removed on the way", &relay{methods: "PLAIN"}, none, "STARTTLS")
	try("unknown authority", &relay{starttls: true, methods: "PLAIN"}, func(s *Server) { s.CAFile = "" }, "certificate")
	try("other name", &relay{implicit: true, methods: "PLAIN"}, func(s *Server) { s.Security, s.Host = "tls", "localhost" }, "certificate")
	try("no common method", &relay{implicit: true, methods: "LOGIN"}, func(s *Server) { s.Security = "tls" }, "PLAIN")
	try("refused address", &relay{implicit: true, methods: "PLAIN", reject: "550 5.1.1 <claire@example.org>: unknown"}, func(s *Server) { s.Security = "tls" }, "550")
	if runtime.GOOS != "windows" {
		try("password that everyone can read", &relay{implicit: true, methods: "PLAIN"}, func(s *Server) {
			s.Security = "tls"
			if err := os.Chmod(s.PasswordFile, 0o644); err != nil {
				t.Fatal(err)
			}
		}, "chmod")
	}
}

func TestCheck(t *testing.T) {
	for name, c := range map[string]struct {
		s    Server
		port int
		want string
	}{
		"starttls by default": {Server{Host: "smtp.example.org", From: "a@example.org"}, 587, ""},
		"tls":                 {Server{Host: "smtp.example.org", From: "a@example.org", Security: "tls"}, 465, ""},
		"this machine":        {Server{Host: "127.0.0.1", From: "a@example.org", Security: "none"}, 25, ""},
		"other port":          {Server{Host: "smtp.example.org", From: "a@example.org", Port: 2525}, 2525, ""},
		"in clear":            {Server{Host: "192.0.2.25", From: "a@example.org", Security: "none"}, 0, "this machine only"},
		"no host":             {Server{From: "a@example.org"}, 0, "host"},
		"no sender":           {Server{Host: "h"}, 0, "from"},
		"named sender":        {Server{Host: "h", From: "Faraman <a@example.org>"}, 0, "from"},
		"security":            {Server{Host: "h", From: "a@example.org", Security: "ssl"}, 0, "security"},
		"port":                {Server{Host: "h", From: "a@example.org", Port: 70000}, 0, "port"},
		"user alone":          {Server{Host: "h", From: "a@example.org", User: "u"}, 0, "together"},
		"no authority":        {Server{Host: "h", From: "a@example.org", CAFile: "missing"}, 0, "missing"},
	} {
		err := c.s.Check()
		if c.want == "" && (err != nil || c.s.Port != c.port) || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: port %d, %v", name, c.s.Port, err)
		}
	}
}

func TestInjectedLinesAreRefused(t *testing.T) {
	s := &Server{Host: "127.0.0.1", Port: 1, From: "a@example.org", Security: "none"}
	for _, to := range []string{"", "a@example.org\r\nBcc: b@example.org", "a@example.org, b@example.org", "Name <a@example.org>"} {
		if err := s.Send(context.Background(), to, "s", "t"); err == nil || !strings.Contains(err.Error(), "not an e-mail address") {
			t.Errorf("%q: %v", to, err)
		}
	}
	m := string(message("a@example.org", "b@example.org", "one\r\nBcc: c@example.org", "t", time.Now()))
	if strings.Contains(m, "\nBcc:") {
		t.Errorf("a line was added: %s", m)
	}
}

// The log must not name an address, however the server writes it.
func TestHide(t *testing.T) {
	for in, want := range map[string]string{
		"550 5.1.1 <Claire.Martin@Example.org>: Recipient address rejected":             "550 5.1.1 <[address]>: Recipient address rejected",
		"550 5.1.1 User unknown: claire.martin":                                         "550 5.1.1 User unknown: [address]",
		"554 5.7.1 rcpt to=<claire.martin@example.org> forwards to claire@home.example": "554 5.7.1 rcpt to=<[address]> forwards to [address]",
		"454 4.7.1 Relay access denied":                                                 "454 4.7.1 Relay access denied",
		"550 no mailbox CLAIRE.MARTIN here (claire.martins)":                            "550 no mailbox [address] here (claire.martins)",
	} {
		if got := hide(in, "claire.martin@example.org"); got != want {
			t.Errorf("%q instead of %q", got, want)
		}
	}
}
