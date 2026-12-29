package kea

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"github.com/MrThomish/faraman/internal/jsonc"
)

const maxConfig = 16 << 20

// Only the fields that Faraman displays are declared here. Everything else in
// the file, secrets included, is dropped as soon as it is decoded.
type dhcp4 struct {
	LeaseDatabase *struct {
		Type    string `json:"type"`
		Persist *bool  `json:"persist"`
	} `json:"lease-database"`
	HostsDatabase  json.RawMessage `json:"hosts-database"`
	HostsDatabases json.RawMessage `json:"hosts-databases"`
	ConfigControl  json.RawMessage `json:"config-control"`
	ValidLifetime  *uint32         `json:"valid-lifetime"`
	Options        []option        `json:"option-data"`
	SharedNetworks []struct {
		Name          string   `json:"name"`
		ValidLifetime *uint32  `json:"valid-lifetime"`
		Options       []option `json:"option-data"`
		Subnets       []subnet `json:"subnet4"`
	} `json:"shared-networks"`
	Subnets      []subnet      `json:"subnet4"`
	Reservations []reservation `json:"reservations"`
	Classes      []struct {
		Name    string   `json:"name"`
		Options []option `json:"option-data"`
	} `json:"client-classes"`
}

type option struct {
	Name  string  `json:"name"`
	Code  *uint32 `json:"code"`
	Space string  `json:"space"`
	Data  string  `json:"data"`
}

type subnet struct {
	ID            *uint32 `json:"id"`
	Subnet        string  `json:"subnet"`
	ValidLifetime *uint32 `json:"valid-lifetime"`
	Pools         []struct {
		Pool    string   `json:"pool"`
		Options []option `json:"option-data"`
	} `json:"pools"`
	Options      []option      `json:"option-data"`
	Reservations []reservation `json:"reservations"`

	// Filled by resolve.
	network  string
	prefix   netip.Prefix
	pools    []addrRange
	gateway  string
	lifetime *uint32
}

type reservation struct {
	MAC       string   `json:"hw-address"`
	ClientID  string   `json:"client-id"`
	DUID      string   `json:"duid"`
	CircuitID string   `json:"circuit-id"`
	FlexID    string   `json:"flex-id"`
	Address   string   `json:"ip-address"`
	Hostname  string   `json:"hostname"`
	Options   []option `json:"option-data"`
}

type addrRange struct{ first, last netip.Addr }

func (r addrRange) contains(a netip.Addr) bool {
	return r.first.Compare(a) <= 0 && a.Compare(r.last) <= 0
}

func (r addrRange) size() uint64 { return uint64(number(r.last)) - uint64(number(r.first)) + 1 }

func number(a netip.Addr) uint32 {
	b := a.As4()
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

type config struct {
	dhcp4
	subnets []subnet
}

func readConfig(path string) (*config, error) {
	f, err := os.Open(path) // #nosec G304 -- path set by the administrator
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxConfig+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxConfig {
		return nil, formatError{"the file is too large"}
	}
	return parseConfig(raw)
}

func parseConfig(raw []byte) (*config, error) {
	clean, err := jsonc.Strip(raw)
	if err != nil {
		return nil, formatError{err.Error()}
	}
	var file struct {
		Dhcp4 *dhcp4 `json:"Dhcp4"`
	}
	if err := json.Unmarshal(clean, &file); err != nil {
		// The JSON error may quote the file, so only its position is kept.
		var syntax *json.SyntaxError
		var kind *json.UnmarshalTypeError
		switch {
		case errors.As(err, &syntax):
			return nil, formatError{"syntax error on line " + line(clean, syntax.Offset)}
		case errors.As(err, &kind):
			return nil, formatError{"unexpected value on line " + line(clean, kind.Offset)}
		}
		return nil, formatError{"unexpected content"}
	}
	if file.Dhcp4 == nil {
		return nil, formatError{"no Dhcp4 section"}
	}
	c := &config{dhcp4: *file.Dhcp4}
	return c, c.resolve()
}

func line(data []byte, offset int64) string {
	return strconv.Itoa(1 + strings.Count(string(data[:min(offset, int64(len(data)))]), "\n"))
}

// resolve applies the inheritance of Kea: a value set on a subnet wins over
// its shared network, which wins over the global value.
func (c *config) resolve() error {
	add := func(s subnet, network string, options []option, lifetime *uint32) error {
		s.network = network
		p, err := netip.ParsePrefix(s.Subnet)
		if err != nil || !p.Addr().Is4() {
			return formatError{fmt.Sprintf("subnet %q is not valid", s.Subnet)}
		}
		s.prefix = p.Masked()
		for _, pool := range s.Pools {
			r, err := parsePool(pool.Pool)
			if err != nil {
				return err
			}
			s.pools = append(s.pools, r)
		}
		for _, list := range [][]option{s.Options, options, c.Options} {
			if s.gateway = routers(list); s.gateway != "" {
				break
			}
		}
		for _, v := range []*uint32{s.ValidLifetime, lifetime, c.ValidLifetime} {
			if v != nil {
				s.lifetime = v
				break
			}
		}
		c.subnets = append(c.subnets, s)
		return nil
	}
	for _, s := range c.Subnets {
		if err := add(s, "", nil, nil); err != nil {
			return err
		}
	}
	for _, n := range c.SharedNetworks {
		for _, s := range n.Subnets {
			if err := add(s, n.Name, n.Options, n.ValidLifetime); err != nil {
				return err
			}
		}
	}
	return nil
}

func routers(options []option) string {
	for _, o := range options {
		if o.Space != "" && o.Space != "dhcp4" {
			continue
		}
		if o.Name == "routers" || o.Code != nil && *o.Code == 3 {
			return o.Data
		}
	}
	return ""
}

// parsePool reads "192.0.2.10 - 192.0.2.20" or "192.0.2.128/26".
func parsePool(s string) (addrRange, error) {
	bad := formatError{fmt.Sprintf("pool %q is not valid", s)}
	if first, last, ok := strings.Cut(s, "-"); ok {
		a, err1 := netip.ParseAddr(strings.TrimSpace(first))
		b, err2 := netip.ParseAddr(strings.TrimSpace(last))
		if err1 != nil || err2 != nil || !a.Is4() || !b.Is4() || b.Less(a) {
			return addrRange{}, bad
		}
		return addrRange{a, b}, nil
	}
	p, err := netip.ParsePrefix(strings.ReplaceAll(s, " ", ""))
	if err != nil || !p.Addr().Is4() {
		return addrRange{}, bad
	}
	p = p.Masked()
	n := number(p.Addr()) | uint32(1<<(32-p.Bits())-1)
	return addrRange{p.Addr(), netip.AddrFrom4([4]byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)})}, nil // #nosec G115 -- one byte at a time
}

// find returns the subnet of a lease, by identifier or, when Kea numbered the
// subnets by itself, by address.
func (c *config) find(id uint32, a netip.Addr) *subnet {
	for i := range c.subnets {
		if s := &c.subnets[i]; s.ID != nil && *s.ID == id {
			return s
		}
	}
	for i := range c.subnets {
		if s := &c.subnets[i]; s.ID == nil && s.prefix.Contains(a) {
			return s
		}
	}
	return nil
}
