package kea

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/netip"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/MrThomish/faraman/internal/module"
)

// Lease states written by Kea. See src/lib/dhcpsrv/lease.cc in its sources.
const (
	stateDefault  = 0
	stateDeclined = 1
	stateExpired  = 2
	stateReleased = 3
	infinite      = 0xffffffff
)

type lease struct {
	addr     netip.Addr
	mac      string
	client   string // the identifier that the device gives, in hexadecimal
	name     string
	subnet   uint32
	state    uint64
	start    time.Time
	expires  time.Time
	infinite bool
}

// leaseColumns are the columns of the DHCPv4 lease file, in order. Kea added
// the last three over time. See src/lib/dhcpsrv/csv_lease_file4.cc.
var leaseColumns = []string{"address", "hwaddr", "client_id", "valid_lifetime", "expire",
	"subnet_id", "fqdn_fwd", "fqdn_rev", "hostname", "state", "user_context", "pool_id"}

const (
	requiredColumns = 9
	maxLine         = 8 << 10
)

type leaseSet struct {
	leases   map[netip.Addr]lease
	skipped  int
	extra    bool // unknown columns were added at the end
	modified time.Time
}

// formatError gives its reason in both languages.
type formatError struct{ en, fr string }

func (e formatError) Error() string { return e.en }

// readLeases reads all the files that together hold the leases.
//
// Kea only appends to its file: the last line about an address wins. Every
// hour, a cleanup moves the file aside to compact it, so that leases are
// spread over several files. The order below is the one Kea itself uses when
// it starts (Memfile_LeaseMgr::loadLeasesFromFiles).
func readLeases(ctx context.Context, path string) (*leaseSet, error) {
	for try := 0; ; try++ {
		before := identify(path)
		set, err := readLeaseFiles(path)
		if sameFiles(before, identify(path)) {
			return set, err
		}
		// The cleanup moved files while they were being read.
		if try == 5 {
			return nil, errors.New("the lease files never stop moving")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

var suffixes = []string{".completed", ".2", ".1", ""}

func identify(path string) []fs.FileInfo {
	infos := make([]fs.FileInfo, len(suffixes))
	for i, s := range suffixes {
		if info, err := os.Stat(path + s); err == nil {
			infos[i] = info
		}
	}
	return infos
}

func sameFiles(a, b []fs.FileInfo) bool {
	for i := range a {
		if (a[i] == nil) != (b[i] == nil) || a[i] != nil && !os.SameFile(a[i], b[i]) {
			return false
		}
	}
	return true
}

func readLeaseFiles(path string) (*leaseSet, error) {
	set := &leaseSet{leases: map[netip.Addr]lease{}}
	order := []string{".completed"}
	if _, err := os.Stat(path + ".completed"); errors.Is(err, fs.ErrNotExist) {
		order = []string{".2", ".1"}
	}
	for _, s := range order {
		if err := set.load(path + s); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	if err := set.load(path); err != nil {
		return nil, err
	}
	return set, nil
}

func (set *leaseSet) load(path string) error {
	f, err := os.Open(path) // #nosec G304 -- path set by the administrator
	if err != nil {
		return err
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.ModTime().After(set.modified) {
		set.modified = info.ModTime()
	}
	return set.parse(f)
}

func (set *leaseSet) parse(r io.Reader) error {
	in := bufio.NewReaderSize(r, 64<<10)
	columns := 0
	for {
		line, err := in.ReadString('\n')
		if err == io.EOF {
			// A last line without a line feed is still being written.
			if columns == 0 && line != "" {
				return formatError{"incomplete header", "en-tête incomplet"}
			}
			return nil
		}
		if err != nil {
			return err
		}
		line = strings.TrimRight(line, "\r\n")
		if columns == 0 {
			if columns, err = set.header(line); err != nil {
				return err
			}
			continue
		}
		if line == "" {
			continue
		}
		if len(line) > maxLine {
			set.skipped++
			continue
		}
		l, ok := parseLease(strings.Split(line, ","), columns)
		switch {
		case !ok:
			set.skipped++
		case l.expires.Equal(l.start):
			// A lifetime of zero means that the lease was removed.
			delete(set.leases, l.addr)
		default:
			set.leases[l.addr] = l
		}
	}
}

func (set *leaseSet) header(line string) (int, error) {
	names := strings.Split(line, ",")
	if len(names) < requiredColumns {
		return 0, formatError{"unknown columns", "colonnes inconnues"}
	}
	for i, name := range names {
		if i >= len(leaseColumns) {
			set.extra = true
			break
		}
		if name != leaseColumns[i] {
			return 0, formatError{fmt.Sprintf("unexpected column %q", name), fmt.Sprintf("colonne « %s » inattendue", name)}
		}
	}
	return len(names), nil
}

func parseLease(f []string, columns int) (lease, bool) {
	var l lease
	// Kea accepts lines written before a column was added.
	if len(f) < requiredColumns || len(f) > columns {
		return l, false
	}
	addr, err := netip.ParseAddr(f[0])
	if err != nil || !addr.Is4() {
		return l, false
	}
	valid, err1 := strconv.ParseUint(f[3], 10, 32)
	expires, dated := module.UnixTime(f[4])
	subnet, err3 := strconv.ParseUint(f[5], 10, 32)
	if err1 != nil || !dated || err3 != nil {
		return l, false
	}
	var state uint64
	if len(f) > 9 && f[9] != "" {
		if state, err = strconv.ParseUint(f[9], 10, 32); err != nil {
			return l, false
		}
	}
	mac, ok := normalMAC(f[1])
	if !ok {
		return l, false
	}
	client, _ := identifier(f[2])
	return lease{
		addr: addr, mac: mac, client: client, name: strings.TrimSuffix(unescape(f[8]), "."),
		subnet: uint32(subnet), state: state,
		start:   expires.Add(-time.Duration(valid) * time.Second), // #nosec G115 -- 32 bits
		expires: expires, infinite: valid == infinite,
	}, true
}

var escaped = regexp.MustCompile(`&#x[0-9a-fA-F]{2}`)

// unescape restores the characters that Kea escapes in its lease file, such
// as the comma.
func unescape(s string) string {
	s = escaped.ReplaceAllStringFunc(s, func(m string) string {
		n, _ := strconv.ParseUint(m[3:], 16, 8)
		return string([]byte{byte(n)})
	})
	return strings.ToValidUTF8(s, "\uFFFD")
}

var macShape = regexp.MustCompile(`^[0-9a-f]{1,2}(:[0-9a-f]{1,2}){0,19}$`)

// normalMAC writes a hardware address in lower case with colons.
func normalMAC(s string) (string, bool) {
	if s == "" {
		return "", true
	}
	s = strings.ReplaceAll(strings.ToLower(s), "-", ":")
	if !macShape.MatchString(s) {
		return "", false
	}
	parts := strings.Split(s, ":")
	for i, p := range parts {
		if len(p) == 1 {
			parts[i] = "0" + p
		}
	}
	return strings.Join(parts, ":"), true
}

// identifier reads the forms that Kea accepts for the identifier of a device,
// and gives its bytes in hexadecimal: 01:02:03, "01 02 03", 0x010203, 010203
// or 'text'. See Host::setIdentifier in src/lib/dhcpsrv/host.cc.
func identifier(s string) (string, bool) {
	if text := strings.TrimSpace(s); len(text) > 2 && text[0] == '\'' && text[len(text)-1] == '\'' {
		return hex.EncodeToString([]byte(text[1 : len(text)-1])), true
	}
	s = strings.ToLower(s)
	for _, separator := range []string{":", "-", " "} {
		if !strings.Contains(s, separator) {
			continue
		}
		var b strings.Builder
		for _, one := range strings.Split(s, separator) {
			if len(one) == 1 {
				one = "0" + one
			}
			if len(one) != 2 {
				return "", false
			}
			b.WriteString(one)
		}
		s = b.String()
		break
	}
	s = strings.TrimPrefix(s, "0x")
	if len(s)%2 != 0 {
		s = "0" + s
	}
	if _, err := hex.DecodeString(s); err != nil || s == "" {
		return "", false
	}
	return s, true
}

// colons writes such bytes as a hardware address, at most 20 as in Kea.
func colons(s string) string {
	if len(s) > 40 {
		return ""
	}
	var b strings.Builder
	for i := 0; i+1 < len(s); i += 2 {
		if i > 0 {
			b.WriteByte(':')
		}
		b.WriteString(s[i : i+2])
	}
	return b.String()
}
