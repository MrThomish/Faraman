// Package wireguard reads the peers of WireGuard on its own machine: who has a
// session, since when, and how much was exchanged.
//
// The kernel gives this only to who can also change the network, together with
// the private key. The agent does neither: it reads a socket on which
// packaging/faraman-wireguard@.service answers a few fixed questions, and none
// about a private or preshared key.
package wireguard

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/module"
)

type settings struct {
	Socket string `json:"socket"`
	// Names gives a name to a peer, by its public key: WireGuard has none.
	Names map[string]string `json:"names"`
}

// System is the machine, which tests and the demonstration imitate.
type System struct {
	// Socket reads all that a Unix socket says.
	Socket func(ctx context.Context, path string) ([]byte, error)
	Now    func() time.Time
}

type reader struct {
	System
	path  string
	names map[string]string
	kept  module.Kept
}

// New builds the module from its settings.
func New(raw json.RawMessage) (module.Module, error) {
	return NewFor(System{Socket: module.ReadSocket, Now: time.Now}, raw)
}

// NewFor builds the module for a given machine.
func NewFor(s System, raw json.RawMessage) (module.Module, error) {
	c := settings{Socket: "/run/faraman-wireguard.sock"}
	if err := module.DecodeSettings(raw, &c); err != nil {
		return nil, err
	}
	if !path.IsAbs(c.Socket) {
		return nil, errors.New("socket must be a whole path, which starts with /")
	}
	// The messages quote nothing: a private key put here by mistake would end in
	// the log, and as a name it would be shown to everyone.
	for key, name := range c.Names {
		switch {
		case !keyPattern.MatchString(key):
			return nil, errors.New("names: each line must start with the public key of a peer, 44 characters of which the last one is =")
		case strings.TrimSpace(name) == "":
			return nil, errors.New("names: a peer has an empty name")
		case keyPattern.MatchString(strings.TrimSpace(name)):
			return nil, errors.New("names: the name of a peer cannot be a key")
		}
	}
	return &reader{System: s, path: c.Socket, names: c.Names}, nil
}

// keep is the time during which an answer of the socket serves again. Its age is
// shown, and a session that is used only changes every two minutes: that is
// Rekey-After-Time, in https://www.wireguard.com/papers/wireguard.pdf
const keep = 2 * time.Minute

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9+/]{43}=$`)

type device struct {
	name, key, port string
	read            bool
	peers, open     int
}

type peer struct {
	device, key, name string
	state             string // a key of states
	// tunnel is the address of the peer itself, networks what is behind it.
	tunnel         netip.Addr
	networks       []string
	real           string
	last           time.Time
	received, sent string
}

var (
	errCut     = errors.New("the answer stops too early")
	errUnknown = errors.New("the answer is not recognised")
)

// Read implements module.Module.
func (r *reader) Read(ctx context.Context) contract.Document {
	now := r.Now().UTC()
	doc := contract.Document{
		Title:   contract.Text{"en": "VPN (WireGuard)", "fr": "VPN (WireGuard)"},
		Service: contract.Service{Name: "WireGuard"},
		ReadAt:  now,
		Status:  contract.StatusOK,
	}
	say := func(status contract.Status, en, fr string) {
		doc.Status = status
		doc.Messages = append(doc.Messages, contract.Text{"en": en, "fr": fr})
	}
	raw, at, err := r.kept.Ask(now, keep, func() ([]byte, error) { return r.Socket(ctx, r.path) })
	if err != nil {
		en, fr := module.SocketError("WireGuard", r.path, err)
		say(contract.StatusUnavailable, en, fr)
		return doc
	}
	devices, peers, err := r.parse(string(raw), at)
	if err != nil {
		r.kept.Doubt()
	}
	switch {
	case errors.Is(err, errCut):
		say(contract.StatusUnavailable, "WireGuard cannot be read: the program wg failed, or is not installed. The log of the services faraman-wireguard@ of this machine says why.",
			"WireGuard ne peut pas être lu : le programme wg a échoué, ou n’est pas installé. Le journal des services faraman-wireguard@ de cette machine dit pourquoi.")
		return doc
	case err != nil:
		say(contract.StatusUnsupported, "The answer of the program wg is not recognised.", "La réponse du programme wg n’est pas reconnue.")
		return doc
	case len(devices) == 0:
		// An empty table would say that nobody has an access.
		r.kept.Doubt()
		say(contract.StatusUnavailable, "WireGuard has no interface on this machine: it is stopped, or it runs in a container or outside the kernel.",
			"WireGuard n’a pas d’interface sur cette machine : il est arrêté, ou il fonctionne dans un conteneur ou hors du noyau.")
		return doc
	}
	var closed []string
	for _, d := range devices {
		if !d.read {
			closed = append(closed, d.name)
		}
	}
	if len(closed) > 0 {
		r.kept.Doubt()
		say(contract.StatusPartial, "These interfaces of WireGuard cannot be read: "+strings.Join(closed, ", ")+".",
			"Ces interfaces de WireGuard ne peuvent pas être lues : "+strings.Join(closed, ", ")+".")
	}
	doc.DataAt = &at
	doc.Views = []contract.View{peersView(peers, len(devices) > 1), devicesView(devices)}
	return doc
}

// sections are the questions of packaging/faraman-wireguard@.service, each one
// announced by its name between brackets.
var sections = []string{"version", "interfaces", "public-key", "listen-port", "endpoints", "allowed-ips", "latest-handshakes", "transfer", "end"}

// split gives the lines of each section, as lists of cells.
func split(raw string) (map[string][][]string, error) {
	found := map[string][][]string{}
	next := 0
	for line := range strings.Lines(strings.ToValidUTF8(raw, "\uFFFD")) {
		if !strings.HasSuffix(line, "\n") {
			return nil, errCut
		}
		cells := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		last := len(cells) - 1
		if next < len(sections) && cells[last] == "["+sections[next]+"]" {
			// Before 2021 ended, wg left the name of an interface without peer at
			// the end of its answer about endpoints, without ending the line.
			if last > 0 && (next == 0 || sections[next-1] != "endpoints") {
				return nil, errUnknown
			}
			next++
			continue
		}
		if next == 0 {
			return nil, errUnknown
		}
		found[sections[next-1]] = append(found[sections[next-1]], cells)
	}
	if next < len(sections) {
		return nil, errCut
	}
	return found, nil
}

// id is a peer of an interface: two interfaces can have the same one.
type id struct{ device, key string }

func (r *reader) parse(raw string, now time.Time) ([]*device, []*peer, error) {
	found, err := split(raw)
	if err != nil {
		return nil, nil, err
	}
	if v := found["version"]; len(v) != 1 || !strings.HasPrefix(v[0][0], "wireguard-tools v") || len(found["end"]) > 0 {
		return nil, nil, errUnknown
	}
	bad := false
	devices := []*device{}
	byName := map[string]*device{}
	for _, cells := range found["interfaces"] {
		for _, name := range strings.Fields(cells[0]) {
			if byName[name] == nil {
				byName[name] = &device{name: name}
				devices = append(devices, byName[name])
			}
		}
		bad = bad || len(cells) != 1
	}
	each := func(section string, width int, use func(d *device, cells []string)) {
		for _, cells := range found[section] {
			if len(cells) != width {
				bad = true
			} else if d := byName[cells[0]]; d != nil { // not one created in the meantime
				use(d, cells)
			}
		}
	}
	each("public-key", 2, func(d *device, cells []string) {
		d.read = true
		if d.key = cells[1]; d.key == none {
			d.key = ""
		} else if !keyPattern.MatchString(d.key) {
			bad = true
		}
	})
	number := func(s string) uint64 {
		n, err := strconv.ParseUint(s, 10, 64)
		bad = bad || err != nil
		return n
	}
	each("listen-port", 2, func(d *device, cells []string) {
		if number(cells[1]) > 0 { // 0 when it has none
			d.port = cells[1]
		}
	})

	peers := []*peer{}
	byID := map[id]*peer{}
	each("allowed-ips", 3, func(d *device, cells []string) {
		p := &peer{device: d.name, key: cells[1], name: r.names[cells[1]]}
		if !keyPattern.MatchString(p.key) || !p.allow(cells[2]) {
			bad = true
			return
		}
		peers, byID[id{d.name, p.key}] = append(peers, p), p
		d.peers++
	})
	of := func(use func(d *device, p *peer, cells []string)) func(*device, []string) {
		return func(d *device, cells []string) {
			if p := byID[id{d.name, cells[1]}]; p != nil {
				use(d, p, cells)
			}
		}
	}
	each("latest-handshakes", 3, of(func(d *device, p *peer, cells []string) {
		p.handshake(number(cells[2]), now)
		if p.state == "open" {
			d.open++
		}
	}))
	each("transfer", 4, of(func(_ *device, p *peer, cells []string) {
		number(cells[2])
		number(cells[3])
		p.received, p.sent = cells[2], cells[3]
	}))
	// The versions of wg up to 2021 name each interface once, before its first
	// peer, and the later ones before each peer.
	current := ""
	for _, cells := range found["endpoints"] {
		if len(cells) < 2 {
			return nil, nil, errUnknown
		}
		key, address := cells[len(cells)-2], cells[len(cells)-1]
		if before := cells[:len(cells)-2]; len(before) > 0 {
			current = before[len(before)-1]
		}
		if address == none {
			continue
		}
		at, err := netip.ParseAddrPort(address)
		if err != nil || !keyPattern.MatchString(key) {
			return nil, nil, errUnknown
		}
		if p := byID[id{current, key}]; p != nil {
			p.real = at.Addr().Unmap().WithZone("").String()
		}
	}
	if bad {
		return nil, nil, errUnknown
	}
	slices.SortFunc(devices, func(a, b *device) int { return strings.Compare(a.name, b.name) })
	slices.SortFunc(peers, func(a, b *peer) int {
		if n := strings.Compare(a.device, b.device); n != 0 {
			return n
		}
		if n := a.tunnel.Compare(b.tunnel); n != 0 {
			return n
		}
		return strings.Compare(a.key, b.key)
	})
	return devices, peers, nil
}

// none is what wg writes for something that is not set.
const none = "(none)"

// allow sorts the addresses that the peer can use: its own, then the others.
func (p *peer) allow(list string) bool {
	if list == none {
		return true
	}
	for _, one := range strings.Split(list, " ") {
		n, err := netip.ParsePrefix(one)
		if err != nil {
			return false
		}
		switch {
		case !n.IsSingleIP():
			p.networks = append(p.networks, n.String())
		case !p.tunnel.IsValid():
			p.tunnel = n.Addr()
		case p.tunnel.Is6() && n.Addr().Is4():
			p.networks = append(p.networks, p.tunnel.String())
			p.tunnel = n.Addr()
		default:
			p.networks = append(p.networks, n.Addr().String())
		}
	}
	return true
}

// session is the time after which a key is no longer used without a new
// handshake: Reject-After-Time, in https://www.wireguard.com/papers/wireguard.pdf
const session = 180 * time.Second

// ahead is what a handshake can be ahead of now, which is taken before asking.
const ahead = 10 * time.Second

func (p *peer) handshake(at uint64, now time.Time) {
	switch {
	case at == 0:
		p.state = "never"
		return
	case at > 1<<35: // later than what a date can say
		return
	}
	p.last = time.Unix(int64(at), 0).UTC() // #nosec G115 -- checked above
	switch age := now.Sub(p.last); {
	case age < -ahead:
		// The clock of the machine went back since: nobody can tell.
	case age <= session:
		p.state = "open"
	default:
		p.state = "closed"
	}
}
