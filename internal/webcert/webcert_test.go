package webcert

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MrThomish/faraman/internal/agent"
)

// authority signs what the tests ask for.
type authority struct {
	*x509.Certificate
	key *ecdsa.PrivateKey
}

func text(certs ...*x509.Certificate) []byte {
	var out []byte
	for _, c := range certs {
		out = append(out, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})...)
	}
	return out
}

func sign(t *testing.T, template, parent *x509.Certificate, public, key any) *x509.Certificate {
	t.Helper()
	template.SerialNumber, _ = rand.Int(rand.Reader, big.NewInt(1<<62))
	if template.NotAfter.IsZero() {
		template.NotBefore, template.NotAfter = time.Now().Add(-time.Hour), time.Now().Add(365*24*time.Hour)
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, public, key)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func newAuthority(t *testing.T, name string, above *authority) *authority {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &x509.Certificate{Subject: pkix.Name{CommonName: name}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	if above == nil {
		return &authority{sign(t, c, c, &key.PublicKey, key), key}
	}
	return &authority{sign(t, c, above.Certificate, &key.PublicKey, above.key), key}
}

// certify signs the request that waits, after a change.
func (a *authority) certify(t *testing.T, s *Store, change func(*x509.Certificate)) *x509.Certificate {
	t.Helper()
	r, err := s.Request()
	if err != nil || r == nil {
		t.Fatal("no request", err)
	}
	block, _ := pem.Decode(r.PEM)
	asked, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if err := asked.CheckSignature(); err != nil {
		t.Fatal(err)
	}
	c := &x509.Certificate{Subject: asked.Subject, DNSNames: asked.DNSNames, IPAddresses: asked.IPAddresses,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	if change != nil {
		change(c)
	}
	return sign(t, c, a.Certificate, asked.PublicKey, a.key)
}

func open(t *testing.T) *Store {
	t.Helper()
	first := newAuthority(t, "Installation", nil)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	c := sign(t, &x509.Certificate{DNSNames: []string{"localhost"}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}, first.Certificate, &key.PublicKey, first.key)
	return Open(Folder(filepath.Join(t.TempDir(), "users.json")), tls.Certificate{Certificate: [][]byte{c.Raw}, PrivateKey: key, Leaf: c})
}

func ask(t *testing.T, s *Store, names ...string) {
	t.Helper()
	if err := s.Ask(names); err != nil {
		t.Fatal(err)
	}
}

func TestNames(t *testing.T) {
	for typed, want := range map[string]string{
		"faraman.example.org":                      "faraman.example.org",
		" Faraman.example.org,192.0.2.5;faraman\n": "faraman.example.org 192.0.2.5 faraman",
		"2001:DB8::5 *.example.org *.example.org":  "2001:db8::5 *.example.org",
		"":                            "",
		"https://faraman.example.org": "",
		"faraman.example.org:8443":    "",
		"192.0.2":                     "",
		"faraman_1.example.org":       "",
		"é.example.org":               "",
		"a.*.example.org":             "",
		strings.Repeat("a.", 130):     "",
	} {
		got, err := Names(typed)
		if strings.Join(got, " ") != want || (err != nil) != (want == "") {
			t.Errorf("%q: %q, %v", typed, got, err)
		}
	}
	many := ""
	for i := range 21 {
		many += " a" + string(rune('a'+i))
	}
	if _, err := Names(many); !errors.Is(err, BadNames) {
		t.Error("21 names were accepted")
	}
}

func TestTheRequestHoldsNoKey(t *testing.T) {
	s := open(t)
	if r, err := s.Request(); r != nil || err != nil {
		t.Fatal(r, err)
	}
	ask(t, s, "faraman.example.org", "192.0.2.5")
	r, err := s.Request()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(r.PEM, []byte("PRIVATE")) || !slices.Equal(r.Names, []string{"faraman.example.org", "192.0.2.5"}) {
		t.Errorf("%s for %v", r.PEM, r.Names)
	}
	block, rest := pem.Decode(r.PEM)
	asked, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil || len(rest) > 0 {
		t.Fatal(err, rest)
	}
	var use, web bool
	for _, e := range asked.Extensions {
		use = use || e.Id.Equal(oidKeyUsage) && bytes.Equal(e.Value, []byte{3, 2, 7, 0x80})
		web = web || e.Id.Equal(oidExtendedKeyUsage)
	}
	if !use || !web || asked.SignatureAlgorithm != x509.ECDSAWithSHA256 || asked.Subject.CommonName != "faraman.example.org" {
		t.Errorf("%+v", asked)
	}
	ask(t, s, strings.Repeat("a", 60)+".example.org")
	if r, err := s.Request(); err != nil || len(r.Names) != 1 {
		t.Error("a long name", err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	for path, want := range map[string]os.FileMode{s.folder: 0o700, filepath.Join(s.folder, requestFile): 0o600} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v, %v", path, info.Mode(), err)
		}
	}
}

func TestATrialEndsByItself(t *testing.T) {
	s := open(t)
	now := time.Now()
	s.now = func() time.Time { return now }
	ca := newAuthority(t, "Company", nil)
	ask(t, s, "faraman.example.org")
	if err := s.Try(text(ca.certify(t, s, nil))); err != nil {
		t.Fatal(err)
	}
	if st := s.State(); st.Original || !st.Until.Equal(now.Add(TrialTime)) || st.Own || Signer(st.Certificate.Leaf) != "Company" {
		t.Fatalf("not on trial: %+v", st)
	}
	now = now.Add(TrialTime)
	if st := s.State(); !st.Original || !st.Until.IsZero() || !st.Lapsed {
		t.Fatalf("still on trial: %+v", st)
	}
	if err := s.Keep(); !errors.Is(err, TrialIsOver) {
		t.Fatal(err)
	}
	// Nothing was lost: the same file can be tried again.
	if err := s.Try(text(ca.certify(t, s, nil))); err != nil || s.State().Lapsed {
		t.Fatal(err)
	}
	s.Stop()
	if st := s.State(); !st.Original || st.Lapsed {
		t.Fatalf("%+v", st)
	}
	if _, err := os.Stat(filepath.Join(s.folder, currentFile)); !errors.Is(err, os.ErrNotExist) {
		t.Error("a trial wrote the certificate:", err)
	}
}

func TestAKeptCertificateStays(t *testing.T) {
	s := open(t)
	ca := newAuthority(t, "Company", nil)
	ask(t, s, "faraman.example.org")
	if err := s.Try(text(ca.certify(t, s, nil))); err != nil {
		t.Fatal(err)
	}
	if err := s.Keep(); err != nil {
		t.Fatal(err)
	}
	again := Open(s.folder, *s.original)
	for _, one := range []*Store{s, again} {
		if st := one.State(); st.Original || !st.Own || !st.Until.IsZero() || Signer(st.Certificate.Leaf) != "Company" {
			t.Fatalf("%+v", st)
		}
	}
	if r, err := s.Request(); r != nil || err != nil {
		t.Error("the request still waits", err)
	}

	// A renewal: the current one serves until the new one is kept.
	ask(t, s, "faraman.example.org", "other.example.org")
	next := newAuthority(t, "Next", nil)
	if err := s.Try(text(next.certify(t, s, func(c *x509.Certificate) { c.DNSNames = c.DNSNames[:1] }))); err != nil {
		t.Fatal(err)
	}
	if st := s.State(); !slices.Equal(st.Missing, []string{"other.example.org"}) || !st.Own {
		t.Fatalf("%+v", st)
	}
	// Another request, made in the meantime, still waits afterwards.
	ask(t, s, "third.example.org")
	if err := s.Keep(); err != nil {
		t.Fatal(err)
	}
	if r, err := s.Request(); err != nil || r == nil || r.Names[0] != "third.example.org" {
		t.Error("the other request is lost", err)
	}

	s.TryOriginal()
	if st := s.State(); !st.Original || !st.Own {
		t.Fatalf("%+v", st)
	}
	s.Stop()
	if st := s.State(); Signer(st.Certificate.Leaf) != "Next" {
		t.Fatalf("%+v", st)
	}
	s.TryOriginal()
	if err := s.Keep(); err != nil {
		t.Fatal(err)
	}
	if st := s.State(); !st.Original || st.Own {
		t.Fatalf("%+v", st)
	}
}

func TestADamagedFileLeavesTheOriginal(t *testing.T) {
	s := open(t)
	if err := os.MkdirAll(s.folder, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.folder, currentFile)
	if err := os.WriteFile(path, []byte("cut"), 0o600); err != nil {
		t.Fatal(err)
	}
	if st := s.State(); !st.Original || !st.Broken || !st.Own {
		t.Fatalf("%+v", st)
	}
	s.TryOriginal()
	if err := s.Keep(); err != nil {
		t.Fatal(err)
	}
	if st := s.State(); st.Broken || st.Own {
		t.Fatalf("%+v", st)
	}
	if err := os.WriteFile(filepath.Join(s.folder, requestFile), []byte("cut"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Request(); err == nil {
		t.Error("a damaged request was read")
	}
}

func TestWhatAnAuthorityGives(t *testing.T) {
	s := open(t)
	root := newAuthority(t, "Root", nil)
	middle := newAuthority(t, "Middle", root)
	stranger := newAuthority(t, "Stranger", nil)
	ask(t, s, "faraman.example.org")
	good := middle.certify(t, s, nil)
	changed := func(change func(*x509.Certificate)) []byte { return text(middle.certify(t, s, change)) }
	r, _ := s.Request()
	other := open(t)
	ask(t, other, "faraman.example.org")
	key, _ := rsa.GenerateKey(rand.Reader, 2048)

	for name, one := range map[string]struct {
		file []byte
		want string // names of the certificates that are sent, or the refusal
	}{
		"PEM":                 {text(good), "faraman.example.org"},
		"DER":                 {good.Raw, "faraman.example.org"},
		"with its authority":  {text(good, middle.Certificate), "faraman.example.org, Middle"},
		"in disorder":         {text(root.Certificate, middle.Certificate, good), "faraman.example.org, Middle"},
		"twice":               {text(good, good, middle.Certificate), "faraman.example.org, Middle"},
		"with comments":       {slices.Concat([]byte("Certificate:\r\n    Data:\r\n"), bytes.ReplaceAll(text(good), []byte("\n"), []byte("\r\n"))), "faraman.example.org"},
		"with a mark":         {append([]byte("\uFEFF"), text(good)...), "faraman.example.org"},
		"any use":             {changed(func(c *x509.Certificate) { c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageAny} }), "faraman.example.org"},
		"no use":              {changed(func(c *x509.Certificate) { c.ExtKeyUsage, c.KeyUsage = nil, 0 }), "faraman.example.org"},
		"nothing":             {nil, "format"},
		"text":                {[]byte("not a certificate"), "format"},
		"cut":                 {text(good)[:200], "format"},
		"cut DER":             {good.Raw[:200], "format"},
		"PKCS #7":             {pem.EncodeToMemory(&pem.Block{Type: "PKCS7", Bytes: good.Raw}), "format"},
		"too many":            {bytes.Repeat(text(good), maxChain+1), "format"},
		"a private key":       {append(text(good), r.key...), "private-key"},
		"the request":         {r.PEM, "is-request"},
		"for another request": {text(root.certify(t, other, nil)), "other-key"},
		"an authority alone":  {text(middle.Certificate), "other-key"},
		"with another key": {text(sign(t, &x509.Certificate{DNSNames: []string{"faraman.example.org"}}, middle.Certificate, &key.PublicKey, middle.key)),
			"other-key"},
		"a stranger": {text(good, middle.Certificate, stranger.Certificate), "unrelated"},
		"no name":    {changed(func(c *x509.Certificate) { c.DNSNames = nil }), "no-name"},
		"for people": {changed(func(c *x509.Certificate) { c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth} }), "use"},
		"to encipher": {changed(func(c *x509.Certificate) { c.KeyUsage = x509.KeyUsageKeyEncipherment }),
			"use"},
		"an authority of its own": {changed(func(c *x509.Certificate) { c.IsCA, c.BasicConstraintsValid = true, true }), "use"},
		"expired": {changed(func(c *x509.Certificate) {
			c.NotBefore, c.NotAfter = time.Now().Add(-48*time.Hour), time.Now().Add(-time.Hour)
		}), "expired"},
		"early": {changed(func(c *x509.Certificate) {
			c.NotBefore, c.NotAfter = time.Now().Add(time.Hour), time.Now().Add(48*time.Hour)
		}), "early"},
	} {
		err := s.Try(one.file)
		got := ""
		var refused Refusal
		switch {
		case errors.As(err, &refused):
			got = string(refused)
		case err != nil:
			got = err.Error()
		default:
			var sent []string
			for _, der := range s.State().Certificate.Certificate {
				c, _ := x509.ParseCertificate(der)
				sent = append(sent, c.Subject.CommonName)
			}
			got = strings.Join(sent, ", ")
		}
		if got != one.want {
			t.Errorf("%s: %s, want %s", name, got, one.want)
		}
		s.Stop()
	}
	if err := open(t).Try(text(good)); !errors.Is(err, NoRequest) {
		t.Error(err)
	}
}

func TestOldSignaturesAreRefused(t *testing.T) {
	// Go no longer signs with SHA-1: the certificate is only said to be so.
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ca := newAuthority(t, "Company", nil)
	c := sign(t, &x509.Certificate{DNSNames: []string{"faraman.example.org"}}, ca.Certificate, &key.PublicKey, ca.key)
	if old(c) {
		t.Error("SHA-256 is refused")
	}
	c.SignatureAlgorithm = x509.SHA1WithRSA
	if !old(c) {
		t.Error("SHA-1 is accepted")
	}
}

func TestApple(t *testing.T) {
	ca := newAuthority(t, "Company", nil)
	s := open(t)
	ask(t, s, "faraman.example.org")
	life := func(d time.Duration) func(*x509.Certificate) {
		return func(c *x509.Certificate) { c.NotBefore, c.NotAfter = time.Now(), time.Now().Add(d) }
	}
	for name, one := range map[string]struct {
		change func(*x509.Certificate)
		want   bool
	}{
		"a year":        {nil, false},
		"825 days":      {life(825 * 24 * time.Hour), false},
		"826 days":      {life(826 * 24 * time.Hour), true},
		"without a use": {func(c *x509.Certificate) { c.ExtKeyUsage = nil }, true},
	} {
		if got := RefusedByApple(ca.certify(t, s, one.change)); got != one.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A browser keeps its connections open, and resumes the sessions of those it
// has closed. Neither must pass for a try of the new certificate.
func TestBrowsersAreShownTheNewCertificate(t *testing.T) {
	s := open(t)
	now := time.Now()
	s.now = func() time.Time { return now }
	ca := newAuthority(t, "Company", nil)
	ask(t, s, "localhost")
	server := agent.Server(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/close" {
			w.Header().Set("Connection", "close")
		}
		answer := "none"
		if c := Given(r.Context()); c != nil {
			answer = Signer(c.Leaf)
		}
		_, _ = io.WriteString(w, r.Proto+" "+answer)
	}))
	server.TLSConfig, server.ConnContext = s.TLS(), Context
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.ServeTLS(s.Listen(l), "", "") }()
	defer server.Close()
	_, port, _ := net.SplitHostPort(l.Addr().String())

	pool := x509.NewCertPool()
	pool.AddCert(ca.Certificate)
	first, _ := x509.ParseCertificate(s.original.Certificate[0])
	pool.AddCert(first)
	transport := &http.Transport{ForceAttemptHTTP2: true, TLSClientConfig: &tls.Config{ServerName: "localhost", RootCAs: pool,
		ClientSessionCache: tls.NewLRUClientSessionCache(8), VerifyConnection: func(tls.ConnectionState) error { return nil }}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}
	get := func(path string) (string, *tls.ConnectionState) {
		t.Helper()
		resp, err := client.Get("https://127.0.0.1:" + port + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b), resp.TLS
	}
	want := func(path, answer string, resumed bool) {
		t.Helper()
		if got, state := get(path); got != answer || state.DidResume != resumed {
			t.Fatalf("%s: %q, resumed %v", path, got, state.DidResume)
		}
	}
	want("/", "HTTP/1.1 Installation", false)
	if err := s.Try(text(ca.certify(t, s, nil))); err != nil {
		t.Fatal(err)
	}
	want("/", "HTTP/1.1 Installation", false) // the connection of before
	want("/close", "HTTP/1.1 Installation", false)
	time.Sleep(50 * time.Millisecond) // the end of the connection reaches the client
	want("/", "HTTP/1.1 Company", false)
	want("/close", "HTTP/1.1 Company", false)
	time.Sleep(50 * time.Millisecond)
	// The certificate of before comes back, and its session with it.
	now = now.Add(TrialTime)
	want("/", "HTTP/1.1 Installation", true)
	want("/close", "HTTP/1.1 Installation", true)
	time.Sleep(50 * time.Millisecond)

	// Once the new one is kept, a session of the old one is worth nothing: the
	// browser would go on as if nothing had changed.
	if err := s.Try(text(ca.certify(t, s, nil))); err != nil {
		t.Fatal(err)
	}
	if err := s.Keep(); err != nil {
		t.Fatal(err)
	}
	want("/close", "HTTP/1.1 Company", false)
	time.Sleep(50 * time.Millisecond)
	want("/close", "HTTP/1.1 Company", true)
}

func TestForget(t *testing.T) {
	s := open(t)
	users := filepath.Join(filepath.Dir(s.folder), "users.json")
	if had, err := Forget(users); had || err != nil {
		t.Fatal(had, err)
	}
	ca := newAuthority(t, "Company", nil)
	ask(t, s, "faraman.example.org")
	if err := s.Try(text(ca.certify(t, s, nil))); err != nil {
		t.Fatal(err)
	}
	if err := s.Keep(); err != nil {
		t.Fatal(err)
	}
	if had, err := Forget(users); !had || err != nil {
		t.Fatal(had, err)
	}
	if st := s.State(); !st.Original || st.Own { // without restart
		t.Fatalf("%+v", st)
	}

	// The service owns this folder, and root runs the command: a link must not
	// lead it to a file elsewhere.
	elsewhere := t.TempDir()
	victim := filepath.Join(elsewhere, currentFile)
	if err := os.WriteFile(victim, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(s.folder); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, s.folder); err != nil {
		t.Skip("no links here:", err)
	}
	if _, err := Forget(users); err == nil {
		t.Error("the link was followed")
	}
	if _, err := os.Stat(victim); err != nil {
		t.Error("a file elsewhere was deleted:", err)
	}
}

func FuzzParse(f *testing.F) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	f.Add([]byte("-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"))
	f.Add([]byte("\x30\x82"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if chain, err := check(b, &key.PublicKey, time.Now()); err == nil {
			t.Errorf("accepted: %v", chain)
		}
	})
}
