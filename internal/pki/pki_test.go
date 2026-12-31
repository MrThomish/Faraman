package pki

import (
	"crypto/x509"
	"encoding/pem"
	"testing"
	"time"
)

// Apple devices refuse a web certificate that lasts longer than 825 days.
func TestCertificatesLastNoLongerThanTheirLifetime(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	ca, err := NewAuthority(now)
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(ca, "web", []string{"faraman.example.org"}, now)
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewClient(ca, "faraman-interface", now)
	if err != nil {
		t.Fatal(err)
	}
	for name, pair := range map[string]Pair{"server": server, "client": client} {
		block, _ := pem.Decode(pair.Cert)
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		if life := c.NotAfter.Sub(c.NotBefore) + time.Second; life != 825*24*time.Hour {
			t.Errorf("%s: %s", name, life)
		}
		if !c.NotBefore.Before(now) {
			t.Errorf("%s: a machine whose clock is a little late refuses it", name)
		}
	}
}
