// Package pki creates the small private certificate authority that lets the
// interface and its agents recognise each other.
//
// Agent certificates can only identify a server and the certificate of the
// interface can only identify a client. A stolen agent certificate therefore
// cannot be used to read the other agents.
package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"regexp"
	"strings"
	"time"
)

// Lifetimes of the certificates.
const (
	AuthorityLifetime = 10 * 365 * 24 * time.Hour
	LeafLifetime      = 825 * 24 * time.Hour
)

// leafLife is the period of a certificate of the interface or of an agent. It
// begins an hour early, for the machines whose clock is late, and that hour
// counts in the lifetime, like the last second (RFC 5280, section 4.1.2.5).
// Apple devices refuse a web certificate that lasts longer than 825 days, even
// when its authority is trusted (https://support.apple.com/103769).
func leafLife(now time.Time) (from, to time.Time) {
	from = now.Add(-time.Hour)
	return from, from.Add(LeafLifetime - time.Second)
}

// Pair is a certificate and its private key, in PEM.
type Pair struct{ Cert, Key []byte }

// NewAuthority creates a certificate authority.
func NewAuthority(now time.Time) (Pair, error) {
	return create(&x509.Certificate{
		Subject:   pkix.Name{CommonName: "Faraman private authority"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(AuthorityLifetime),
		IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}, nil)
}

var hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)*$`)

// ValidHost accepts a name or an IP address, without a port. A mistyped IPv4
// address looks like a name, but holds no letter.
func ValidHost(h string) bool {
	return net.ParseIP(h) != nil || len(h) <= 253 && hostName.MatchString(h) && strings.Trim(h, "0123456789.") != ""
}

// NewServer creates a certificate for an agent or for the web interface.
func NewServer(ca Pair, name string, hosts []string, now time.Time) (Pair, error) {
	if len(hosts) == 0 {
		return Pair{}, errors.New("at least one host name or address is required")
	}
	from, to := leafLife(now)
	t := &x509.Certificate{
		Subject:   pkix.Name{CommonName: name},
		NotBefore: from, NotAfter: to,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, h := range hosts {
		if !ValidHost(strings.TrimPrefix(h, "*.")) {
			return Pair{}, fmt.Errorf("%q is neither a name nor an IP address; leave out https:// and the port", h)
		}
		if ip := net.ParseIP(h); ip != nil {
			t.IPAddresses = append(t.IPAddresses, ip)
		} else {
			t.DNSNames = append(t.DNSNames, h)
		}
	}
	return create(t, &ca)
}

// NewClient creates the certificate with which the interface reads agents.
func NewClient(ca Pair, name string, now time.Time) (Pair, error) {
	from, to := leafLife(now)
	return create(&x509.Certificate{
		Subject: pkix.Name{CommonName: name}, DNSNames: []string{name},
		NotBefore: from, NotAfter: to,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}, &ca)
}

func create(t *x509.Certificate, ca *Pair) (Pair, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Pair{}, err
	}
	if t.SerialNumber, err = rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127)); err != nil {
		return Pair{}, err
	}
	parent, signer := t, any(key)
	if ca != nil {
		loaded, err := tls.X509KeyPair(ca.Cert, ca.Key)
		if err != nil {
			return Pair{}, fmt.Errorf("authority: %w", err)
		}
		parent, signer = loaded.Leaf, loaded.PrivateKey
	}
	der, err := x509.CreateCertificate(rand.Reader, t, parent, &key.PublicKey, signer)
	if err != nil {
		return Pair{}, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return Pair{}, err
	}
	return Pair{
		Cert: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		Key:  pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}),
	}, nil
}

// Load reads the three files used on one side of the link.
func Load(caFile, certFile, keyFile string) (*x509.CertPool, tls.Certificate, error) {
	ca, err := os.ReadFile(caFile) // #nosec G304 -- path given by the administrator
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	pool, err := Pool(ca)
	if err != nil {
		return nil, tls.Certificate{}, fmt.Errorf("%s: %w", caFile, err)
	}
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	return pool, cert, err
}

// Pool holds the authority as the only trusted one.
func Pool(ca []byte) (*x509.CertPool, error) {
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return nil, errors.New("no certificate found")
	}
	return pool, nil
}

// AgentTLS is the server side of the link: only the interface may connect.
func AgentTLS(pool *x509.CertPool, cert tls.Certificate, clientName string) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert},
		ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool,
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) == 0 {
				return errors.New("no client certificate")
			}
			return s.PeerCertificates[0].VerifyHostname(clientName)
		},
	}
}

// ClientTLS is the interface side of the link.
func ClientTLS(pool *x509.CertPool, cert tls.Certificate) *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: pool, Certificates: []tls.Certificate{cert}}
}
