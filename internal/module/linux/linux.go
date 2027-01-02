// Package linux reads the state of the Linux machine on which the agent runs:
// updates that wait, restart needed, services that failed, space on the disks,
// certificates about to expire and, when asked, the last check of AIDE.
//
// It reads files, and runs three programs of the system that answer questions
// without changing anything: systemctl show, the simulation of apt-get or the
// queries of dnf, and rpm. The report of AIDE is not open to the agent: a socket
// of systemd gives its numbers.
package linux

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/module"
)

type settings struct {
	// Certificates are files, patterns of files, or addresses to ask.
	Certificates []string `json:"certificates"`
	// AIDESocket gives the result of the daily check of AIDE, see
	// packaging/faraman-aide.socket. Without it, nothing is said about AIDE.
	AIDESocket string `json:"aide_socket"`
}

// System is the machine, which tests and the demonstration imitate.
type System struct {
	// Root replaces / in the paths of files.
	Root string
	// Run asks a program of the system, and also gives what it complains about.
	Run func(ctx context.Context, name string, args ...string) (out, said []byte, code int, err error)
	// Socket reads all that a Unix socket says.
	Socket func(ctx context.Context, path string) ([]byte, error)
	// Name is that of the machine, and Kernel the version that runs.
	Name, Kernel func() string
	// Space measures the file system of a folder, given by its path on the
	// machine.
	Space func(path string) (Space, error)
	Now   func() time.Time
	// Uptime is the time since the kernel started, sleep included. It does not
	// depend on the clock.
	Uptime func() (time.Duration, error)
}

// Space is what statfs says, in bytes.
type Space struct {
	Size, Free uint64
	// Available is the part of Free that is not kept for root.
	Available uint64
	// Inodes are the files that the file system can hold, and FreeInodes those
	// that it can still receive.
	Inodes, FreeInodes uint64
	// Device is written as in mountinfo.
	Device string
	Folder bool
}

type reader struct {
	System
	certificates []string
	updates      updates
	served       sync.Map // of asked, by address
	aide         string   // socket, or nothing
	report       module.Kept
}

// New builds the module from its settings.
func New(raw json.RawMessage) (module.Module, error) {
	return NewFor(System{Root: "/", Run: module.CommandErrors, Socket: module.ReadSocket, Name: hostname, Kernel: kernel, Space: space, Now: time.Now, Uptime: uptime}, raw)
}

// NewFor builds the module for a given machine.
func NewFor(s System, raw json.RawMessage) (module.Module, error) {
	c := settings{Certificates: []string{"/etc/faraman/*.crt"}}
	if err := module.DecodeSettings(raw, &c); err != nil {
		return nil, err
	}
	for _, one := range c.Certificates {
		if err := ValidCertificate(one); err != nil {
			return nil, fmt.Errorf("certificates: %w", err)
		}
	}
	if c.AIDESocket != "" && !strings.HasPrefix(c.AIDESocket, "/") {
		return nil, fmt.Errorf("aide_socket: %q must start with /, as in /run/faraman-aide.sock", c.AIDESocket)
	}
	return &reader{System: s, certificates: c.Certificates, aide: c.AIDESocket, updates: updates{patience: countPatience}}, nil
}

// ValidCertificate checks an element of the setting "certificates".
func ValidCertificate(one string) error {
	if strings.HasPrefix(one, "/") {
		if _, err := filepath.Match(one, ""); err != nil {
			return fmt.Errorf("%q is not a correct pattern", one)
		}
		return nil
	}
	if host, port, err := net.SplitHostPort(one); err != nil || host == "" || port == "" {
		return fmt.Errorf("%q is neither a file, whose path starts with /, nor an address such as 127.0.0.1:443", one)
	}
	return nil
}

func hostname() string {
	name, _ := os.Hostname()
	return name
}

// path is the place of a file of the machine.
func (r *reader) path(p string) string { return filepath.Join(r.Root, filepath.FromSlash(p)) }

// Read implements module.Module.
func (r *reader) Read(ctx context.Context) contract.Document {
	now := r.Now().UTC()
	doc := contract.Document{
		Title:   contract.Text{"en": "Linux machine", "fr": "Machine Linux"},
		Service: contract.Service{Name: "Linux"},
		ReadAt:  now,
		Status:  contract.StatusOK,
	}
	// missing says what could not be read. The rest stays right.
	missing := func(en, fr string) {
		doc.Status = contract.StatusPartial
		doc.Messages = append(doc.Messages, contract.Text{"en": en, "fr": fr})
	}
	// An address that does not answer takes its time while the updates are
	// counted, not after.
	served := r.askCertificates(ctx)
	m := machine{name: r.Name(), kernel: r.Kernel(), cards: r.cards()}
	release, err := r.release()
	if err != nil {
		missing("The file /etc/os-release, which names the system, cannot be read.",
			"Le fichier /etc/os-release, qui nomme le système, ne peut pas être lu.")
	}
	m.system = release["PRETTY_NAME"]
	if release["NAME"] != "" {
		doc.Service.Name, doc.Service.Version = release["NAME"], release["VERSION"]
	}
	if err := r.systemd(ctx, &m); err != nil {
		missing("systemd does not answer the agent, so the services that failed are not known. The service of the agent must be allowed to ask it: see “Linux machines” in the installation guide.",
			"systemd ne répond pas à l’agent, donc les services en échec ne sont pas connus. Le service de l’agent doit avoir le droit de l’interroger : voir « Linux machines » dans le guide d’installation.")
	}
	m.restart = r.restart(m.kernel)
	waiting := r.waiting(ctx, release, missing)
	disks, noHome, err := r.disks()
	if err != nil {
		missing("The list of the disks cannot be read.", "La liste des disques ne peut pas être lue.")
	}
	var closed, broken []string
	for _, d := range disks {
		switch {
		case d.broken:
			broken = append(broken, d.mount)
		case d.closed && !d.starts():
			closed = append(closed, d.mount)
		}
	}
	if len(broken) > 0 {
		en, fr := module.Some(broken, 20)
		missing(fmt.Sprintf("The system does not give the space of %s. The disk may be broken or no longer there.", en),
			fmt.Sprintf("Le système ne donne pas l’espace de %s. Le disque est peut-être en panne ou absent.", fr))
	}
	if len(closed) > 0 {
		en, fr := module.Some(closed, 20)
		missing(fmt.Sprintf("The agent is not allowed to reach %s, so the space there is not known.", en),
			fmt.Sprintf("L’agent n’a pas le droit d’accéder à %s, donc l’espace y est inconnu.", fr))
	}
	if noHome {
		missing("The service of the agent hides /home, so a disk mounted there is not listed: see “Linux machines” in the installation guide.",
			"Le service de l’agent cache /home, donc un disque monté à cet endroit n’est pas listé : voir « Linux machines » dans le guide d’installation.")
	}
	certificates := r.readCertificates(served, missing)
	var aide *integrity
	if r.aide != "" {
		aide = r.integrity(ctx, now, missing)
	}

	// An empty table means "none": what is not known has no table.
	m.fullest = fullest(disks)
	doc.Views = []contract.View{machineView(&m, waiting, aide, r.aide != "", now)}
	if waiting != nil {
		doc.Views = append(doc.Views, updatesView(waiting.list))
	}
	if m.failed != nil {
		doc.Views = append(doc.Views, servicesView(m.failed))
	}
	if disks != nil {
		doc.Views = append(doc.Views, disksView(disks))
	}
	if len(r.certificates) > 0 {
		doc.Views = append(doc.Views, certificatesView(certificates, now))
	}
	if aide != nil {
		doc.Views = append(doc.Views, integrityView(aide))
	}
	return doc
}

// readFile reads a small file of the machine.
func (r *reader) readFile(path string) ([]byte, error) {
	info, err := os.Stat(r.path(path))
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return nil, errors.New("not a small file")
	}
	return os.ReadFile(r.path(path)) // #nosec G304 -- fixed, or set by the administrator
}

func (r *reader) exists(path string) (bool, error) {
	_, err := os.Stat(r.path(path))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (r *reader) glob(pattern string) []string {
	found, _ := filepath.Glob(r.path(pattern))
	return found
}
