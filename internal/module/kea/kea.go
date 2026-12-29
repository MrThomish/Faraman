// Package kea reads the configuration and the lease files of a Kea DHCPv4
// server.
//
// The control socket of Kea is deliberately not used: it also accepts
// commands that change the service, and Faraman must never be able to.
package kea

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/module"
)

type settings struct {
	ConfigFile string `json:"config_file"`
	LeaseFile  string `json:"lease_file"`
}

type reader struct {
	settings
	now func() time.Time
}

// New builds the module from its settings.
func New(raw json.RawMessage) (module.Module, error) {
	s := settings{
		ConfigFile: "/etc/kea/kea-dhcp4.conf",
		LeaseFile:  "/var/lib/kea/kea-leases4.csv",
	}
	if err := module.DecodeSettings(raw, &s); err != nil {
		return nil, err
	}
	if s.ConfigFile == "" || s.LeaseFile == "" {
		return nil, errors.New("config_file and lease_file cannot be empty")
	}
	return &reader{settings: s, now: time.Now}, nil
}

// Read implements module.Module.
func (r *reader) Read(ctx context.Context) contract.Document {
	doc := contract.Document{
		Title:   contract.Text{"en": "DHCP (Kea)", "fr": "DHCP (Kea)"},
		Service: contract.Service{Name: "Kea DHCPv4"},
		ReadAt:  r.now().UTC(),
		Status:  contract.StatusOK,
	}
	conf, confErr := readConfig(r.ConfigFile)
	if confErr != nil {
		doc.Messages = append(doc.Messages, explain(r.ConfigFile, confErr))
	}
	set, leaseErr := r.leases(ctx, conf, &doc)
	switch {
	case confErr != nil && leaseErr != nil:
		doc.Status = contract.StatusUnavailable
		if isFormat(confErr) || isFormat(leaseErr) {
			doc.Status = contract.StatusUnsupported
		}
		return doc
	case confErr != nil || leaseErr != nil:
		doc.Status = contract.StatusPartial
	}
	if conf != nil && (present(conf.HostsDatabase) || present(conf.HostsDatabases)) {
		doc.Status = contract.StatusPartial
		doc.Messages = append(doc.Messages, contract.Text{
			"en": "Kea also keeps reservations in a database, which Faraman does not read.",
			"fr": "Kea garde aussi des réservations dans une base de données, que Faraman ne lit pas.",
		})
	}
	if conf != nil && present(conf.ConfigControl) {
		doc.Status = contract.StatusPartial
		doc.Messages = append(doc.Messages, contract.Text{
			"en": "Part of the Kea configuration comes from a database, which Faraman does not read.",
			"fr": "Une partie de la configuration de Kea vient d’une base de données, que Faraman ne lit pas.",
		})
	}
	if conf != nil {
		doc.Views = append(doc.Views, subnetsView(conf, set, doc.ReadAt))
	}
	if set != nil {
		if !set.modified.IsZero() {
			modified := set.modified.UTC().Truncate(time.Second)
			doc.DataAt = &modified
		}
		doc.Views = append(doc.Views, leasesView(conf, set, doc.ReadAt))
	}
	if conf != nil {
		doc.Views = append(doc.Views, reservationsView(conf, set, doc.ReadAt), optionsView(conf))
	}
	return doc
}

func (r *reader) leases(ctx context.Context, conf *config, doc *contract.Document) (*leaseSet, error) {
	if conf != nil && conf.LeaseDatabase != nil {
		db := conf.LeaseDatabase
		if db.Type != "" && db.Type != "memfile" || db.Persist != nil && !*db.Persist {
			doc.Messages = append(doc.Messages, contract.Text{
				"en": "Kea does not write its leases to a file, so Faraman cannot show them.",
				"fr": "Kea n’écrit pas ses baux dans un fichier : Faraman ne peut pas les afficher.",
			})
			return nil, formatError{"no lease file"}
		}
	}
	set, err := readLeases(ctx, r.LeaseFile)
	if err != nil {
		doc.Messages = append(doc.Messages, explain(r.LeaseFile, err))
		return nil, err
	}
	if set.skipped > 0 {
		doc.Status = contract.StatusPartial
		doc.Messages = append(doc.Messages, contract.Text{
			"en": fmt.Sprintf("%d unreadable line(s) of the lease file were left out.", set.skipped),
			"fr": fmt.Sprintf("%d ligne(s) illisible(s) du fichier de baux ont été écartées.", set.skipped),
		})
	}
	if set.extra {
		doc.Status = contract.StatusPartial
		doc.Messages = append(doc.Messages, contract.Text{
			"en": "The lease file has columns that this version of Faraman does not know. They are not shown.",
			"fr": "Le fichier de baux contient des colonnes que cette version de Faraman ne connaît pas. Elles ne sont pas affichées.",
		})
	}
	return set, nil
}

func isFormat(err error) bool {
	var f formatError
	return errors.As(err, &f)
}

func explain(path string, err error) contract.Text {
	if isFormat(err) {
		return contract.Text{
			"en": fmt.Sprintf("The content of %s is not recognised: %s.", path, err),
			"fr": fmt.Sprintf("Le contenu de %s n’est pas reconnu (%s).", path, err),
		}
	}
	return module.FileError(path, err)
}

// present tells whether a database setting is really filled in.
func present(raw json.RawMessage) bool {
	switch strings.Join(strings.Fields(string(raw)), "") {
	case "", "null", "{}", "[]":
		return false
	}
	return true
}

func leaseState(l lease, now time.Time) string {
	switch l.state {
	case stateDefault:
		switch {
		case l.infinite:
			return "permanent"
		case l.expires.After(now):
			return "active"
		}
		return "expired"
	case stateDeclined:
		return "declined"
	case stateExpired:
		return "expired"
	case stateReleased:
		return "released"
	}
	return "unknown"
}

func holds(l lease, now time.Time) bool {
	switch leaseState(l, now) {
	case "active", "permanent":
		return true
	case "declined":
		return l.expires.After(now)
	}
	return false
}

var leaseStates = map[string]contract.State{
	"active":    {Tone: contract.ToneGood, Label: contract.Text{"en": "Active", "fr": "Actif"}},
	"permanent": {Tone: contract.ToneGood, Label: contract.Text{"en": "Active, never expires", "fr": "Actif, sans expiration"}},
	"expired":   {Tone: contract.ToneNeutral, Label: contract.Text{"en": "Expired", "fr": "Expiré"}},
	"released":  {Tone: contract.ToneNeutral, Label: contract.Text{"en": "Released", "fr": "Libéré"}},
	"declined":  {Tone: contract.ToneBad, Label: contract.Text{"en": "Address conflict", "fr": "Conflit d’adresse"}},
	"unknown":   {Tone: contract.ToneWarning, Label: contract.Text{"en": "Unknown state", "fr": "État non reconnu"}},
}

func subnetsView(c *config, set *leaseSet, now time.Time) contract.View {
	v := contract.View{
		ID: "subnets", Kind: contract.KindTable,
		Title: contract.Text{"en": "Subnets", "fr": "Étendues"},
		Note: contract.Text{
			"en": "Usage compares the addresses in use inside the pools with the size of the pools.",
			"fr": "L’occupation compare les adresses utilisées dans les plages à la taille des plages.",
		},
		Columns: []contract.Column{
			{ID: "subnet", Type: contract.TypeText, Search: true, Title: contract.Text{"en": "Subnet", "fr": "Étendue"}},
			{ID: "id", Type: contract.TypeNumber, Title: contract.Text{"en": "Identifier", "fr": "Identifiant"}},
			{ID: "pools", Type: contract.TypeText, Title: contract.Text{"en": "Pools", "fr": "Plages"}},
			{ID: "gateway", Type: contract.TypeText, Search: true, Title: contract.Text{"en": "Gateway", "fr": "Passerelle"}},
			{ID: "size", Type: contract.TypeNumber, Title: contract.Text{"en": "Pool size", "fr": "Taille"}},
			{ID: "used", Type: contract.TypeNumber, Title: contract.Text{"en": "In use", "fr": "Utilisées"}},
			{ID: "usage", Type: contract.TypePercent, Title: contract.Text{"en": "Usage", "fr": "Occupation"}},
			{ID: "lifetime", Type: contract.TypeDuration, Title: contract.Text{"en": "Lease time", "fr": "Durée des baux"}},
		},
		Rows: [][]string{},
	}
	if len(c.SharedNetworks) > 0 {
		v.Columns = append(v.Columns, contract.Column{ID: "network", Type: contract.TypeText, Title: contract.Text{"en": "Shared network", "fr": "Réseau partagé"}})
	}
	used := map[*subnet]uint64{}
	if set != nil {
		for _, l := range set.leases {
			s := c.find(l.subnet, l.addr)
			if s == nil || !holds(l, now) {
				continue
			}
			for _, p := range s.pools {
				if p.contains(l.addr) {
					used[s]++
					break
				}
			}
		}
	}
	for i := range c.subnets {
		s := &c.subnets[i]
		var pools []string
		var size uint64
		for _, p := range s.pools {
			pools = append(pools, p.first.String()+" – "+p.last.String())
			size += p.size()
		}
		row := []string{s.prefix.String(), "", strings.Join(pools, ", "), s.gateway,
			strconv.FormatUint(size, 10), "", "", ""}
		if s.ID != nil {
			row[1] = strconv.FormatUint(uint64(*s.ID), 10)
		}
		if set != nil {
			row[5] = strconv.FormatUint(used[s], 10)
			if size > 0 {
				row[6] = strconv.FormatUint(min(100, (used[s]*100+size/2)/size), 10)
			}
		}
		if s.lifetime != nil {
			row[7] = strconv.FormatUint(uint64(*s.lifetime), 10)
		}
		if len(c.SharedNetworks) > 0 {
			row = append(row, s.network)
		}
		v.Rows = append(v.Rows, row)
	}
	return v
}

func leasesView(c *config, set *leaseSet, now time.Time) contract.View {
	v := contract.View{
		ID: "leases", Kind: contract.KindTable,
		Title: contract.Text{"en": "Leases", "fr": "Baux"},
		Columns: []contract.Column{
			{ID: "ip", Type: contract.TypeIP, Search: true, Title: contract.Text{"en": "Address", "fr": "Adresse"}},
			{ID: "name", Type: contract.TypeText, Search: true, Title: contract.Text{"en": "Name", "fr": "Nom"}},
			{ID: "mac", Type: contract.TypeMAC, Search: true, Title: contract.Text{"en": "MAC address", "fr": "Adresse MAC"}},
			{ID: "state", Type: contract.TypeState, Title: contract.Text{"en": "State", "fr": "État"}, States: leaseStates},
			{ID: "expires", Type: contract.TypeTime, Title: contract.Text{"en": "Expires", "fr": "Expiration"}},
			{ID: "start", Type: contract.TypeTime, Title: contract.Text{"en": "Renewed", "fr": "Renouvelé"}},
			{ID: "subnet", Type: contract.TypeText, Title: contract.Text{"en": "Subnet", "fr": "Étendue"}},
		},
		Rows: [][]string{},
	}
	var reserved map[string]bool
	if c != nil {
		reserved = map[string]bool{}
		for _, r := range c.reservations() {
			if r.addr.IsValid() {
				reserved[r.addr.String()] = true
			}
			if r.mac != "" {
				reserved[r.scope+" "+r.mac] = true
			}
		}
		v.Columns = append(v.Columns, contract.Column{
			ID: "reserved", Type: contract.TypeState, Title: contract.Text{"en": "Reservation", "fr": "Réservation"},
			States: map[string]contract.State{
				"yes": {Tone: contract.ToneNeutral, Label: contract.Text{"en": "Reserved", "fr": "Réservée"}},
				"no":  {Tone: contract.ToneNeutral, Label: contract.Text{"en": "Dynamic", "fr": "Dynamique"}},
			},
		})
	}
	for _, l := range set.sorted() {
		subnetName := ""
		if c != nil {
			if s := c.find(l.subnet, l.addr); s != nil {
				subnetName = s.prefix.String()
			}
		}
		row := []string{l.addr.String(), l.name, l.mac, leaseState(l, now),
			l.expires.Format(time.RFC3339), l.start.Format(time.RFC3339), subnetName}
		if l.infinite {
			row[4] = ""
		}
		if c != nil {
			kind := "no"
			if reserved[l.addr.String()] || l.mac != "" && (reserved[subnetName+" "+l.mac] || reserved[" "+l.mac]) {
				kind = "yes"
			}
			row = append(row, kind)
		}
		v.Rows = append(v.Rows, row)
	}
	return v
}

func (set *leaseSet) sorted() []lease {
	list := make([]lease, 0, len(set.leases))
	for _, l := range set.leases {
		list = append(list, l)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].addr.Less(list[j].addr) })
	return list
}

type host struct {
	reservation
	addr  netip.Addr
	mac   string
	scope string // subnet, or empty for a global reservation
}

func (c *config) reservations() []host {
	var out []host
	add := func(list []reservation, scope string) {
		for _, r := range list {
			h := host{reservation: r, scope: scope}
			h.addr, _ = netip.ParseAddr(r.Address)
			h.mac, _ = normalMAC(r.MAC)
			out = append(out, h)
		}
	}
	add(c.Reservations, "")
	for _, s := range c.subnets {
		add(s.Reservations, s.prefix.String())
	}
	return out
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
		Rows: [][]string{},
	}
	if set != nil {
		v.Columns = append(v.Columns, contract.Column{
			ID: "lease", Type: contract.TypeState, Title: contract.Text{"en": "Current lease", "fr": "Bail en cours"},
			States: map[string]contract.State{
				"yes": {Tone: contract.ToneGood, Label: contract.Text{"en": "Active", "fr": "Actif"}},
				"no":  {Tone: contract.ToneNeutral, Label: contract.Text{"en": "None", "fr": "Aucun"}},
			},
		})
	}
	for _, h := range c.reservations() {
		row := []string{h.Hostname, "", h.mac, "", h.scope}
		if h.addr.IsValid() {
			row[1] = h.addr.String()
		}
		for _, id := range [][2]string{{"client-id", h.ClientID}, {"duid", h.DUID}, {"circuit-id", h.CircuitID}, {"flex-id", h.FlexID}} {
			if id[1] != "" {
				row[3] = id[0] + " " + id[1]
			}
		}
		if set != nil {
			row = append(row, "no")
			if h.addr.IsValid() {
				if l, ok := set.leases[h.addr]; ok && leaseState(l, now) != "declined" && holds(l, now) {
					row[5] = "yes"
				}
			} else if h.mac != "" {
				for _, l := range set.leases {
					if l.mac == h.mac && holds(l, now) {
						row[5] = "yes"
						break
					}
				}
			}
		}
		v.Rows = append(v.Rows, row)
	}
	return v
}

func optionsView(c *config) contract.View {
	v := contract.View{
		ID: "options", Kind: contract.KindTable,
		Title: contract.Text{"en": "Options", "fr": "Options"},
		Note: contract.Text{
			"en": "When an option is set at several levels, the most precise one wins: reservation, pool, subnet, shared network, then all networks.",
			"fr": "Quand une option est définie à plusieurs niveaux, le plus précis l’emporte : réservation, plage, étendue, réseau partagé, puis tous les réseaux.",
		},
		Columns: []contract.Column{
			{ID: "name", Type: contract.TypeText, Search: true, Title: contract.Text{"en": "Option", "fr": "Option"}},
			{ID: "code", Type: contract.TypeNumber, Title: contract.Text{"en": "Code", "fr": "Code"}},
			{ID: "value", Type: contract.TypeText, Search: true, Title: contract.Text{"en": "Value", "fr": "Valeur"}},
			{ID: "level", Type: contract.TypeState, Title: contract.Text{"en": "Level", "fr": "Niveau"}, States: map[string]contract.State{
				"global":      {Tone: contract.ToneNeutral, Label: contract.Text{"en": "All networks", "fr": "Tous les réseaux"}},
				"network":     {Tone: contract.ToneNeutral, Label: contract.Text{"en": "Shared network", "fr": "Réseau partagé"}},
				"subnet":      {Tone: contract.ToneNeutral, Label: contract.Text{"en": "Subnet", "fr": "Étendue"}},
				"pool":        {Tone: contract.ToneNeutral, Label: contract.Text{"en": "Pool", "fr": "Plage"}},
				"reservation": {Tone: contract.ToneNeutral, Label: contract.Text{"en": "Reservation", "fr": "Réservation"}},
				"class":       {Tone: contract.ToneNeutral, Label: contract.Text{"en": "Client class", "fr": "Classe de clients"}},
			}},
			{ID: "scope", Type: contract.TypeText, Title: contract.Text{"en": "Applies to", "fr": "S’applique à"}},
		},
		Rows: [][]string{},
	}
	add := func(list []option, level, scope string) {
		for _, o := range list {
			name, code := o.Name, o.Code
			// Codes of vendor options have another meaning.
			standard := o.Space == "" || o.Space == "dhcp4"
			if name == "" && code != nil && standard {
				name = optionNames[*code]
			}
			if code == nil && standard {
				for n, known := range optionNames {
					if known == name {
						code = &n
					}
				}
			}
			row := []string{name, "", o.Data, level, scope}
			if code != nil {
				row[1] = strconv.FormatUint(uint64(*code), 10)
			}
			if name == "" {
				row[0] = strings.TrimSpace("option " + row[1])
			}
			if !standard {
				row[0] += " (" + o.Space + ")"
			}
			v.Rows = append(v.Rows, row)
		}
	}
	add(c.Options, "global", "")
	for _, n := range c.SharedNetworks {
		add(n.Options, "network", n.Name)
	}
	for _, s := range c.subnets {
		add(s.Options, "subnet", s.prefix.String())
		for i, p := range s.Pools {
			add(p.Options, "pool", s.pools[i].first.String()+" – "+s.pools[i].last.String())
		}
	}
	for _, h := range c.reservations() {
		scope := h.Hostname
		if scope == "" {
			scope = h.Address
		}
		add(h.Options, "reservation", scope)
	}
	for _, k := range c.Classes {
		add(k.Options, "class", k.Name)
	}
	return v
}
