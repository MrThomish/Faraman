package proxmox

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/limit"
	"github.com/MrThomish/faraman/internal/module"
	"github.com/MrThomish/faraman/internal/pki"
)

// An answer is refused past these sizes, which hold several thousand machines.
// small is for one machine, and maxReading for all the answers of one reading.
const (
	maxAnswer  = 8 << 20
	small      = 256 << 10
	maxReading = 32 << 20
	maxObjects = 20_000
	maxValues  = 500_000
)

// tokenPattern is what "pveum user token add" gives: USER@REALM!NAME=SECRET.
var tokenPattern = regexp.MustCompile(`^[^\s:/@!=]+@[A-Za-z][A-Za-z0-9.\-_]+![A-Za-z][A-Za-z0-9.\-_]+=[0-9a-fA-F-]{36}$`)

// ValidToken tells whether a text looks like a token, without using it.
func ValidToken(text string) bool { return tokenPattern.MatchString(text) }

// problem is an error with a text for the reader. The answers of Proxmox are
// never quoted in it.
type problem struct {
	status contract.Status
	text   contract.Text
}

func (p *problem) Error() string { return p.text["en"] }

func unavailable(en, fr string) *problem {
	return &problem{contract.StatusUnavailable, contract.Text{"en": en, "fr": fr}}
}

func unsupported(en, fr string) *problem {
	return &problem{contract.StatusUnsupported, contract.Text{"en": en, "fr": fr}}
}

var errAnswer = unsupported(
	"Proxmox VE sent an answer that Faraman does not recognise.",
	"Proxmox VE a envoyé une réponse que Faraman ne reconnaît pas.")

// client sends GET requests to the API, and nothing else.
type client struct {
	base, caFile, tokenFile string
}

// session holds what one reading needs. The token and the authority are read
// again each time, so that they can be replaced without a restart.
type session struct {
	base, token string
	http        *http.Client
	read        atomic.Int64 // bytes received
}

func (c *client) open() (*session, error) {
	token, err := readToken(c.tokenFile)
	if err != nil {
		return nil, err
	}
	conf := &tls.Config{MinVersion: tls.VersionTLS12}
	if c.caFile != "" {
		raw, err := os.ReadFile(c.caFile) // #nosec G304 -- path set by the administrator
		if err != nil {
			return nil, &problem{contract.StatusUnavailable, module.FileError(c.caFile, err)}
		}
		if conf.RootCAs, err = pki.Pool(raw); err != nil {
			return nil, unavailable(
				fmt.Sprintf("The file %s holds no certificate.", c.caFile),
				fmt.Sprintf("Le fichier %s ne contient aucun certificat.", c.caFile))
		}
	}
	return &session{base: c.base, token: token, http: &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: conf, TLSHandshakeTimeout: 3 * time.Second,
			DialContext:     (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
			MaxConnsPerHost: parallel, MaxIdleConnsPerHost: parallel,
		},
		// The API never redirects, and the token must not go elsewhere.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (s *session) close() { s.http.CloseIdleConnections() }

func readToken(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", &problem{contract.StatusUnavailable, module.FileError(path, err)}
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o007 != 0 {
		return "", unavailable(
			fmt.Sprintf("The file %s holds a secret and must not be accessible to everyone (chmod 640).", path),
			fmt.Sprintf("Le fichier %s contient un secret et ne doit pas être accessible à tous (chmod 640).", path))
	}
	raw, err := os.ReadFile(path) // #nosec G304 -- path set by the administrator
	if err != nil {
		return "", &problem{contract.StatusUnavailable, module.FileError(path, err)}
	}
	token := strings.TrimSpace(string(raw))
	if !ValidToken(token) {
		return "", unavailable(
			fmt.Sprintf("The file %s does not hold a token written USER@REALM!NAME=SECRET.", path),
			fmt.Sprintf("Le fichier %s ne contient pas un jeton de la forme UTILISATEUR@ROYAUME!NOM=SECRET.", path))
	}
	return token, nil
}

// get reads one path of the API into a value, from an answer of a limited size.
func (s *session) get(ctx context.Context, path string, most int64, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+"/api2/json"+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "PVEAPIToken="+s.token)
	resp, err := s.http.Do(req)
	if err != nil {
		return explain(err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return unavailable(
			"Proxmox VE refuses the token. It may be wrong, expired or deleted, or its user may be disabled.",
			"Proxmox VE refuse le jeton. Il est peut-être faux, expiré ou supprimé, ou son utilisateur est désactivé.")
	case http.StatusForbidden:
		return unavailable(
			"The token is not allowed to read this part of Proxmox VE.",
			"Le jeton n’a pas le droit de lire cette partie de Proxmox VE.")
	default:
		return unavailable(
			fmt.Sprintf("Proxmox VE answers with error %d.", resp.StatusCode),
			fmt.Sprintf("Proxmox VE répond par l’erreur %d.", resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, most+1))
	if err != nil {
		return explain(err)
	}
	if int64(len(body)) > most || s.read.Add(int64(len(body))) > maxReading || !limit.JSON(body, maxObjects, maxValues) {
		return unsupported(
			"The answer of Proxmox VE is too large for Faraman.",
			"La réponse de Proxmox VE est trop grande pour Faraman.")
	}
	var answer struct {
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(body, &answer) != nil ||
		len(answer.Data) == 0 || string(answer.Data) == "null" || json.Unmarshal(answer.Data, into) != nil {
		return errAnswer
	}
	return nil
}

func explain(err error) error {
	var (
		verify *tls.CertificateVerificationError
		name   x509.HostnameError
		record tls.RecordHeaderError
		op     *net.OpError
		slow   net.Error
	)
	switch {
	case errors.As(err, &name):
		return unavailable(
			"The certificate of Proxmox VE is not valid for the address set in url.",
			"Le certificat de Proxmox VE n’est pas valable pour l’adresse indiquée dans url.")
	case errors.As(err, &verify), errors.As(err, &record):
		return unavailable(
			"The certificate of Proxmox VE is not trusted. It may have expired, or its authority may have changed: check ca_file.",
			"Le certificat de Proxmox VE n’est pas reconnu. Il a peut-être expiré, ou son autorité a changé : vérifiez ca_file.")
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &slow) && slow.Timeout():
		return unavailable(
			"Proxmox VE does not answer in time. The machine may be off, or a firewall may block the link.",
			"Proxmox VE ne répond pas à temps. La machine est peut-être éteinte, ou un pare-feu bloque la liaison.")
	case errors.As(err, &op) && op.Op == "dial" && strings.Contains(err.Error(), "refused"):
		return unavailable(
			"The machine answers, but the web service of Proxmox VE (pveproxy) is not running.",
			"La machine répond, mais le service web de Proxmox VE (pveproxy) ne fonctionne pas.")
	}
	return unavailable(
		"Proxmox VE cannot be reached. Check the network and the address of the machine.",
		"Proxmox VE est introuvable. Vérifiez le réseau et l’adresse de la machine.")
}
