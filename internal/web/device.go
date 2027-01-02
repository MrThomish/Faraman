package web

import (
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/MrThomish/faraman/internal/collector"
	"github.com/MrThomish/faraman/internal/contract"
)

// The page of a device gathers what every service knows of it. Only the address
// of a network card identifies a device. An IP address does as long as a service
// says which card has it, and a name never does: what only has the same name is
// shown apart, as not certain.

type devicePage struct {
	Name       string // empty when no service gives one
	MAC        string // the one that was asked
	Kind       string // for the title of the window
	IPs, MACs  []string
	Blocks     []deviceBlock
	Unsure     []deviceBlock
	Incomplete string
}

func (p devicePage) title() string {
	if p.Name == "" {
		return p.Kind + " " + p.MAC
	}
	return p.Name + " – " + p.Kind
}

// deviceBlock is what one document says of the device. Its title is that of the
// first table that knows it.
type deviceBlock struct {
	Source, Title, Lang string
	Link                string
	Kept                string
	Before              bool // the address was seen before it was certainly that of the device
	Parts               [][]pair
}

type pair struct {
	Title, Lang string
	Cell        cell
}

func devicePath(mac string) string { return "/device?" + url.Values{"mac": {mac}}.Encode() }

// stale tells that a document could not be read again.
func stale(st *collector.State, d *collector.Document) bool {
	return d.Kept || st.Failure != collector.ReasonNone
}

// eachView goes through all the views, in the order of the menu.
func eachView(states []collector.State, do func(*collector.State, *collector.Document, *contract.View)) {
	for i := range states {
		for j := range states[i].Documents {
			d := &states[i].Documents[j]
			for k := range d.Views {
				do(&states[i], d, &d.Views[k])
			}
		}
	}
}

// cards gives the addresses of the cards of the device of a row, from its place
// in the view. It returns nil when the view never knows them.
func cards(v *contract.View) func(n int, row []string) []string {
	if besideRows(v) {
		return func(n int, _ []string) []string { return v.Device.MACs[n] }
	}
	i := slices.IndexFunc(v.Columns, func(c contract.Column) bool { return c.Type == contract.TypeMAC })
	if i < 0 {
		return nil
	}
	return func(_ int, row []string) []string {
		if row[i] == "" {
			return nil
		}
		return row[i : i+1]
	}
}

// besideRows tells that the addresses of the cards are not in the rows.
func besideRows(v *contract.View) bool { return v.Device != nil && v.Device.MACs != nil }

// holder is the device that has an IP address.
type holder struct {
	mac     string
	since   time.Time
	several bool // services do not agree, or read networks with the same addresses
}

// holders finds who has the given addresses now. What could not be read again
// does not count: the address may have changed hands since.
func holders(states []collector.State, wanted map[netip.Addr]bool) map[netip.Addr]holder {
	found := map[netip.Addr]holder{}
	if len(wanted) == 0 {
		return found
	}
	eachView(states, func(st *collector.State, d *collector.Document, v *contract.View) {
		of := cards(v)
		if v.Device == nil || v.Device.Holds == nil || of == nil || stale(st, d) {
			return
		}
		for n, row := range v.Rows {
			ip, since, ok := held(v, row)
			if !ok || !wanted[ip] {
				continue
			}
			for _, mac := range of(n, row) {
				h, known := found[ip]
				switch {
				case !known:
					h = holder{mac: mac, since: since}
				case h.mac != mac:
					h.several = true
				case since.Before(h.since):
					h.since = since
				}
				found[ip] = h
			}
		}
	})
	return found
}

// held gives the address that a row proves, and since when.
func held(v *contract.View, row []string) (ip netip.Addr, since time.Time, ok bool) {
	h := v.Device.Holds
	if !slices.Contains(h.While, row[v.Find(h.State)]) {
		return ip, since, false
	}
	ip, err1 := netip.ParseAddr(row[v.Find(h.Address)])
	since, err2 := time.Parse(time.RFC3339, row[v.Find(h.Since)])
	return ip, since, err1 == nil && err2 == nil
}

// used gives the address that a row is about, and when it was last seen. Without
// a date, nothing tells whose it was.
func used(v *contract.View, row []string) (ip netip.Addr, last time.Time, ok bool) {
	u := v.Device.Uses
	ip, err1 := netip.ParseAddr(row[v.Find(u.Address)])
	last, err2 := time.Parse(time.RFC3339, row[v.Find(u.Last)])
	return ip, last, err1 == nil && err2 == nil
}

// sameName compares names of devices. A service may add the domain that another
// one leaves out.
func sameName(a, b string) bool {
	a, b = fold(a), fold(b)
	if a == "" || b == "" {
		return false
	}
	x, domain1, _ := strings.Cut(a, ".")
	y, domain2, _ := strings.Cut(b, ".")
	return a == b || x == y && (domain1 == "" || domain2 == "")
}

func add(list []string, one string) []string {
	if one == "" || slices.Contains(list, one) {
		return list
	}
	return append(list, one)
}

// linkDevices makes a link of the cell that names each row of a table, when its
// device is known. The states are those that the reader may see.
func linkDevices(t *table, v *contract.View, states []collector.State) {
	macs := make([]string, len(t.raw))
	of := cards(v)
	switch {
	case of != nil:
		place := map[*string]int{} // the rows shown are those of the view, in another order
		if besideRows(v) {
			for n, row := range v.Rows {
				place[&row[0]] = n
			}
		}
		for i, row := range t.raw {
			if all := of(place[&row[0]], row); len(all) > 0 {
				macs[i] = all[0]
			}
		}
	case v.Device != nil && v.Device.Uses != nil:
		wanted := map[netip.Addr]bool{}
		for _, row := range t.raw {
			if ip, _, ok := used(v, row); ok {
				wanted[ip] = true
			}
		}
		found := holders(states, wanted)
		for i, row := range t.raw {
			if ip, _, ok := used(v, row); ok && !found[ip].several {
				macs[i] = found[ip].mac
			}
		}
	}
	for i, mac := range macs {
		if mac == "" {
			continue
		}
		// The first cell names the row, unless it is empty.
		if n := slices.IndexFunc(t.Rows[i], func(c cell) bool { return !c.Empty }); n >= 0 {
			t.Rows[i][n].Link = devicePath(mac)
		}
	}
}

// device shows one device, given by the address of one of its cards.
func (s *Server) device(w http.ResponseWriter, r *http.Request) {
	mac := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mac"))), "-", ":")
	if !contract.ValidMAC(mac) {
		s.message(w, r, http.StatusNotFound, "notfound")
		return
	}
	p := s.locale(r).gather(s.states(r), mac)
	status := http.StatusOK
	if len(p.Blocks) == 0 {
		status = http.StatusNotFound
	}
	s.render(w, r, status, "device", "device.title", p)
}

// match is the part of a view that is about the device.
type match struct {
	st   *collector.State
	d    *collector.Document
	v    *contract.View
	rows [][]string
	// before: see deviceBlock. query finds the rows in the whole table.
	before bool
	query  string
}

func (l locale) gather(states []collector.State, mac string) devicePage {
	p := devicePage{MAC: mac, Kind: l.T("device.title")}
	p.Incomplete = strings.Join(l.unread(states), ", ")

	// A machine with several cards is one device, whichever card was asked.
	eachView(states, func(_ *collector.State, _ *collector.Document, v *contract.View) {
		if of := cards(v); of != nil {
			for n, row := range v.Rows {
				if all := of(n, row); slices.Contains(all, mac) {
					for _, one := range all {
						p.MACs = add(p.MACs, one)
					}
				}
			}
		}
	})
	p.MACs = add(p.MACs, mac)
	// The cards of another machine are not its own, even if the two share one.
	own := func(all []string) bool {
		return slices.Contains(all, mac) ||
			len(all) > 0 && !slices.ContainsFunc(all, func(one string) bool { return !slices.Contains(p.MACs, one) })
	}
	var names []string
	var sure, unsure []match
	wanted := map[netip.Addr]bool{}
	eachView(states, func(st *collector.State, d *collector.Document, v *contract.View) {
		of := cards(v)
		if of == nil {
			return
		}
		m := match{st: st, d: d, v: v}
		for n, row := range v.Rows {
			if !own(of(n, row)) {
				continue
			}
			m.rows = append(m.rows, row)
			if v.Device == nil {
				continue
			}
			if v.Device.Name != "" {
				names = add(names, row[v.Find(v.Device.Name)])
			}
			if v.Device.Holds != nil && !stale(st, d) {
				if ip, _, ok := held(v, row); ok {
					p.IPs, wanted[ip] = add(p.IPs, ip.String()), true
				}
			}
		}
		if len(m.rows) > 0 {
			m.query = common(v, m.rows)
			sure = append(sure, m)
		}
	})
	if len(names) > 0 {
		p.Name = names[0]
	}
	found := holders(states, wanted)
	eachView(states, func(st *collector.State, d *collector.Document, v *contract.View) {
		if v.Device == nil || cards(v) != nil {
			return
		}
		for _, row := range v.Rows {
			if v.Device.Uses != nil {
				ip, last, ok := used(v, row)
				if h, known := found[ip]; ok && known && !h.several {
					sure = append(sure, match{st: st, d: d, v: v, rows: [][]string{row}, before: last.Before(h.since), query: ip.String()})
				}
			} else if v.Device.Name != "" {
				name := row[v.Find(v.Device.Name)]
				if slices.ContainsFunc(names, func(one string) bool { return sameName(one, name) }) {
					unsure = append(unsure, match{st: st, d: d, v: v, rows: [][]string{row}, query: name})
				}
			}
		}
	})
	p.Blocks = l.blocks(sure, &p)
	p.Unsure = l.blocks(unsure, nil)
	return p
}

// unread names the sources that are not fully read.
func (l locale) unread(states []collector.State) (names []string) {
	for i := range states {
		st := &states[i]
		if len(st.Documents) == 0 || slices.ContainsFunc(st.Documents, func(d collector.Document) bool { return l.health(st, &d).Status != string(contract.StatusOK) }) {
			names = append(names, st.Name)
		}
	}
	return names
}

// common is a text that finds rows in their table: the address of the card, or
// the cell that names them. It is empty when they have none in common.
func common(v *contract.View, rows [][]string) string {
	mac := slices.IndexFunc(v.Columns, func(c contract.Column) bool { return c.Type == contract.TypeMAC })
	for _, i := range []int{mac, 0} {
		if i >= 0 && !slices.ContainsFunc(rows, func(row []string) bool { return row[i] != rows[0][i] }) {
			return rows[0][i]
		}
	}
	return ""
}

// blocks puts together what each document says. With the page, what its top
// already tells is not repeated.
func (l locale) blocks(all []match, p *devicePage) (out []deviceBlock) {
	for i := 0; i < len(all); {
		first := all[i]
		b := deviceBlock{Source: first.st.Name, Link: viewPath(first.st.ID, first.d.ID, first.v.ID), Kept: l.health(first.st, first.d).Kept}
		b.Title, b.Lang = l.text(first.v.Title)
		if first.query != "" && first.v.Kind != contract.KindFacts {
			b.Link += "?" + url.Values{"q": {first.query}}.Encode()
		}
		for ; i < len(all) && all[i].d == first.d && all[i].before == first.before && (p != nil || all[i].v == first.v); i++ {
			m := all[i]
			if b.Kept != "" {
				m.v = old(m.v)
			}
			for _, row := range m.rows {
				part := l.part(m, row, p, m.v.ID != first.v.ID && len(first.rows) == 1)
				if m.v.ID != first.v.ID && len(first.rows) == 1 { // about the same thing
					b.Parts[0] = append(b.Parts[0], part...)
				} else {
					b.Parts = append(b.Parts, part)
				}
			}
		}
		b.Before = first.before
		out = append(out, b)
	}
	return out
}

// part is a row, with the columns that are worth reading here.
func (l locale) part(m match, row []string, p *devicePage, named bool) []pair {
	about := m.v.Device
	if about == nil {
		about = &contract.Device{}
	}
	alone := func(i int) bool {
		return !slices.ContainsFunc(m.rows, func(other []string) bool { return other[i] != row[i] })
	}
	told := func(i int) bool { // at the top of the page
		c := &m.v.Columns[i]
		switch {
		case p == nil || !alone(i):
			return false
		case c.ID == about.Name:
			return named || row[i] == p.Name
		case c.Type == contract.TypeMAC:
			return len(p.MACs) == 1
		case c.Type == contract.TypeIP:
			return len(p.IPs) == 1 && row[i] == p.IPs[0]
		}
		return false
	}
	var columns []int
	for i := range m.v.Columns {
		c := &m.v.Columns[i]
		names := c.ID == about.Name || c.Type == contract.TypeMAC || about.Holds != nil && c.ID == about.Holds.Address || about.Uses != nil && c.ID == about.Uses.Address
		if names || len(about.Brief) == 0 {
			columns = append(columns, i)
		}
	}
	for _, id := range about.Brief {
		if i := m.v.Find(id); !slices.Contains(columns, i) {
			columns = append(columns, i)
		}
	}
	var out []pair
	for _, i := range columns {
		c := &m.v.Columns[i]
		// A state that is not known is worth telling. Other empty cells are those
		// of a machine that is stopped, or of an option.
		if told(i) || row[i] == "" && c.Type != contract.TypeState {
			continue
		}
		one := pair{Cell: l.cell(c, row[i])}
		one.Title, one.Lang = l.text(c.Title)
		out = append(out, one)
	}
	return out
}
