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
		Name    string `json:"name"`
	} `json:"lease-database"`
	HostsDatabase  json.RawMessage `json:"hosts-database"`
	HostsDatabases json.RawMessage `json:"hosts-databases"`
	ConfigControl  json.RawMessage `json:"config-control"`
	ValidLifetime  *uint32         `json:"valid-lifetime"`
	Options        []option        `json:"option-data"`
	lookup
	SharedNetworks []struct {
		lookup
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
	Name    string   `json:"name"`
	Code    *uint32  `json:"code"`
	Space   string   `json:"space"`
	Data    string   `json:"data"`
	Classes []string `json:"client-classes"`
}

// lookup says where Kea looks for the reservation of a device. Up to 2.4, one
// word could say it: see hrModeFromString in src/lib/dhcpsrv/network.cc.
type lookup struct {
	Global   *bool  `json:"reservations-global"`
	InSubnet *bool  `json:"reservations-in-subnet"`
	Mode     string `json:"reservation-mode"`
}

func (l lookup) global() *bool {
	if l.Global == nil && l.Mode != "" {
		yes := l.Mode == "global"
		return &yes
	}
	return l.Global
}

func (l lookup) inSubnet() *bool {
	if l.InSubnet == nil && l.Mode != "" {
		yes := l.Mode == "all" || l.Mode == "out-of-pool"
		return &yes
	}
	return l.InSubnet
}

// first gives the most precise value, or the one of Kea when none is set.
func first[T any](standard T, values ...*T) T {
	for _, v := range values {
		if v != nil {
			return *v
		}
	}
	return standard
}

// Those of Kea, see GLOBAL4_DEFAULTS in src/lib/dhcpsrv/parsers/simple_parser4.cc.
const defaultLifetime = 7200

type subnet struct {
	lookup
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
	lifetime uint32
	// Which reservations Kea uses for the devices of this subnet.
	useGlobal, useOwn bool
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
		return nil, formatError{"the file is too large", "le fichier est trop gros"}
	}
	return parseConfig(raw)
}

func parseConfig(raw []byte) (*config, error) {
	clean, err := jsonc.Strip(raw)
	if errors.Is(err, jsonc.ErrInclude) {
		return nil, formatError{"the file includes another file", "le fichier en inclut un autre"}
	}
	if err != nil {
		return nil, formatError{"a comment is never closed", "un commentaire n’est jamais fermé"}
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
			return nil, formatError{"syntax error on line " + line(clean, syntax.Offset), "erreur de syntaxe à la ligne " + line(clean, syntax.Offset)}
		case errors.As(err, &kind):
			return nil, formatError{"unexpected value on line " + line(clean, kind.Offset), "valeur inattendue à la ligne " + line(clean, kind.Offset)}
		}
		return nil, formatError{"unexpected content", "contenu inattendu"}
	}
	if file.Dhcp4 == nil {
		return nil, formatError{"no Dhcp4 section", "pas de section Dhcp4"}
	}
	c := &config{dhcp4: *file.Dhcp4}
	if err := c.resolve(); err != nil {
		return nil, err // half of the subnets would look like all of them
	}
	return c, nil
}

func line(data []byte, offset int64) string {
	return strconv.Itoa(1 + strings.Count(string(data[:min(offset, int64(len(data)))]), "\n"))
}

// resolve applies the inheritance of Kea: a value set on a subnet wins over
// its shared network, which wins over the global value.
func (c *config) resolve() error {
	add := func(s subnet, network string, options []option, lifetime *uint32, shared lookup) error {
		s.network = network
		p, err := netip.ParsePrefix(s.Subnet)
		if err != nil || !p.Addr().Is4() {
			return formatError{fmt.Sprintf("subnet %q is not valid", s.Subnet), fmt.Sprintf("étendue « %s » incorrecte", s.Subnet)}
		}
		s.prefix = p.Masked()
		if s.ID != nil && *s.ID == 0 {
			s.ID = nil // up to 2.4, 0 asks Kea to choose the number
		}
		for _, pool := range s.Pools {
			r, err := parsePool(pool.Pool)
			if err != nil {
				return err
			}
			s.pools = append(s.pools, r)
		}
		s.gateway = c.gateway(&s, options)
		s.lifetime = first(uint32(defaultLifetime), s.ValidLifetime, lifetime, c.ValidLifetime)
		s.useGlobal = first(false, s.global(), shared.global(), c.global())
		s.useOwn = first(true, s.inSubnet(), shared.inSubnet(), c.inSubnet())
		c.subnets = append(c.subnets, s)
		return nil
	}
	for _, s := range c.Subnets {
		if err := add(s, "", nil, nil, lookup{}); err != nil {
			return err
		}
	}
	for _, n := range c.SharedNetworks {
		for _, s := range n.Subnets {
			if err := add(s, n.Name, n.Options, n.ValidLifetime, n.lookup); err != nil {
				return err
			}
		}
	}
	return nil
}

// gateway is the one that every device of the subnet receives, or nothing when
// it depends on its pool or on its class. The order is that of "Client
// Classification" in the Kea Administrator Reference Manual: pool, subnet,
// shared network, classes, then all networks.
func (c *config) gateway(s *subnet, network []option) string {
	value, depends := "", false
	for _, list := range [][]option{s.Options, network} {
		if value == "" && !depends {
			value, depends = routers(list)
		}
	}
	if value == "" && !depends {
		for _, k := range c.Classes {
			if v, some := routers(k.Options); v != "" || some {
				depends = true
			}
		}
		if !depends {
			value, depends = routers(c.Options)
		}
	}
	for _, p := range s.Pools {
		if v, some := routers(p.Options); some || v != "" && v != value {
			depends = true
		}
	}
	if depends {
		return ""
	}
	return value
}

// routers gives the value set at one level, and tells whether it is only for
// some devices. The flag "never-send" does not count: Kea sends the gateway
// all the same, see appendBasicOptions in src/bin/dhcp4/dhcp4_srv.cc.
func routers(options []option) (value string, depends bool) {
	for _, o := range options {
		if o.Space != "" && o.Space != "dhcp4" || o.Name != "routers" && (o.Code == nil || *o.Code != 3) {
			continue
		}
		if len(o.Classes) > 0 || o.Data == "" {
			return "", true
		}
		return o.Data, false
	}
	return "", false
}

// parsePool reads "192.0.2.10 - 192.0.2.20" or "192.0.2.128/26".
func parsePool(s string) (addrRange, error) {
	bad := formatError{fmt.Sprintf("pool %q is not valid", s), fmt.Sprintf("plage « %s » incorrecte", s)}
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
