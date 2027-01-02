// Package openvpn reads the status file that an OpenVPN server rewrites
// periodically (option --status). The three documented formats are handled.
//
// The management interface is deliberately not used: it can also disconnect
// clients, and Faraman must never be able to change a service.
package openvpn

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/module"
)

const maxFile = 16 << 20

type settings struct {
	StatusFile string `json:"status_file"`
	// StaleAfter is the age beyond which the file is reported as no longer
	// updated. OpenVPN rewrites it every 60 seconds by default.
	StaleAfter string `json:"stale_after"`
}

type reader struct {
	path       string
	staleAfter time.Duration
	now        func() time.Time
}

// New builds the module from its settings.
func New(raw json.RawMessage) (module.Module, error) {
	s := settings{StaleAfter: "3m"}
	if err := module.DecodeSettings(raw, &s); err != nil {
		return nil, err
	}
	if s.StatusFile == "" {
		return nil, errors.New("status_file is required")
	}
	stale, err := time.ParseDuration(s.StaleAfter)
	if err != nil || stale <= 0 {
		return nil, fmt.Errorf("stale_after: invalid duration %q", s.StaleAfter)
	}
	return &reader{path: s.StatusFile, staleAfter: stale, now: time.Now}, nil
}

// Read implements module.Module.
func (r *reader) Read(ctx context.Context) contract.Document {
	doc := contract.Document{
		Title:   contract.Text{"en": "VPN (OpenVPN)", "fr": "VPN (OpenVPN)"},
		Service: contract.Service{Name: "OpenVPN"},
		ReadAt:  r.now().UTC(),
	}
	raw, err := readStable(ctx, r.path)
	if err != nil {
		doc.Status = contract.StatusUnavailable
		doc.Messages = []contract.Text{module.FileError(r.path, err)}
		return doc
	}
	st, wrong := parse(raw)
	if wrong != nil {
		doc.Status = contract.StatusUnsupported
		doc.Messages = []contract.Text{{
			"en": "The format of the OpenVPN status file is not recognised: " + wrong.en + ".",
			"fr": "Le format du fichier d’état d’OpenVPN n’est pas reconnu : " + wrong.fr + ".",
		}}
		return doc
	}
	doc.Service.Version = st.version
	doc.Service.Format = "status " + strconv.Itoa(st.format)
	updated := st.updated.UTC()
	doc.DataAt = &updated
	doc.Status = contract.StatusOK
	if st.skipped > 0 {
		doc.Status = contract.StatusPartial
		said := contract.Text{
			"en": fmt.Sprintf("%d unreadable lines were left out.", st.skipped),
			"fr": fmt.Sprintf("%d lignes illisibles ont été écartées.", st.skipped),
		}
		if st.skipped == 1 {
			said = contract.Text{"en": "One unreadable line was left out.", "fr": "Une ligne illisible a été écartée."}
		}
		doc.Messages = append(doc.Messages, said)
	}
	connected := contract.ToneGood
	if age := doc.ReadAt.Sub(updated); age > r.staleAfter {
		connected = contract.ToneNeutral // nobody knows
		doc.Status = contract.StatusPartial
		doc.Messages = append(doc.Messages, contract.Text{
			"en": "OpenVPN no longer updates its status file. The service may be stopped, and these sessions may be over.",
			"fr": "OpenVPN ne met plus à jour son fichier d’état. Le service est peut-être arrêté, et ces sessions sont peut-être terminées.",
		})
	}
	doc.Views = []contract.View{sessionsView(st, connected)}
	return doc
}

// readStable reads the file until two readings in a row are identical.
// OpenVPN rewrites the file in place, line by line, so that a single reading
// could mix two states.
func readStable(ctx context.Context, path string) ([]byte, error) {
	var previous []byte
	for try := 0; try < 10; try++ {
		data, err := readFile(path)
		if err != nil {
			return nil, err
		}
		if try > 0 && bytes.Equal(previous, data) {
			return data, nil
		}
		previous = data
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
	return nil, errors.New("the file never stops changing")
}

func readFile(path string) ([]byte, error) {
	f, err := os.Open(path) // #nosec G304 -- path set by the administrator
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err == nil && len(data) > maxFile {
		err = errors.New("the file is too large")
	}
	return data, err
}

type session struct {
	name, user, real, virtual, virtual6, cipher string
	received, sent                              string
	since                                       time.Time
	// peer is the real address as it is written, with its port: two devices
	// behind the same router only differ by it.
	peer string
	// routed: OpenVPN sends something of the tunnel to this device.
	routed bool
}

// accepted tells that the server let the device in. Its address in the tunnel
// is given after that, and also a route when the tunnel carries Ethernet, where
// the server may give no address (option --dev tap).
func (s *session) accepted() bool { return s.virtual != "" || s.virtual6 != "" || s.routed }

// formatError gives its reason in both languages.
type formatError struct{ en, fr string }

func (e *formatError) Error() string { return e.en }

func unknown(en, fr string) *formatError { return &formatError{en, fr} }

type status struct {
	format   int
	version  string
	updated  time.Time
	sessions []session
	skipped  int
}

const localTime = "2006-01-02 15:04:05"

func parse(raw []byte) (*status, *formatError) {
	text := strings.ReplaceAll(strings.ToValidUTF8(string(raw), "\uFFFD"), "\r\n", "\n")
	if strings.TrimSpace(text) == "" {
		return nil, unknown("empty file", "fichier vide")
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	var st *status
	var err *formatError
	switch {
	case lines[0] == "OpenVPN CLIENT LIST":
		st, err = parseV1(lines)
	case strings.HasPrefix(lines[0], "TITLE,"):
		st, err = parseV2(lines, ",", 2)
	case strings.HasPrefix(lines[0], "TITLE\t"):
		st, err = parseV2(lines, "\t", 3)
	default:
		return nil, unknown("unknown first line", "première ligne inconnue")
	}
	if err != nil {
		return nil, err
	}
	sort.SliceStable(st.sessions, func(i, j int) bool {
		return strings.ToLower(st.sessions[i].name) < strings.ToLower(st.sessions[j].name)
	})
	return st, nil
}

// parseV1 reads the oldest format. Its dates have no time zone: they are in
// the local time of the server, on which the agent runs.
func parseV1(lines []string) (*status, *formatError) {
	const (
		clients = "Common Name,Real Address,Bytes Received,Bytes Sent,Connected Since"
		routes  = "Virtual Address,Common Name,Real Address,Last Ref"
	)
	st := &status{format: 1}
	if len(lines) < 3 || lines[2] != clients {
		return nil, unknown("unknown columns", "colonnes inconnues")
	}
	date, ok := strings.CutPrefix(lines[1], "Updated,")
	updated, err := time.ParseInLocation(localTime, date, time.Local)
	if !ok || err != nil {
		return nil, unknown("unknown date format", "format de date inconnu")
	}
	st.updated = updated
	i, end := 3, false
	for ; i < len(lines) && lines[i] != "ROUTING TABLE"; i++ {
		f := strings.Split(lines[i], ",")
		if len(f) != 5 {
			st.skipped++
			continue
		}
		since, err := time.ParseInLocation(localTime, f[4], time.Local)
		if err != nil {
			st.skipped++
			continue
		}
		st.add(session{name: f[0], real: f[1], received: f[2], sent: f[3], since: since})
	}
	if i+1 >= len(lines) || lines[i+1] != routes {
		return nil, unknown("routing table is missing", "table de routage absente")
	}
	// The address of the tunnel is only in the routing table.
	for i += 2; i < len(lines) && lines[i] != "GLOBAL STATS"; i++ {
		f := strings.Split(lines[i], ",")
		if len(f) != 4 {
			st.skipped++
			continue
		}
		// Something behind the client, not its own address: a network, or a
		// machine seen lately, which ends with C.
		addr, err := netip.ParseAddr(f[0])
		for n := range st.sessions {
			s := &st.sessions[n]
			if s.name != f[1] || s.peer != f[2] {
				continue
			}
			s.routed = true
			if err == nil && addr.Is4() && s.virtual == "" {
				s.virtual = addr.String()
			} else if err == nil && addr.Is6() && s.virtual6 == "" {
				s.virtual6 = addr.String()
			}
		}
	}
	for ; i < len(lines); i++ {
		end = end || lines[i] == "END"
	}
	if !end {
		return nil, unknown("the file is cut short", "fichier incomplet")
	}
	return st, nil
}

// parseV2 reads formats 2 and 3, which only differ by their separator.
// Columns are found by name, because newer versions add some.
func parseV2(lines []string, sep string, format int) (*status, *formatError) {
	st := &status{format: format}
	if m := versionPattern.FindStringSubmatch(lines[0]); m != nil {
		st.version = m[1]
	}
	var columns map[string]int
	routed, peers := map[string]bool{}, 0 // peers: the column of the real address
	end := false
	for _, line := range lines[1:] {
		f := strings.Split(line, sep)
		switch {
		case f[0] == "TIME" && len(f) == 3:
			updated, ok := module.UnixTime(f[2])
			if !ok {
				return nil, unknown("unknown date format", "format de date inconnu")
			}
			st.updated = updated
		case f[0] == "HEADER" && len(f) > 2 && f[1] == "CLIENT_LIST":
			columns = map[string]int{}
			for i, name := range f[2:] {
				columns[name] = i + 1
			}
			if len(columns) != len(f)-2 {
				return nil, unknown("a column appears twice", "une colonne apparaît deux fois")
			}
			for _, name := range []string{"Common Name", "Real Address", "Virtual Address",
				"Bytes Received", "Bytes Sent", "Connected Since (time_t)"} {
				if columns[name] == 0 {
					return nil, unknown(fmt.Sprintf("column %q is missing", name), fmt.Sprintf("colonne « %s » absente", name))
				}
			}
		case f[0] == "CLIENT_LIST":
			if columns == nil {
				return nil, unknown("header is missing", "en-tête absent")
			}
			if len(f) != len(columns)+1 {
				st.skipped++
				continue
			}
			get := func(name string) string {
				if i := columns[name]; i > 0 {
					return f[i]
				}
				return ""
			}
			since, ok := module.UnixTime(get("Connected Since (time_t)"))
			if !ok {
				st.skipped++
				continue
			}
			st.add(session{
				name: get("Common Name"), user: get("Username"), real: get("Real Address"),
				virtual: address(get("Virtual Address")), virtual6: address(get("Virtual IPv6 Address")),
				received: get("Bytes Received"), sent: get("Bytes Sent"),
				since: since, cipher: get("Data Channel Cipher"),
			})
		case f[0] == "HEADER" && len(f) > 2 && f[1] == "ROUTING_TABLE":
			peers = slices.Index(f, "Real Address") - 1
		case f[0] == "ROUTING_TABLE" && peers > 0 && peers < len(f):
			routed[f[peers]] = true
		case line == "END":
			end = true
		}
	}
	for i := range st.sessions {
		st.sessions[i].routed = routed[st.sessions[i].peer]
	}
	switch {
	case !end:
		return nil, unknown("the file is cut short", "fichier incomplet")
	case st.updated.IsZero():
		return nil, unknown("update time is missing", "date de mise à jour absente")
	case columns == nil:
		return nil, unknown("header is missing", "en-tête absent")
	}
	return st, nil
}

func (st *status) add(s session) {
	_, err1 := strconv.ParseUint(s.received, 10, 64)
	_, err2 := strconv.ParseUint(s.sent, 10, 64)
	if err1 != nil || err2 != nil {
		st.skipped++
		return
	}
	s.peer, s.real = s.real, realAddress(s.real)
	st.sessions = append(st.sessions, s)
}

var (
	versionPattern = regexp.MustCompile(`OpenVPN (\d+\.\d+[^\s]*)`)
	// OpenVPN 2.7 puts the protocol first: "udp4:203.0.113.24:46786".
	protocolPrefix = regexp.MustCompile(`^(udp|tcp)[46]?(-server|-client)?:`)
)

func address(s string) string {
	if a, err := netip.ParseAddr(s); err == nil {
		return a.String()
	}
	return ""
}

// realAddress keeps the address of the client without protocol nor port.
func realAddress(s string) string {
	s = protocolPrefix.ReplaceAllString(s, "")
	if a, err := netip.ParseAddrPort(s); err == nil {
		return a.Addr().Unmap().String()
	}
	return address(s)
}

func sessionsView(st *status, connected contract.Tone) contract.View {
	view := contract.View{
		ID: "sessions", Kind: contract.KindTable,
		Title: contract.Text{"en": "Sessions", "fr": "Sessions"},
		Note: contract.Text{
			"en": "Volumes are seen from the server: “Received” is what the device sent. A device is connected once the server has given it an address or a route in the tunnel. OpenVPN keeps one that it refuses for a moment.",
			"fr": "Les volumes sont vus du serveur : « Reçu » est ce que l’appareil a envoyé. Un appareil est connecté quand le serveur lui a donné une adresse ou une route dans le tunnel. OpenVPN garde un moment celui qu’il refuse.",
		},
		Columns: []contract.Column{
			{ID: "device", Type: contract.TypeText, Search: true, Title: contract.Text{"en": "Device", "fr": "Appareil"}},
			{ID: "state", Type: contract.TypeState, Title: contract.Text{"en": "State", "fr": "État"}, States: map[string]contract.State{
				"connected": {Tone: connected, Label: contract.Text{"en": "Connected", "fr": "Connecté"}},
				"pending":   {Tone: contract.ToneWarning, Label: contract.Text{"en": "Not accepted yet, or refused", "fr": "Pas encore accepté, ou refusé"}},
			}},
			{ID: "tunnel-ip", Type: contract.TypeIP, Search: true, Title: contract.Text{"en": "Tunnel address", "fr": "Adresse du tunnel"}},
			{ID: "real-ip", Type: contract.TypeIP, Search: true, Title: contract.Text{"en": "Real address", "fr": "Adresse réelle"}},
			{ID: "since", Type: contract.TypeTime, Title: contract.Text{"en": "Since", "fr": "Depuis"}},
			{ID: "received", Type: contract.TypeBytes, Title: contract.Text{"en": "Received", "fr": "Reçu"}},
			{ID: "sent", Type: contract.TypeBytes, Title: contract.Text{"en": "Sent", "fr": "Envoyé"}},
		},
		Rows: [][]string{},
		// The file of OpenVPN never gives the address of a network card.
		Device: &contract.Device{Name: "device", Brief: []string{"state", "since", "tunnel-ip", "real-ip"}},
	}
	// Optional columns are shown only when a session uses them.
	var user, v6, cipher bool
	for _, s := range st.sessions {
		user = user || (s.user != "" && s.user != undefined)
		v6 = v6 || s.virtual6 != ""
		cipher = cipher || s.cipher != "" && s.accepted()
	}
	if user {
		view.Columns = append(view.Columns, contract.Column{ID: "user", Type: contract.TypeText, Search: true, Title: contract.Text{"en": "User", "fr": "Utilisateur"}})
	}
	if v6 {
		view.Columns = append(view.Columns, contract.Column{ID: "tunnel-ip6", Type: contract.TypeIP, Search: true, Title: contract.Text{"en": "Tunnel IPv6 address", "fr": "Adresse IPv6 du tunnel"}})
	}
	if cipher {
		view.Columns = append(view.Columns, contract.Column{ID: "cipher", Type: contract.TypeText, Title: contract.Text{"en": "Cipher", "fr": "Chiffrement"}})
	}
	for _, s := range st.sessions {
		state := "connected"
		if !s.accepted() {
			// The cipher written here is a default, not one agreed upon.
			state, s.cipher = "pending", ""
		}
		if s.name == undefined {
			s.name = "" // the server does not ask devices for a certificate, or not yet
		}
		if s.user == undefined {
			s.user = ""
		}
		row := []string{s.name, state, s.virtual, s.real, s.since.UTC().Format(time.RFC3339), s.received, s.sent}
		if user {
			row = append(row, s.user)
		}
		if v6 {
			row = append(row, s.virtual6)
		}
		if cipher {
			row = append(row, s.cipher)
		}
		view.Rows = append(view.Rows, row)
	}
	return view
}

// undefined is what OpenVPN writes for a name it does not know yet.
const undefined = "UNDEF"
