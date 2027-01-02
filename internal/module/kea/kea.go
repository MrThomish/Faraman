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
	"os"
	"path/filepath"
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
			return nil, formatError{"no lease file", "pas de fichier de baux"}
		}
		if db.Name != "" && !sameFile(db.Name, r.LeaseFile) {
			doc.Status = contract.StatusPartial
			doc.Messages = append(doc.Messages, contract.Text{
				"en": fmt.Sprintf("Kea writes its leases to %s, but the agent reads %s, so they may be old. Correct lease_file in the configuration of the agent.", db.Name, r.LeaseFile),
				"fr": fmt.Sprintf("Kea écrit ses baux dans %s, mais l’agent lit %s : ils sont peut-être anciens. Le réglage lease_file de l’agent est à corriger.", db.Name, r.LeaseFile),
			})
		}
	}
	set, err := readLeases(ctx, r.LeaseFile)
	if err != nil {
		doc.Messages = append(doc.Messages, explain(r.LeaseFile, err))
		return nil, err
	}
	if set.skipped > 0 {
		doc.Status = contract.StatusPartial
		said := contract.Text{
			"en": fmt.Sprintf("%d unreadable lines of the lease file were left out.", set.skipped),
			"fr": fmt.Sprintf("%d lignes illisibles du fichier de baux ont été écartées.", set.skipped),
		}
		if set.skipped == 1 {
			said = contract.Text{"en": "One unreadable line of the lease file was left out.", "fr": "Une ligne illisible du fichier de baux a été écartée."}
		}
		doc.Messages = append(doc.Messages, said)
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
	var f formatError
	if errors.As(err, &f) {
		return contract.Text{
			"en": fmt.Sprintf("The content of %s is not recognised: %s.", path, f.en),
			"fr": fmt.Sprintf("Le contenu de %s n’est pas reconnu : %s.", path, f.fr),
		}
	}
	return module.FileError(path, err)
}

// sameFile compares the file named in the configuration of Kea with the one
// that is read. Kea can name it without its folder.
func sameFile(named, read string) bool {
	if !filepath.IsAbs(named) {
		return filepath.Base(named) == filepath.Base(read)
	}
	if filepath.Clean(named) == filepath.Clean(read) {
		return true
	}
	a, err1 := os.Stat(named)
	b, err2 := os.Stat(read)
	return err1 == nil && err2 == nil && os.SameFile(a, b)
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
			"en": "Usage compares the addresses in use inside the pools with the size of the pools. The gateway is not given when it depends on the pool or on the class of the device. Leases that never expire have no lease time.",
			"fr": "L’occupation compare les adresses utilisées dans les plages à la taille des plages. La passerelle n’est pas donnée quand elle dépend de la plage ou de la classe de la machine. Les baux sans expiration n’ont pas de durée.",
		},
		Columns: []contract.Column{
			{ID: "subnet", Type: contract.TypeText, Search: true, Title: contract.Text{"en": "Subnet", "fr": "Étendue"}},
			{ID: "id", Type: contract.TypeText, Title: contract.Text{"en": "Identifier", "fr": "Identifiant"}},
			{ID: "pools", Type: contract.TypeText, Title: contract.Text{"en": "Pools", "fr": "Plages"}},
			{ID: "gateway", Type: contract.TypeText, Search: true, Title: contract.Text{"en": "Gateway", "fr": "Passerelle"}},
			{ID: "size", Type: contract.TypeNumber, Title: contract.Text{"en": "Pool size", "fr": "Taille des plages"}},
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
		if s.lifetime != infinite {
			row[7] = strconv.FormatUint(uint64(s.lifetime), 10)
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
		Device: &contract.Device{Name: "name", Brief: []string{"state", "expires"},
			Holds: &contract.Holds{Address: "ip", State: "state", While: []string{"active", "permanent"}, Since: "start"}},
	}
	var reserved *reservations
	if c != nil {
		reserved = c.reservations()
		v.Note = contract.Text{
			"en": "The reservation compares the address and the device with those of the configuration. It is not known when the reservation names the device in a way that the lease file does not hold.",
			"fr": "La réservation compare l’adresse et la machine à celles de la configuration. Elle n’est pas connue quand la réservation désigne la machine d’une façon absente du fichier de baux.",
		}
		v.Columns = append(v.Columns, contract.Column{
			ID: "reserved", Type: contract.TypeState, Title: contract.Text{"en": "Reservation", "fr": "Réservation"},
			States: map[string]contract.State{
				"yes":    {Tone: contract.ToneNeutral, Label: contract.Text{"en": "Reserved", "fr": "Réservée"}},
				"no":     {Tone: contract.ToneNeutral, Label: contract.Text{"en": "Dynamic", "fr": "Dynamique"}},
				"device": {Tone: contract.ToneNeutral, Label: contract.Text{"en": "Dynamic, device has a reservation without address", "fr": "Dynamique, la machine a une réservation sans adresse"}},
				"moved":  {Tone: contract.ToneNeutral, Label: contract.Text{"en": "Another address is reserved for this device", "fr": "Une autre adresse est réservée à cette machine"}},
				"other":  {Tone: contract.ToneWarning, Label: contract.Text{"en": "Reserved for another device", "fr": "Réservée à une autre machine"}},
			},
		})
		v.Device.Brief = []string{"state", "reserved", "expires"}
	}
	for _, l := range set.sorted() {
		subnetName := ""
		var s *subnet
		if c != nil {
			if s = c.find(l.subnet, l.addr); s != nil {
				subnetName = s.prefix.String()
			}
		}
		row := []string{l.addr.String(), l.name, l.mac, leaseState(l, now),
			l.expires.Format(time.RFC3339), l.start.Format(time.RFC3339), subnetName}
		if l.infinite {
			row[4] = ""
		}
		if c != nil {
			row = append(row, reserved.of(l, s))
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

func optionsView(c *config) contract.View {
	v := contract.View{
		ID: "options", Kind: contract.KindTable,
		Title: contract.Text{"en": "Options", "fr": "Options"},
		Note: contract.Text{
			"en": "When an option is set at several levels, the most precise one wins: reservation, pool, subnet, shared network, client class, then all networks.",
			"fr": "Quand une option est définie à plusieurs niveaux, le plus précis l’emporte : réservation, plage, étendue, réseau partagé, classe de clients, puis tous les réseaux.",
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
			where := scope
			if len(o.Classes) > 0 {
				where = strings.TrimSpace(scope + " (" + strings.Join(o.Classes, ", ") + ")")
			}
			row := []string{name, "", o.Data, level, where}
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
	for _, h := range c.reservations().list {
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
