// Package webcert keeps the certificate of the pages. An administrator can
// have one signed by an authority of their choice: the key is made here and
// never leaves this machine.
//
// A bad certificate can keep everyone out of the pages, and browsers do not
// always let people go on. So a change is first on trial: the certificate of
// before comes back by itself, unless someone who reached the pages through
// the new one keeps it.
package webcert

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// TrialTime is how long a new certificate serves before someone keeps it.
const TrialTime = 10 * time.Minute

// MaxFile is the largest file that an authority is expected to give.
const MaxFile = 32 << 10

const (
	folderName  = "certificate"
	currentFile = "web.pem"     // certificates, then the key: one file, so that it is replaced at once
	requestFile = "request.pem" // key, then the request
	maxNames    = 20
	maxChain    = 10
)

// Refusal says why something is refused. The interface translates it.
type Refusal string

const (
	BadNames    Refusal = "names"
	BadFormat   Refusal = "format"
	HoldsKey    Refusal = "private-key"
	IsRequest   Refusal = "is-request"
	NoRequest   Refusal = "no-request"
	OtherKey    Refusal = "other-key"
	TooEarly    Refusal = "early"
	Expired     Refusal = "expired"
	NoName      Refusal = "no-name"
	NotForWeb   Refusal = "use"
	Weak        Refusal = "weak"
	Unrelated   Refusal = "unrelated"
	TrialIsOver Refusal = "over"
)

func (r Refusal) Error() string { return "refused: " + string(r) }

// Folder is where the interface keeps its certificate: beside the accounts, the
// only place where it can write.
func Folder(usersFile string) string { return filepath.Join(filepath.Dir(usersFile), folderName) }

// Store holds the certificate that serves the pages.
type Store struct {
	folder   string
	original *tls.Certificate
	now      func() time.Time

	mu     sync.Mutex
	seen   fs.FileInfo      // of the file that own was read from
	own    *tls.Certificate // nil when the original one serves
	broken bool             // the file is there and cannot be used
	trial  *trial
	lapsed bool // the last trial ended without an answer
}

type trial struct {
	cert    *tls.Certificate
	file    []byte   // nil for the original one
	missing []string // names that were asked for, and that the authority left out
	until   time.Time
}

// Open reads what the interface kept in its folder. The original certificate
// is that of the configuration. It serves when there is no other one, and
// when the other one cannot be used.
func Open(folder string, original tls.Certificate) *Store {
	return &Store{folder: folder, original: &original, now: time.Now}
}

// refresh takes the file as it is now: the command line can remove it while the
// interface runs. The lock is held.
func (s *Store) refresh() {
	if s.trial != nil && !s.now().Before(s.trial.until) {
		s.trial, s.lapsed = nil, true
		slog.Warn("certificate not kept in time: the one before serves again")
	}
	path := filepath.Join(s.folder, currentFile)
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		s.own, s.seen, s.broken = nil, nil, false
		return
	}
	if err == nil && s.seen != nil && os.SameFile(info, s.seen) && info.ModTime().Equal(s.seen.ModTime()) && info.Size() == s.seen.Size() {
		return
	}
	var own *tls.Certificate
	if err == nil {
		own, err = load(path)
	}
	if err != nil && !s.broken {
		slog.Error("the certificate made in the interface cannot be used, the original one serves", "error", err)
	}
	s.own, s.seen, s.broken = own, info, err != nil
}

func load(path string) (*tls.Certificate, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- in the folder of the interface
	if err != nil {
		return nil, err
	}
	pair, err := tls.X509KeyPair(raw, raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err) // never quotes the content
	}
	return &pair, nil
}

func (s *Store) kept() *tls.Certificate {
	if s.own != nil {
		return s.own
	}
	return s.original
}

// State is what serves the pages now.
type State struct {
	Certificate *tls.Certificate
	Original    bool      // it is that of the configuration
	Until       time.Time // end of the trial, zero when there is none
	Missing     []string  // names that the authority left out of the one on trial
	Lapsed      bool      // the last trial ended without an answer
	Broken      bool      // the one made here cannot be used
	Own         bool      // the one made here is kept, even if it does not serve now
}

// State tells which certificate serves now.
func (s *Store) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	out := State{Certificate: s.kept(), Lapsed: s.lapsed, Broken: s.broken, Own: s.own != nil || s.broken}
	if s.trial != nil {
		out.Certificate, out.Until, out.Missing = s.trial.cert, s.trial.until, s.trial.missing
	}
	out.Original = out.Certificate == s.original
	return out
}

// --- serving ---------------------------------------------------------------------

// conn remembers which certificate it was given.
type conn struct {
	net.Conn
	given *tls.Certificate
}

type listener struct{ net.Listener }

func (l listener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &conn{Conn: c}, nil
}

// Listen must wrap the listener of a server that uses TLS and Context.
func (s *Store) Listen(l net.Listener) net.Listener { return listener{l} }

type connKey struct{}

// Context is the ConnContext of the server.
func Context(ctx context.Context, c net.Conn) context.Context {
	if t, ok := c.(*tls.Conn); ok {
		if one, ok := t.NetConn().(*conn); ok {
			return context.WithValue(ctx, connKey{}, one)
		}
	}
	return ctx
}

// Given returns the certificate that served when the connection of this request
// began. It can be an older one: browsers keep connections open.
func Given(ctx context.Context) *tls.Certificate {
	if c, ok := ctx.Value(connKey{}).(*conn); ok {
		return c.given // written during the handshake, before any request
	}
	return nil
}

// Serves tells whether this certificate is the one that serves now.
func (s State) Serves(cert *tls.Certificate) bool {
	return cert != nil && bytes.Equal(cert.Certificate[0], s.Certificate.Certificate[0])
}

// TLS is the configuration of the server. The certificate is chosen at each
// connection, so that a change needs no restart, which would sign everyone out.
//
// A browser that resumes a session is not shown a certificate again. It can do
// so only while the certificate of that session still serves, or else it would
// go on for days as if nothing had changed. And never during a trial, which
// would prove nothing.
func (s *Store) TLS() *tls.Config {
	tickets := &tls.Config{MinVersion: tls.VersionTLS12} // its keys encrypt the sessions, and the library renews them
	return &tls.Config{
		MinVersion: tls.VersionTLS12, NextProtos: protocols,
		GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
			now := s.State()
			if c, ok := hello.Conn.(*conn); ok {
				c.given = now.Certificate
			}
			sum := sha256.Sum256(now.Certificate.Leaf.Raw)
			mark := append([]byte("faraman certificate "), sum[:]...)
			mine := func(extra []byte) bool { return bytes.Equal(extra, mark) }
			return &tls.Config{
				MinVersion: tls.VersionTLS12, NextProtos: protocols,
				Certificates:           []tls.Certificate{*now.Certificate},
				SessionTicketsDisabled: !now.Until.IsZero(),
				WrapSession: func(c tls.ConnectionState, session *tls.SessionState) ([]byte, error) {
					if !slices.ContainsFunc(session.Extra, mine) {
						session.Extra = append(session.Extra, mark)
					}
					return tickets.EncryptTicket(c, session)
				},
				UnwrapSession: func(ticket []byte, c tls.ConnectionState) (*tls.SessionState, error) {
					session, err := tickets.DecryptTicket(ticket, c)
					if err != nil || session == nil || !slices.ContainsFunc(session.Extra, mine) {
						return nil, err // a whole handshake follows
					}
					return session, nil
				},
			}, nil
		},
	}
}

// protocols is what the server speaks, see agent.Server. HTTP/2 is left out there.
var protocols = []string{"http/1.1"}

// --- request ---------------------------------------------------------------------

var hostName = regexp.MustCompile(`^(\*\.)?([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)*[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Names reads the names and the addresses that a person typed.
func Names(typed string) ([]string, error) {
	var out []string
	for _, one := range strings.FieldsFunc(strings.ToLower(typed), func(r rune) bool { return strings.ContainsRune(", ;\t\r\n", r) }) {
		if ip := net.ParseIP(one); ip != nil {
			one = ip.String()
		} else if len(one) > 253 || !hostName.MatchString(one) || strings.Trim(one, "0123456789.") == "" {
			return nil, BadNames
		}
		if !slices.Contains(out, one) {
			out = append(out, one)
		}
	}
	if len(out) == 0 || len(out) > maxNames {
		return nil, BadNames
	}
	return out, nil
}

// NamesOf returns the names and the addresses that a certificate is valid for.
// The common name is left out, as browsers do.
func NamesOf(c *x509.Certificate) []string { return names(c.DNSNames, c.IPAddresses) }

func names(hosts []string, ips []net.IP) []string {
	out := slices.Clone(hosts)
	for _, ip := range ips {
		out = append(out, ip.String())
	}
	return out
}

// Signer is the name of the authority that signed a certificate.
func Signer(c *x509.Certificate) string {
	if c.Issuer.CommonName != "" {
		return c.Issuer.CommonName
	}
	return c.Issuer.String()
}

// Fingerprint is written as browsers and openssl do.
func Fingerprint(c *x509.Certificate) string {
	return strings.ReplaceAll(fmt.Sprintf("% X", sha256.Sum256(c.Raw)), " ", ":")
}

// Request is a key that waits for its certificate.
type Request struct {
	PEM   []byte // the signing request, without the key
	Names []string
	Made  time.Time
	key   []byte // PEM
	about *ecdsa.PublicKey
}

// oidExtendedKeyUsage and the others are in RFC 5280, section 4.2.1.
var (
	oidKeyUsage         = asn1.ObjectIdentifier{2, 5, 29, 15}
	oidExtendedKeyUsage = asn1.ObjectIdentifier{2, 5, 29, 37}
	oidServerAuth       = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 3, 1}
)

// Ask makes a new key and its signing request. It replaces the one that waits.
func (s *Store) Ask(names []string) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	t := &x509.CertificateRequest{}
	for _, n := range names {
		if ip := net.ParseIP(n); ip != nil {
			t.IPAddresses = append(t.IPAddresses, ip)
		} else {
			t.DNSNames = append(t.DNSNames, n)
		}
	}
	// Only a label: browsers read the names above. It holds 64 characters at most.
	if t.Subject.CommonName = names[0]; len(t.Subject.CommonName) > 64 {
		t.Subject.CommonName = "Faraman"
	}
	// Some authorities copy what the request asks for: say what it is for.
	use, err := asn1.Marshal(asn1.BitString{Bytes: []byte{0x80}, BitLength: 1}) // digitalSignature
	if err != nil {
		return err
	}
	web, err := asn1.Marshal([]asn1.ObjectIdentifier{oidServerAuth})
	if err != nil {
		return err
	}
	t.ExtraExtensions = []pkix.Extension{{Id: oidKeyUsage, Critical: true, Value: use}, {Id: oidExtendedKeyUsage, Value: web}}
	der, err := x509.CreateCertificateRequest(rand.Reader, t, key)
	if err != nil {
		return err
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(requestFile, slices.Concat(
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der})))
}

// Request returns the request that waits, or nil.
func (s *Store) Request() (*Request, error) {
	path := filepath.Join(s.folder, requestFile)
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path) // #nosec G304 -- in the folder of the interface
	if err != nil {
		return nil, err
	}
	key, rest := pem.Decode(raw)
	csr, _ := pem.Decode(rest)
	if key == nil || csr == nil {
		return nil, fmt.Errorf("%s is damaged", path)
	}
	parsed, err := x509.ParseCertificateRequest(csr.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	about, ok := parsed.PublicKey.(*ecdsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("%s was not made by Faraman", path)
	}
	return &Request{PEM: pem.EncodeToMemory(csr), Names: names(parsed.DNSNames, parsed.IPAddresses), Made: info.ModTime(),
		key: pem.EncodeToMemory(key), about: about}, nil
}

// --- change ------------------------------------------------------------------------

// Try serves the certificate that an authority signed, for a short time.
func (s *Store) Try(signed []byte) error {
	request, err := s.Request()
	if err != nil {
		return err
	}
	if request == nil {
		return NoRequest
	}
	chain, err := check(signed, request.about, s.now())
	if err != nil {
		return err
	}
	var file []byte
	for _, c := range chain {
		file = append(file, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})...)
	}
	file = append(file, request.key...)
	pair, err := tls.X509KeyPair(file, file)
	if err != nil {
		return err
	}
	t := &trial{cert: &pair, file: file}
	has := NamesOf(chain[0])
	for _, n := range request.Names {
		if !slices.Contains(has, n) && chain[0].VerifyHostname(n) != nil {
			t.missing = append(t.missing, n)
		}
	}
	s.start(t)
	return nil
}

// TryOriginal serves the certificate of the configuration, for a short time.
func (s *Store) TryOriginal() { s.start(&trial{cert: s.original}) }

func (s *Store) start(t *trial) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t.until = s.now().Add(TrialTime)
	s.trial, s.lapsed = t, false
}

// Stop ends a trial: the certificate of before serves again. It tells whether
// a trial was going on.
func (s *Store) Stop() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	was := s.trial != nil
	s.trial, s.lapsed = nil, false
	return was
}

// Keep makes the certificate on trial the one that serves from now on.
func (s *Store) Keep() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	if s.trial == nil {
		return TrialIsOver
	}
	if s.trial.file == nil {
		if err := os.Remove(filepath.Join(s.folder, currentFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	} else {
		if err := s.write(currentFile, s.trial.file); err != nil {
			return err
		}
		// Its request has served. One made in the meantime still waits.
		if r, err := s.Request(); err == nil && r != nil && r.about.Equal(s.trial.cert.Leaf.PublicKey) {
			if err := os.Remove(filepath.Join(s.folder, requestFile)); err != nil {
				slog.Warn("the request that served cannot be removed", "error", err)
			}
		}
	}
	s.trial, s.lapsed = nil, false
	s.refresh()
	return nil
}

// write replaces a file at once, so that a power cut cannot damage it.
func (s *Store) write(name string, data []byte) error {
	if err := os.MkdirAll(s.folder, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.folder, ".new-*") // created with mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(s.folder, name))
}

// --- command line ----------------------------------------------------------------------

// Forget removes the certificate made in the interface, for an administrator
// who cannot reach the pages. The interface sees it at the next connection. It
// tells whether there was one.
func Forget(usersFile string) (bool, error) {
	// This is run by root, in a folder that belongs to the service: a link put
	// there must not lead to a file elsewhere.
	root, err := os.OpenRoot(filepath.Dir(usersFile))
	if err != nil {
		return false, err
	}
	defer root.Close()
	err = root.Remove(folderName + "/" + currentFile)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// --- what an authority gives -------------------------------------------------------------

// check returns the certificate made for a key, then the authorities to send
// with it, in order.
func check(signed []byte, key *ecdsa.PublicKey, now time.Time) ([]*x509.Certificate, error) {
	all, err := parse(signed)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(all, func(c *x509.Certificate) bool { return key.Equal(c.PublicKey) })
	if i < 0 {
		return nil, OtherKey
	}
	leaf := all[i]
	rest := slices.DeleteFunc(all, func(c *x509.Certificate) bool { return c.Equal(leaf) })
	switch {
	case len(NamesOf(leaf)) == 0:
		return nil, NoName
	case leaf.IsCA, len(leaf.ExtKeyUsage)+len(leaf.UnknownExtKeyUsage) > 0 && !serves(leaf),
		leaf.KeyUsage != 0 && leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0:
		return nil, NotForWeb
	}
	chain := []*x509.Certificate{leaf}
	for last := leaf; ; {
		i := slices.IndexFunc(rest, func(c *x509.Certificate) bool { return last.CheckSignatureFrom(c) == nil })
		if i < 0 {
			break
		}
		last = rest[i]
		rest = slices.Delete(rest, i, i+1)
		if slices.Equal(last.RawIssuer, last.RawSubject) {
			break // the last authority: browsers must know it already, and ignore it here
		}
		chain = append(chain, last)
	}
	for _, c := range chain {
		if old(c) {
			return nil, Weak
		}
		if now.Before(c.NotBefore) {
			return nil, TooEarly
		}
		if !now.Before(c.NotAfter) {
			return nil, Expired
		}
	}
	if len(rest) > 0 {
		return nil, Unrelated
	}
	return chain, nil
}

// old tells whether a certificate is signed in a way that browsers refuse.
func old(c *x509.Certificate) bool {
	return slices.Contains([]x509.SignatureAlgorithm{x509.MD2WithRSA, x509.MD5WithRSA, x509.SHA1WithRSA, x509.DSAWithSHA1, x509.ECDSAWithSHA1}, c.SignatureAlgorithm)
}

func serves(c *x509.Certificate) bool {
	return slices.Contains(c.ExtKeyUsage, x509.ExtKeyUsageServerAuth) || slices.Contains(c.ExtKeyUsage, x509.ExtKeyUsageAny)
}

// parse reads PEM, with one or several certificates, or DER.
func parse(raw []byte) ([]*x509.Certificate, error) {
	raw = []byte(strings.TrimPrefix(string(raw), "\uFEFF"))
	var der []byte
	if !strings.Contains(string(raw), "-----BEGIN ") {
		der = raw
	}
	for block, rest := pem.Decode(raw); block != nil; block, rest = pem.Decode(rest) {
		switch {
		case strings.HasSuffix(block.Type, "PRIVATE KEY"):
			return nil, HoldsKey
		case strings.HasSuffix(block.Type, "CERTIFICATE REQUEST"):
			return nil, IsRequest
		case block.Type != "CERTIFICATE":
			return nil, BadFormat
		}
		der = append(der, block.Bytes...)
	}
	all, err := x509.ParseCertificates(der)
	if err != nil || len(all) == 0 || len(all) > maxChain {
		return nil, BadFormat
	}
	return all, nil
}

// maxLife is what the devices of Apple accept for a server:
// https://support.apple.com/103769
const maxLife = 825 * 24 * time.Hour

// RefusedByApple tells whether the devices of Apple refuse a certificate that
// other browsers accept.
func RefusedByApple(c *x509.Certificate) bool {
	return c.NotAfter.Sub(c.NotBefore) > maxLife || !serves(c)
}
