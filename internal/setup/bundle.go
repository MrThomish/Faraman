package setup

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/pki"
)

// invitation is all that the machine of an agent needs from that of the
// interface, in one file to copy. It holds a private key.
type invitation struct {
	// Version changes if an older program could misread the file.
	Version int      `json:"faraman_agent"`
	Name    string   `json:"name"`
	Host    string   `json:"host"`
	Port    int      `json:"port"`
	Modules []string `json:"modules"`
	CA      string   `json:"ca"`
	Cert    string   `json:"cert"`
	Key     string   `json:"key"`
}

const (
	invitationVersion = 1
	invitationSuffix  = ".faraman"
	agentPort         = 9443
)

func readInvitation(path string, now time.Time) (*invitation, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- path given by the administrator
	if err != nil {
		return nil, err
	}
	i := &invitation{}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(i); err != nil || i.Version == 0 {
		return nil, fmt.Errorf("%s was not made by \"faraman setup\" on the machine of the interface", path)
	}
	if i.Version != invitationVersion {
		return nil, fmt.Errorf("%s was made by another version of Faraman: install the same one on both machines", path)
	}
	if !contract.ValidID(i.Name) || isHost(i.Host) != nil || i.Port < 1 || i.Port > 65535 || len(i.Modules) == 0 {
		return nil, fmt.Errorf("%s is damaged", path)
	}
	for _, m := range i.Modules {
		if k := kindOf(m); k == nil || !k.agent {
			return nil, fmt.Errorf("%s asks for the module %q, which this version of Faraman does not have", path, m)
		}
	}
	return i, i.checkCertificate(now)
}

func (i *invitation) checkCertificate(now time.Time) error {
	pool, err := pki.Pool([]byte(i.CA))
	if err != nil {
		return err
	}
	pair, err := tls.X509KeyPair([]byte(i.Cert), []byte(i.Key))
	if err != nil {
		return err
	}
	if _, err := pair.Leaf.Verify(x509.VerifyOptions{Roots: pool, CurrentTime: now}); err != nil {
		return errors.Join(errors.New("the certificate of this file is not valid now: is the clock of this machine right?"), err)
	}
	return nil
}
