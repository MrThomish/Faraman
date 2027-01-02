package kea

import (
	"net/netip"
	"strings"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
)

// host is a reservation, with what a lease can be compared with.
type host struct {
	reservation
	addr netip.Addr
	// mac, client and duid are the bytes that name the device, in hexadecimal.
	// Kea also knows a device by its place, which the lease file does not hold.
	mac, client, duid string
	// subnet is nil for a reservation written for all the networks.
	subnet *subnet
}

// match says whether a lease belongs to the device of a reservation.
type match int

const (
	unknown match = iota // the lease file does not hold what names the device
	same
	different
)

func (h *host) match(l lease) match {
	compare := func(wanted, given string) match {
		switch given {
		case "":
			return unknown // Kea can be told not to keep it, and a declined lease has none
		case wanted:
			return same
		}
		return different
	}
	switch {
	case h.mac != "":
		return compare(h.mac, strings.ReplaceAll(l.mac, ":", ""))
	case h.client != "":
		return compare(h.client, l.client)
	case h.duid != "":
		// A device that gives its DUID puts it after a type, 255, and a number
		// of four bytes: RFC 4361, section 6.1.
		if len(l.client) > 10 && strings.HasPrefix(l.client, "ff") {
			return compare(h.duid, l.client[10:])
		}
		return compare(h.duid, l.client)
	}
	return unknown
}

// uses tells whether Kea looks at this reservation for a device of a subnet.
func (h *host) uses(s *subnet) bool {
	if h.subnet == nil {
		return s.useGlobal
	}
	return h.subnet == s && s.useOwn
}

// near tells whether the device of a reservation can also be in this subnet:
// Kea moves devices between the subnets of a shared network.
func (h *host) near(s *subnet) bool {
	return h.uses(s) || h.subnet != nil && h.subnet.useOwn && s.network != "" && h.subnet.network == s.network
}

// reservations are those of the configuration, by what is searched in them.
type reservations struct {
	list     []host
	byAddr   map[netip.Addr][]*host
	byDevice map[string][]*host
}

func (c *config) reservations() *reservations {
	all := &reservations{byAddr: map[netip.Addr][]*host{}, byDevice: map[string][]*host{}}
	add := func(list []reservation, s *subnet) {
		for _, r := range list {
			h := host{reservation: r, subnet: s}
			h.addr, _ = netip.ParseAddr(r.Address)
			h.mac, _ = identifier(r.MAC)
			h.client, _ = identifier(r.ClientID)
			h.duid, _ = identifier(r.DUID)
			all.list = append(all.list, h)
		}
	}
	add(c.Reservations, nil)
	for i := range c.subnets {
		add(c.subnets[i].Reservations, &c.subnets[i])
	}
	for i := range all.list {
		h := &all.list[i]
		if h.addr.IsValid() {
			all.byAddr[h.addr] = append(all.byAddr[h.addr], h)
		}
		for _, key := range h.keys() {
			all.byDevice[key] = append(all.byDevice[key], h)
		}
	}
	return all
}

func (h *host) keys() (keys []string) {
	for kind, id := range map[string]string{"mac ": h.mac, "client ": h.client, "duid ": h.duid} {
		if id != "" {
			keys = append(keys, kind+id)
		}
	}
	return keys
}

// keys are those that the reservation of the device of a lease can have.
func (l lease) keys() (keys []string) {
	if l.mac != "" {
		keys = append(keys, "mac "+strings.ReplaceAll(l.mac, ":", ""))
	}
	if l.client != "" {
		keys = append(keys, "client "+l.client)
	}
	if len(l.client) > 10 && strings.HasPrefix(l.client, "ff") {
		keys = append(keys, "duid "+l.client[10:])
	}
	return keys
}

// of is a key of the column "reserved" of the leases, or nothing when it is
// not known.
func (all *reservations) of(l lease, s *subnet) string {
	if s == nil {
		return "" // the configuration says nothing about its subnet
	}
	state := ""
	for _, h := range all.byAddr[l.addr] {
		if !h.uses(s) {
			continue
		}
		switch h.match(l) {
		case same:
			return "yes"
		case different:
			state = "other"
		case unknown:
			return ""
		}
	}
	if state != "" {
		return state
	}
	state = "no"
	for _, key := range l.keys() {
		for _, h := range all.byDevice[key] {
			switch {
			case !h.near(s):
			case h.addr.IsValid():
				return "moved"
			case h.uses(s):
				state = "device"
			}
		}
	}
	return state
}

func reservationsView(c *config, set *leaseSet, now time.Time) contract.View {
	v := contract.View{
		ID: "reservations", Kind: contract.KindTable,
		Title: contract.Text{"en": "Reservations", "fr": "Réservations"},
		Columns: []contract.Column{
			{ID: "name", Type: contract.TypeText, Search: true, Title: contract.Text{"en": "Name", "fr": "Nom"}},
			{ID: "ip", Type: contract.TypeIP, Search: true, Title: contract.Text{"en": "Reserved address", "fr": "Adresse réservée"}},
			{ID: "mac", Type: contract.TypeMAC, Search: true, Title: contract.Text{"en": "MAC address", "fr": "Adresse MAC"}},
			{ID: "other", Type: contract.TypeText, Search: true, Title: contract.Text{"en": "Other identifier", "fr": "Autre identifiant"}},
			{ID: "subnet", Type: contract.TypeText, Title: contract.Text{"en": "Subnet", "fr": "Étendue"}},
		},
		Rows:   [][]string{},
		Device: &contract.Device{Name: "name", Brief: []string{"ip"}},
	}
	all := c.reservations()
	var held *holders
	if set != nil {
		held = set.holders(c, now)
		v.Note = contract.Text{
			"en": "The lease is that of the reserved device. It is not known when the reservation names the device in a way that the lease file does not hold.",
			"fr": "Le bail est celui de la machine de la réservation. Il n’est pas connu quand la réservation désigne la machine d’une façon absente du fichier de baux.",
		}
		v.Columns = append(v.Columns, contract.Column{
			ID: "lease", Type: contract.TypeState, Title: contract.Text{"en": "Current lease", "fr": "Bail en cours"},
			States: map[string]contract.State{
				"yes":      {Tone: contract.ToneGood, Label: contract.Text{"en": "Active", "fr": "Actif"}},
				"no":       {Tone: contract.ToneNeutral, Label: contract.Text{"en": "None", "fr": "Aucun"}},
				"moved":    {Tone: contract.ToneNeutral, Label: contract.Text{"en": "Active, with another address", "fr": "Actif, avec une autre adresse"}},
				"other":    {Tone: contract.ToneWarning, Label: contract.Text{"en": "Address held by another device", "fr": "Adresse tenue par une autre machine"}},
				"conflict": leaseStates["declined"],
				"unused":   {Tone: contract.ToneWarning, Label: contract.Text{"en": "Reservation not used by Kea", "fr": "Réservation non utilisée par Kea"}},
			},
		})
	}
	for i := range all.list {
		h := &all.list[i]
		// Empty when Kea does not read the address either.
		row := []string{h.Hostname, "", colons(h.mac), "", ""}
		if h.addr.IsValid() {
			row[1] = h.addr.String()
		}
		for _, id := range [][2]string{{"client-id", h.ClientID}, {"duid", h.DUID}, {"circuit-id", h.CircuitID}, {"flex-id", h.FlexID}} {
			if id[1] != "" {
				row[3] = id[0] + " " + id[1]
			}
		}
		if h.subnet != nil {
			row[4] = h.subnet.prefix.String()
		}
		if set != nil {
			row = append(row, held.of(h, c))
		}
		v.Rows = append(v.Rows, row)
	}
	return v
}

// holder is a lease that keeps an address busy, and its subnet.
type holder struct {
	lease
	subnet   *subnet
	declined bool
}

type holders struct {
	byAddr   map[netip.Addr]*holder
	byDevice map[string][]*holder
}

func (set *leaseSet) holders(c *config, now time.Time) *holders {
	out := &holders{byAddr: map[netip.Addr]*holder{}, byDevice: map[string][]*holder{}}
	for _, l := range set.leases {
		s := c.find(l.subnet, l.addr)
		if s == nil || !holds(l, now) {
			continue
		}
		one := &holder{lease: l, subnet: s, declined: leaseState(l, now) == "declined"}
		out.byAddr[l.addr] = one
		if one.declined {
			continue
		}
		for _, key := range l.keys() {
			out.byDevice[key] = append(out.byDevice[key], one)
		}
	}
	return out
}

// of is a key of the column "lease" of the reservations, or nothing when it is
// not known.
func (all *holders) of(h *host, c *config) string {
	used := false
	for i := range c.subnets {
		used = used || h.uses(&c.subnets[i])
	}
	if !used {
		return "unused"
	}
	state := "no"
	if one := all.byAddr[h.addr]; h.addr.IsValid() && one != nil && h.uses(one.subnet) {
		if one.declined {
			return "conflict"
		}
		switch h.match(one.lease) {
		case same:
			return "yes"
		case unknown:
			return ""
		case different:
			state = "other"
		}
	}
	keys := h.keys()
	if len(keys) == 0 {
		if state == "no" {
			return "" // its device can have a lease on another address
		}
		return state
	}
	for _, key := range keys {
		for _, one := range all.byDevice[key] {
			if !h.near(one.subnet) {
				continue
			}
			if !h.addr.IsValid() {
				if h.uses(one.subnet) {
					return "yes"
				}
				continue
			}
			if state == "no" {
				state = "moved"
			}
		}
	}
	return state
}
