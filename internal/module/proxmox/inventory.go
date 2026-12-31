package proxmox

import (
	"cmp"
	"encoding/json"
	"math"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// value is a text or a number: Perl, in which Proxmox VE is written, does not
// always tell one from the other.
type value string

func (v *value) UnmarshalJSON(b []byte) error {
	*v = value(text(b))
	return nil
}

// text returns a JSON text or number as text, and nothing for anything else.
func text(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	switch c := raw[0]; {
	case c == '"':
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return ""
		}
		return s
	case c == '-' || c >= '0' && c <= '9':
		return string(raw)
	case string(raw) == "true":
		return "1"
	}
	return ""
}

func (v value) float() (float64, bool) {
	f, err := strconv.ParseFloat(string(v), 64)
	return f, err == nil && f >= 0 && f <= math.MaxInt64/2
}

// whole returns a whole number, or nothing.
func (v value) whole() string {
	f, ok := v.float()
	if !ok || f != math.Trunc(f) {
		return ""
	}
	return strconv.FormatInt(int64(f), 10)
}

// size is a whole number for which zero means "not known".
func (v value) size() string {
	if n := v.whole(); n != "0" {
		return n
	}
	return ""
}

// share returns part / total as a percentage. The memory of a guest seen from
// the host can exceed what was given to it: the result stops at 100.
func share(part, total value) string {
	p, ok1 := part.float()
	t, ok2 := total.float()
	if !ok1 || !ok2 || t == 0 {
		return ""
	}
	return strconv.Itoa(int(math.Round(min(p/t, 1) * 100)))
}

// resource is a line of /cluster/resources. Only what is shown is decoded.
type resource struct {
	Type       value `json:"type"`
	Status     value `json:"status"`
	Node       value `json:"node"`
	Name       value `json:"name"`
	VMID       value `json:"vmid"`
	Template   value `json:"template"`
	Lock       value `json:"lock"`
	Tags       value `json:"tags"`
	Storage    value `json:"storage"`
	PluginType value `json:"plugintype"`
	Shared     value `json:"shared"`
	Content    value `json:"content"`
	CPU        value `json:"cpu"`
	MaxCPU     value `json:"maxcpu"`
	Mem        value `json:"mem"`
	MaxMem     value `json:"maxmem"`
	Disk       value `json:"disk"`
	MaxDisk    value `json:"maxdisk"`
	Uptime     value `json:"uptime"`
	HAState    value `json:"hastate"`
}

type guest struct {
	resource
	offline bool // its node does not answer
	read    bool // the settings below are known
	onBoot  bool
	created time.Time // empty when not known
	cards   []card
}

// highlyAvailable: the cluster decides where and when it runs, whatever the
// option "onboot" says.
func (g *guest) highlyAvailable() bool { return g.HAState != "" && g.HAState != "ignored" }

// label names a guest. Proxmox VE does not know the name of a guest that it
// has not measured recently.
func (g *guest) label() string {
	if g.Name != "" {
		return string(g.Name)
	}
	return string(g.VMID)
}

type inventory struct {
	guests  []*guest
	nodes   []resource
	storage []resource
	offline []string // names of the nodes that do not answer
}

// cluster tells whether the node is worth a column.
func (i *inventory) cluster() bool { return len(i.nodes) > 1 }

// sortOut separates the resources by type. Other types, such as pools, are
// ignored. It also counts the lines that lack what identifies them.
func sortOut(all []resource) (*inventory, int) {
	inv, skipped := &inventory{}, 0
	for _, r := range all {
		switch r.Type {
		case "qemu", "lxc":
			if r.VMID.size() == "" || r.Node == "" {
				skipped++
				continue
			}
			inv.guests = append(inv.guests, &guest{resource: r})
		case "node":
			if r.Node == "" {
				skipped++
				continue
			}
			inv.nodes = append(inv.nodes, r)
		case "storage":
			if r.Storage == "" || r.Node == "" {
				skipped++
				continue
			}
			inv.storage = append(inv.storage, r)
		}
	}
	slices.SortFunc(inv.guests, func(a, b *guest) int {
		x, _ := a.VMID.float()
		y, _ := b.VMID.float()
		return cmp.Compare(x, y)
	})
	slices.SortFunc(inv.nodes, func(a, b resource) int { return cmp.Compare(a.Node, b.Node) })
	slices.SortFunc(inv.storage, func(a, b resource) int {
		return cmp.Or(cmp.Compare(a.Storage, b.Storage), cmp.Compare(a.Node, b.Node))
	})
	inv.forgetOffline()
	return inv, skipped
}

// forgetOffline removes the state of what an offline node holds. Proxmox VE
// repeats the last one for 5 minutes, then says "unknown" itself: a machine
// that went down with its node would be shown as running in the meantime.
func (i *inventory) forgetOffline() {
	for _, n := range i.nodes {
		if n.Status == "offline" {
			i.offline = append(i.offline, string(n.Node))
		}
	}
	for _, g := range i.guests {
		if slices.Contains(i.offline, string(g.Node)) {
			g.Status, g.offline = "unknown", true
		}
	}
	for j := range i.storage {
		if s := &i.storage[j]; slices.Contains(i.offline, string(s.Node)) {
			s.Status, s.Disk = "unknown", ""
		}
	}
}

// card is a network card of a guest.
type card struct {
	number             int
	name               string // net0
	mac, bridge, vlan  string
	trunks             string // other VLANs that go through, "10;20-30"
	ip                 string // static address of a container
	firewall, unlinked bool
}

// on reads the options that are on or off, in the words of parse_boolean in
// PVE::JSONSchema.
func on(v string) bool {
	switch strings.ToLower(v) {
	case "1", "on", "yes", "true":
		return true
	}
	return false
}

var (
	cardName   = regexp.MustCompile(`^net(\d{1,2})$`)
	cardTrunks = regexp.MustCompile(`^\d+(-\d+)?(;\d+(-\d+)?)*$`)
)

// cards reads settings such as
//
//	virtio=02:00:5E:00:00:01,bridge=vmbr0,tag=20,firewall=1      (VM)
//	name=eth0,bridge=vmbr0,hwaddr=02:00:5E:00:00:02,ip=dhcp      (container)
func cards(kind string, config map[string]json.RawMessage) []card {
	var out []card
	for key, raw := range config {
		m := cardName.FindStringSubmatch(key)
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		c := card{number: n, name: key}
		for _, part := range strings.Split(text(raw), ",") {
			k, v, _ := strings.Cut(part, "=")
			switch {
			case k == "bridge":
				c.bridge = v
			case k == "tag":
				c.vlan = value(v).size()
			case k == "firewall":
				c.firewall = on(v)
			case k == "trunks":
				if cardTrunks.MatchString(v) {
					c.trunks = strings.ReplaceAll(v, ";", ", ")
				}
			case k == "link_down":
				c.unlinked = on(v)
			case k == "ip" && kind == "lxc":
				if p, err := netip.ParsePrefix(v); err == nil {
					c.ip = p.Addr().String()
				}
			// A VM has MODEL=ADDRESS, often but not always first.
			case k == "hwaddr", kind == "qemu":
				if mac, err := net.ParseMAC(v); err == nil {
					c.mac = mac.String()
				}
			}
		}
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b card) int { return cmp.Compare(a.number, b.number) })
	return out
}
