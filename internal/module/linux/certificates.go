package linux

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MrThomish/faraman/internal/module"
)

type certificate struct {
	place, name string
	from, until time.Time
}

// asked is a certificate that a service gave.
type asked struct {
	certificate
	at time.Time
}

const askEvery = 10 * time.Minute

// dialTime leaves the module enough time to answer when an address does not.
const dialTime = 2 * time.Second

func (r *reader) readCertificates(ctx context.Context, missing func(en, fr string)) []certificate {
	var list []certificate
	var addresses []string
	for _, one := range r.certificates {
		if !strings.HasPrefix(one, "/") {
			addresses = append(addresses, one)
			continue
		}
		paths := []string{one}
		if strings.ContainsAny(one, `*?[\`) {
			paths = nil
			for _, p := range r.glob(one) {
				inside, err := filepath.Rel(r.Root, p)
				if err == nil {
					paths = append(paths, "/"+filepath.ToSlash(inside))
				}
			}
			if len(paths) == 0 {
				missing(fmt.Sprintf("No certificate is found at %s, or the agent is not allowed to see it.", one),
					fmt.Sprintf("Aucun certificat n’est trouvé à %s, ou l’agent n’a pas le droit de le voir.", one))
			}
		}
		for _, p := range paths {
			c, err := r.certificateFile(p)
			switch {
			case errors.Is(err, errNoCertificate):
				missing(fmt.Sprintf("The file %s does not hold a certificate that can be read.", p),
					fmt.Sprintf("Le fichier %s ne contient pas de certificat lisible.", p))
			case err != nil:
				why := module.FileError(p, err)
				missing(why["en"], why["fr"])
			}
			list = append(list, c)
		}
	}
	served := make([]certificate, len(addresses))
	errs := make([]error, len(addresses))
	var wg sync.WaitGroup
	for i, a := range addresses {
		// Some services write a line in their log each time they are asked.
		if c, ok := r.served.Load(a); ok && r.Now().Sub(c.(asked).at).Abs() < askEvery {
			served[i] = c.(asked).certificate
			continue
		}
		wg.Go(func() {
			if served[i], errs[i] = servedCertificate(ctx, a); errs[i] == nil {
				r.served.Store(a, asked{served[i], r.Now()})
			}
		})
	}
	wg.Wait()
	for i, a := range addresses {
		if errs[i] != nil {
			missing(fmt.Sprintf("%s does not give its certificate: nothing answers there, or not with TLS.", a),
				fmt.Sprintf("%s ne donne pas son certificat : rien n’y répond, ou pas en TLS.", a))
		}
	}
	list = append(list, served...)
	// The first to expire comes first, after those that are not known.
	slices.SortStableFunc(list, func(a, b certificate) int { return cmp.Or(a.until.Compare(b.until), strings.Compare(a.place, b.place)) })
	return list
}

var errNoCertificate = errors.New("no certificate")

// certificateFile reads the first certificate of a file, which is that of the
// service when others follow it. A private key in the same file is skipped.
func (r *reader) certificateFile(path string) (certificate, error) {
	c := certificate{place: path}
	raw, err := r.readFile(path)
	if err != nil {
		return c, err
	}
	for {
		var block *pem.Block
		if block, raw = pem.Decode(raw); block == nil {
			return c, errNoCertificate
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		found, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return c, errNoCertificate
		}
		c.fill(found)
		return c, nil
	}
}

// servedCertificate asks a service for the certificate it uses now, which can
// be older than the file when the service was not restarted.
func servedCertificate(ctx context.Context, address string) (certificate, error) {
	c := certificate{place: address}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return c, err
	}
	ctx, cancel := context.WithTimeout(ctx, dialTime)
	defer cancel()
	// Nothing is sent after the certificate is received, and an expired one
	// must be shown too: it is read, not trusted.
	d := tls.Dialer{Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}} // #nosec G402
	conn, err := d.DialContext(ctx, "tcp", address)
	if err != nil {
		return c, err
	}
	defer conn.Close()
	t, ok := conn.(*tls.Conn)
	if !ok || len(t.ConnectionState().PeerCertificates) == 0 {
		return c, errNoCertificate
	}
	c.fill(t.ConnectionState().PeerCertificates[0])
	return c, nil
}

func (c *certificate) fill(found *x509.Certificate) {
	names := slices.Clone(found.DNSNames)
	for _, ip := range found.IPAddresses {
		names = append(names, ip.String())
	}
	if cn := found.Subject.CommonName; cn != "" && !slices.Contains(names, cn) {
		names = slices.Insert(names, 0, cn)
	}
	const shown = 5
	if len(names) > shown {
		names = append(names[:shown], "…")
	}
	c.name = strings.ToValidUTF8(strings.Join(names, ", "), "\uFFFD")
	c.from, c.until = found.NotBefore, found.NotAfter
}

// state is a key of certificateStates. A certificate that is renewed on time
// is never "soon": tools such as certbot replace it when a third of its life
// remains, and here it must be under a quarter, and under 30 days.
func (c *certificate) state(now time.Time) string {
	left := c.until.Sub(now)
	switch {
	case c.until.IsZero():
		return "unread"
	case left <= 0:
		return "expired"
	case now.Before(c.from):
		return "early"
	case left < min(30*24*time.Hour, c.until.Sub(c.from)/4):
		return "soon"
	}
	return "valid"
}
