package demo

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"path/filepath"
	"time"

	"github.com/MrThomish/faraman/internal/pki"
	"github.com/MrThomish/faraman/internal/webcert"
)

// certificate makes the original certificate of the pages.
func (d *Demo) certificate(ca pki.Pair, now time.Time) error {
	pair, err := pki.NewServer(ca, "web", []string{"localhost", "127.0.0.1", "faraman.example.org"}, now)
	if err != nil {
		return err
	}
	cert, err := tls.X509KeyPair(pair.Cert, pair.Key)
	if err != nil {
		return err
	}
	d.Certificate = webcert.Open(webcert.Folder(filepath.Join(d.dir, "users.json")), cert)
	return nil
}

// Sign implements web.Demo. It plays an authority that has another one above
// it: a new one at each call, since nothing trusts it.
func (d *Demo) Sign(request []byte) string {
	block, _ := pem.Decode(request)
	if block == nil {
		return ""
	}
	asked, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil || asked.CheckSignature() != nil {
		return ""
	}
	now := time.Now()
	template := func(name string, life time.Duration) *x509.Certificate {
		serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127)) // never fails, see crypto/rand
		return &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: name}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(life)}
	}
	authority := func(name string) (*x509.Certificate, *ecdsa.PrivateKey, error) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		t := template(name, 5*365*24*time.Hour)
		t.IsCA, t.BasicConstraintsValid, t.KeyUsage = true, true, x509.KeyUsageCertSign
		return t, key, err
	}
	sign := func(t, parent *x509.Certificate, public any, key *ecdsa.PrivateKey) (string, error) {
		der, err := x509.CreateCertificate(rand.Reader, t, parent, public, key)
		return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), err
	}
	root, rootKey, err := authority("Example Authority")
	if err != nil {
		return ""
	}
	middle, middleKey, err := authority("Example Web Authority")
	if err != nil {
		return ""
	}
	leaf := template(asked.Subject.CommonName, 365*24*time.Hour)
	leaf.DNSNames, leaf.IPAddresses = asked.DNSNames, asked.IPAddresses
	leaf.KeyUsage, leaf.ExtKeyUsage = x509.KeyUsageDigitalSignature, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	first, err := sign(leaf, middle, asked.PublicKey, middleKey)
	if err != nil {
		return ""
	}
	second, err := sign(middle, root, &middleKey.PublicKey, rootKey)
	if err != nil {
		return ""
	}
	return first + second
}
