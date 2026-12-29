// Package chrony reads the state of the time server chrony on its own machine:
// whether its clock is right, the sources it follows and, if the administrator
// opens it, the list of the machines that take their time from it.
//
// It asks chronyc, the program of chrony, through the local port that only
// answers questions. The Unix socket of chrony is deliberately not used: it can
// also change the clock, and Faraman must never be able to change a service.
package chrony

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
	"net"
	"net/netip"
	"os/exec"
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
	// ClientsSocket gives the list of clients, see packaging/faraman-chrony.socket.
	// Without it, the list is not asked for.
	ClientsSocket string `json:"clients_socket"`
}

// System is the machine, which tests and the demonstration imitate.
type System struct {
	// Run asks a program of the system.
	Run func(ctx context.Context, name string, args ...string) (out []byte, code int, err error)
	// Socket reads all that a Unix socket says.
	Socket func(ctx context.Context, path string) ([]byte, error)
	Now    func() time.Time
}

type reader struct {
	System
	socket string
}

// New builds the module from its settings.
func New(raw json.RawMessage) (module.Module, error) {
	return NewFor(System{Run: module.Command, Socket: readSocket, Now: time.Now}, raw)
}

// NewFor builds the module for a given machine.
func NewFor(s System, raw json.RawMessage) (module.Module, error) {
	c := settings{}
	if err := module.DecodeSettings(raw, &c); err != nil {
		return nil, err
	}
	if c.ClientsSocket != "" && !path.IsAbs(c.ClientsSocket) {
		return nil, errors.New("clients_socket must be a whole path, which starts with /")
	}
	return &reader{System: s, socket: c.ClientsSocket}, nil
}

// clock is what "chronyc tracking" says.
type clock struct {
	state     string // a key of clockStates
	reference string
	stratum   uint64
	updated   time.Time
	// offset is what remains to be corrected, margin the largest possible error.
	offset, margin float64
}

// origin is a source of time.
type origin struct {
	id, name string
	address  string
	kind     string // a key of kinds
	state    string // a key of originStates
	stratum  uint64
	answers  int // to the last 8 requests
	last     time.Time
	// offset and margin are those of the last measure.
	offset, margin float64
}

type client struct {
	address           netip.Addr
	requests, dropped uint64
	interval          string // in seconds, or nothing
	last              time.Time
}

// Errors of chronyc, which prints them in place of an answer.
var (
	errStopped  = errors.New("chrony does not answer")
	errRefused  = errors.New("chrony refuses to answer")
	errNoLog    = errors.New("chrony keeps no list of clients")
	errUnknown  = errors.New("unknown answer of chronyc")
	errNoSource = errors.New("this source no longer exists")

	reply = regexp.MustCompile(`^5\d\d `)
)

// Read implements module.Module.
func (r *reader) Read(ctx context.Context) contract.Document {
	now := r.Now().UTC()
	doc := contract.Document{
		Title:   contract.Text{"en": "Time (chrony)", "fr": "Heure (chrony)"},
		Service: contract.Service{Name: "chrony"},
		ReadAt:  now,
		Status:  contract.StatusOK,
	}
	say := func(status contract.Status, en, fr string) {
		doc.Status = status
		doc.Messages = append(doc.Messages, contract.Text{"en": en, "fr": fr})
	}
	fail := func(err error) contract.Document {
		switch {
		case errors.Is(err, exec.ErrNotFound):
			say(contract.StatusUnavailable, "The program chronyc is not on this machine: chrony is not installed.",
				"Le programme chronyc n’est pas sur cette machine : chrony n’est pas installé.")
		case errors.Is(err, errStopped):
			say(contract.StatusUnavailable, "chrony does not answer: it is stopped, or its setting “cmdport 0” closes its local port.",
				"chrony ne répond pas : il est arrêté, ou son réglage « cmdport 0 » ferme son port local.")
		case errors.Is(err, errRefused):
			say(contract.StatusUnavailable, "chrony refuses to answer the agent: its settings “cmddeny” or “opencommands” prevent it.",
				"chrony refuse de répondre à l’agent : ses réglages « cmddeny » ou « opencommands » l’en empêchent.")
		case errors.Is(err, errUnknown):
			say(contract.StatusUnsupported, "The answer of chronyc is not recognised.", "La réponse de chronyc n’est pas reconnue.")
		default:
			say(contract.StatusUnavailable, "chronyc could not be asked.", "chronyc n’a pas pu être interrogé.")
		}
		return doc
	}
	if out, _, err := r.Run(ctx, "chronyc", "--version"); err == nil {
		if m := version.FindSubmatch(out); m != nil {
			doc.Service.Version = string(m[1])
		}
	}
	lines, err := r.ask(ctx, "tracking")
	if err != nil {
		return fail(err)
	}
	c, err := parseTracking(lines)
	if err != nil {
		return fail(err)
	}
	// The sources without an address are asked for too: their name is not found.
	if lines, err = r.ask(ctx, "sources", "-a"); err != nil {
		return fail(err)
	}
	origins, err := parseSources(lines, now)
	if err != nil {
		return fail(err)
	}
	origins = r.name(ctx, origins)
	c.follow(origins)
	doc.Views = []contract.View{clockView(c), sourcesView(origins)}
	if r.socket == "" {
		return doc
	}
	clients, err := r.clients(ctx, now)
	switch {
	case errors.Is(err, errNoLog):
		say(contract.StatusPartial, "chrony keeps no list of its clients: its setting “noclientlog” turns it off.",
			"chrony ne garde pas la liste de ses clients : son réglage « noclientlog » la désactive.")
	case errors.Is(err, errUnknown):
		say(contract.StatusPartial, "The list of the clients of chrony is not recognised, or was cut short.",
			"La liste des clients de chrony n’est pas reconnue, ou a été coupée.")
	case err != nil:
		say(contract.StatusPartial, fmt.Sprintf("The list of the clients of chrony cannot be read: %s does not answer the agent. See “chrony” in the installation guide.", r.socket),
			fmt.Sprintf("La liste des clients de chrony ne peut pas être lue : %s ne répond pas à l’agent. Voir « chrony » dans le guide d’installation.", r.socket))
	default:
		doc.Views = append(doc.Views, clientsView(clients))
	}
	return doc
}

var version = regexp.MustCompile(`^chronyc \(chrony\) version (\S+)`)

// local is the port that answers questions, open on the machine itself only.
// Without it, chronyc would try the Unix socket first.
var local = []string{"-c", "-n", "-h", "127.0.0.1,::1"}

func (r *reader) ask(ctx context.Context, question ...string) ([]string, error) {
	out, _, err := r.Run(ctx, "chronyc", append(slices.Clone(local), question...)...)
	if err != nil {
		return nil, err
	}
	return answer(out)
}

// answer splits an answer of chronyc into lines, up to its first error.
func answer(out []byte) (lines []string, err error) {
	for line := range strings.Lines(strings.ToValidUTF8(string(out), "\uFFFD")) {
		line = strings.TrimRight(line, "\r\n")
		if !reply.MatchString(line) {
			lines = append(lines, line)
			continue
		}
		switch line[:3] {
		case "501":
			return lines, errRefused
		case "503":
			return lines, errNoSource
		case "506":
			return lines, errStopped
		case "519":
			return lines, errNoLog
		}
		return lines, errUnknown
	}
	return lines, nil
}

// row reads the numbers of a line, and keeps the first error.
type row struct {
	cells []string
	err   error
}

func newRow(line string, cells int) *row {
	r := &row{cells: strings.Split(line, ",")}
	if len(r.cells) != cells {
		r.cells, r.err = make([]string, cells), errUnknown
	}
	return r
}

func (r *row) float(n int) float64 {
	f, err := strconv.ParseFloat(r.cells[n], 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		r.err = errUnknown
		return 0
	}
	return f
}

func (r *row) whole(n, base int) uint64 {
	i, err := strconv.ParseUint(r.cells[n], base, 32)
	if err != nil {
		r.err = errUnknown
	}
	return i
}

// ago gives the date of something that happened some seconds before, or none
// for the number that means "never".
func (r *row) ago(n int, now time.Time) time.Time {
	s := r.whole(n, 10)
	if s == math.MaxUint32 {
		return time.Time{}
	}
	return now.Add(-time.Duration(s) * time.Second) // #nosec G115 -- 32 bits
}

// parseTracking reads the 14 fields that chronyc(1) describes, in the same
// order: reference, its name, stratum, time of the last update, offset of the
// system clock, last offset, average offset, frequency, residual frequency,
// skew, root delay, root dispersion, update interval, leap status.
func parseTracking(lines []string) (*clock, error) {
	if len(lines) != 1 {
		return nil, errUnknown
	}
	f := newRow(lines[0], 14)
	c := &clock{reference: f.cells[1], stratum: f.whole(2, 10), offset: math.Abs(f.float(4))}
	// The formula is that of chronyc(1).
	c.margin = c.offset + f.float(11) + f.float(10)/2
	if at := f.float(3); at > 0 && at < math.MaxUint32 {
		c.updated = time.Unix(int64(at), 0).UTC()
	}
	if f.err != nil {
		return nil, f.err
	}
	switch leap := f.cells[13]; {
	case leap == "Not synchronised":
		return &clock{state: "no"}, nil // its numbers mean nothing
	case leap != "Normal" && leap != "Insert second" && leap != "Delete second":
		return nil, errUnknown
	case f.cells[0] == "7F7F0101" && c.reference == "":
		return &clock{state: "local", stratum: c.stratum}, nil
	}
	c.state = "yes"
	return c, nil
}

// follow compares the clock with its sources. chrony still calls itself
// synchronised long after the last one stopped answering.
func (c *clock) follow(origins []origin) {
	if c.state != "yes" {
		return
	}
	c.state = "alone"
	for _, o := range origins {
		if o.state == "selected" {
			c.state = "yes"
		}
		if o.address != "" && o.address == c.reference && o.name != "" {
			c.reference = o.name + " (" + o.address + ")"
		}
	}
}

// parseSources reads the 10 fields that chronyc(1) describes: mode, state,
// address, stratum, poll, reach, age of the last sample, adjusted offset,
// measured offset, margin of error.
func parseSources(lines []string, now time.Time) ([]origin, error) {
	list := []origin{}
	for _, line := range lines {
		f := newRow(line, 10)
		o := origin{id: f.cells[2], kind: kindKeys[f.cells[0]], state: stateKeys[f.cells[1]], stratum: f.whole(3, 10),
			answers: bits.OnesCount8(uint8(f.whole(5, 8))), // #nosec G115 -- a register of 8 bits
			last:    f.ago(6, now), offset: math.Abs(f.float(7)), margin: f.float(9)}
		if o.kind == "" || o.state == "" {
			f.err = errUnknown
		}
		if f.err != nil {
			return nil, f.err
		}
		ip, err := netip.ParseAddr(o.id)
		switch {
		case o.kind == "device":
			o.name = o.id // the name of a clock connected to the machine
		case err == nil:
			o.address = ip.String()
		case strings.HasPrefix(o.id, "ID#") && askable.MatchString(o.id):
			o.state = "unresolved"
		default:
			return nil, errUnknown
		}
		if o.state == "unusable" && o.answers == 0 {
			o.state = "silent"
		}
		list = append(list, o)
	}
	return list, nil
}

// askable is what can be put in a question: an address, or the identifier of a
// source whose name has no address yet.
var askable = regexp.MustCompile(`^(ID#[0-9A-F]{10}|[0-9a-fA-F:.]+)$`)

// name asks for the name of each source, as written in the configuration.
func (r *reader) name(ctx context.Context, origins []origin) []origin {
	var questions []string
	var asked []int
	for i, o := range origins {
		if o.kind != "device" && askable.MatchString(o.id) {
			questions, asked = append(questions, "sourcename "+o.id), append(asked, i)
		}
	}
	if len(asked) == 0 {
		return origins
	}
	// chronyc stops at the first source that disappeared in the meantime: the
	// names before it are right.
	names, _ := r.ask(ctx, append([]string{"-m"}, questions...)...)
	found := map[string]bool{}
	for n, i := range asked[:min(len(asked), len(names))] {
		if o := &origins[i]; names[n] != o.id && names[n] != o.address {
			o.name = names[n]
			found[o.name] = found[o.name] || o.address != ""
		}
	}
	// chrony keeps several places for a pool. Those that stay empty mean
	// nothing when another one has an address, and are otherwise said once.
	return slices.DeleteFunc(origins, func(o origin) bool {
		if o.state != "unresolved" {
			return false
		}
		again := found[o.name]
		found[o.name] = true
		return again
	})
}

// clients reads the 10 fields that chronyc(1) describes: address, requests,
// dropped ones, interval, limited interval, age of the last one, then four
// about commands. A last line that is not about a client marks the end.
func (r *reader) clients(ctx context.Context, now time.Time) ([]client, error) {
	raw, err := r.Socket(ctx, r.socket)
	if err != nil {
		return nil, err
	}
	lines, err := answer(raw)
	if err != nil {
		return nil, err
	}
	return parseClients(lines, now)
}

func parseClients(lines []string, now time.Time) ([]client, error) {
	if len(lines) == 0 || strings.Count(lines[len(lines)-1], ",") != 4 { // that of "activity"
		return nil, errUnknown
	}
	list := []client{}
	for _, line := range lines[:len(lines)-1] {
		f := newRow(line, 10)
		c := client{requests: f.whole(1, 10), dropped: f.whole(2, 10), last: f.ago(5, now)}
		interval, err := strconv.ParseInt(f.cells[3], 10, 8)
		if err != nil {
			f.err = errUnknown
		}
		switch { // a power of 2, and 127 when it is not known
		case interval < 0:
			c.interval = "0"
		case interval < 32:
			c.interval = strconv.FormatUint(1<<interval, 10)
		}
		if c.address, err = netip.ParseAddr(f.cells[0]); err != nil {
			f.err = errUnknown
		}
		if f.err != nil {
			return nil, f.err
		}
		if c.requests > 0 { // the others only asked for the state of chrony
			list = append(list, c)
		}
	}
	slices.SortFunc(list, func(a, b client) int { return a.address.Compare(b.address) })
	return list, nil
}

const (
	socketTime = 3 * time.Second
	maxSocket  = 16 << 20
)

func readSocket(ctx context.Context, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, socketTime)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if end, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(end); err != nil {
			return nil, err
		}
	}
	out, err := io.ReadAll(io.LimitReader(conn, maxSocket+1))
	if err == nil && len(out) > maxSocket {
		err = errors.New("the answer is too long")
	}
	return out, err
}
