package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/MrThomish/planier/internal/collector"
	"github.com/MrThomish/planier/internal/contract"
)

const (
	// excerptRows is how many rows of a table the overview shows.
	excerptRows = 10
	// maxLayout keeps the layout inside one cookie: browsers accept 4096 bytes,
	// name and attributes included (RFC 6265, section 6.1).
	maxLayout = 3500
)

// layout is what a reader chose to see on the overview.
//
// A block is named after what it shows: "vpn" is a service, and
// "vpn/vpn/sessions" one of its tables, as in the address of its page.
type layout struct {
	Shown []string // in order
	// Removed holds services only. A service in neither list is new: it is
	// shown last, so that nobody misses it.
	Removed []string
}

// readLayout returns the layout of the reader for these services. A block whose
// service is not among them is left out without a word.
func readLayout(r *http.Request, states []collector.State) layout {
	return parseLayout(pref(r, "overview"), states)
}

// writeLayout keeps the layout, or refuses one that is too long.
func (s *Server) writeLayout(w http.ResponseWriter, y layout) bool {
	text := y.String()
	if len(text) > maxLayout {
		return false
	}
	s.keep(w, "overview", text)
	return true
}

// String writes the blocks in order, separated by dots. The services that were
// removed come last, each after a hyphen, which cannot start an identifier.
func (y layout) String() string {
	parts := slices.Clone(y.Shown)
	for _, id := range y.Removed {
		parts = append(parts, "-"+id)
	}
	return strings.Join(parts, ".")
}

func parseLayout(text string, states []collector.State) layout {
	var y layout
	known := func(id string) bool {
		return slices.ContainsFunc(states, func(st collector.State) bool { return st.ID == id })
	}
	for part := range strings.SplitSeq(text, ".") {
		id, removed := strings.CutPrefix(part, "-")
		source, table, isTable := strings.Cut(id, "/")
		if !known(source) || slices.Contains(y.Shown, id) || slices.Contains(y.Removed, id) {
			continue
		}
		if isTable {
			doc, view, _ := strings.Cut(table, "/")
			if removed || !contract.ValidID(doc) || !contract.ValidID(view) {
				continue
			}
		}
		if removed {
			y.Removed = append(y.Removed, id)
		} else {
			y.Shown = append(y.Shown, id)
		}
	}
	for i := range states {
		if id := states[i].ID; !slices.Contains(y.Shown, id) && !slices.Contains(y.Removed, id) {
			y.Shown = append(y.Shown, id)
		}
	}
	return y
}

// choose keeps the order of the blocks that stay, and adds the others last.
func (y layout) choose(wanted []string, states []collector.State) layout {
	var next []string
	for _, id := range append(slices.Clone(y.Shown), wanted...) {
		if slices.Contains(wanted, id) {
			next = append(next, id)
		}
	}
	for i := range states {
		if id := states[i].ID; !slices.Contains(wanted, id) {
			next = append(next, "-"+id)
		}
	}
	// The wanted blocks come from a form, so they are checked like a cookie.
	return parseLayout(strings.Join(next, "."), states)
}

// move exchanges a block with the one before (-1) or after it (1).
func (y layout) move(id string, by int) bool {
	i := slices.Index(y.Shown, id)
	if i < 0 || i+by < 0 || i+by >= len(y.Shown) {
		return false
	}
	y.Shown[i], y.Shown[i+by] = y.Shown[i+by], y.Shown[i]
	return true
}

// block is a block of the overview with what it shows. Document and View are
// missing when the service has not given them.
type block struct {
	ID       string
	State    *collector.State
	Document *collector.Document
	View     *contract.View
}

func (b block) isTable() bool { return strings.Contains(b.ID, "/") }

// locate finds what a block shows. The layout only holds known services.
func locate(id string, states []collector.State) block {
	b := block{ID: id}
	source, table, _ := strings.Cut(id, "/")
	doc, view, _ := strings.Cut(table, "/")
	for i := range states {
		if states[i].ID == source {
			b.State = &states[i]
		}
	}
	for i := range b.State.Documents {
		d := &b.State.Documents[i]
		if d.ID != doc {
			continue
		}
		b.Document = d
		for j := range d.Views {
			if d.Views[j].ID == view {
				b.View = &d.Views[j]
			}
		}
	}
	return b
}

// name returns the title of a block. A table that was not read yet only has
// the name used in its address.
func (l locale) name(b block) (title, lang string) {
	switch {
	case !b.isTable():
		return b.State.Name, ""
	case b.View == nil:
		return b.ID[strings.LastIndex(b.ID, "/")+1:], ""
	}
	return l.text(b.View.Title)
}

// overviewTable is the beginning of a table.
type overviewTable struct {
	Title, Lang, Source string
	Health              health
	Missing             bool
	Facts               bool
	Total               int
	Link                string
	Table               table
}

func (l locale) overviewTable(b block) *overviewTable {
	t := &overviewTable{Source: b.State.Name, Health: l.health(b.State, b.Document), Missing: b.View == nil}
	t.Title, t.Lang = l.name(b)
	if t.Missing {
		return t
	}
	t.Link = viewPath(b.State.ID, b.Document.ID, b.View.ID)
	t.Facts, t.Total = b.View.Kind == contract.KindFacts, len(b.View.Rows)
	t.Table = l.excerpt(b.View, t.Link, b.State.Name, b.View.Rows[:min(t.Total, excerptRows)])
	return t
}

// --- page ----------------------------------------------------------------------

type customizePage struct {
	Saved, Full bool
	Rows        int
	Services    []customizeService
	Order       []customizeBlock
	// Moved tells what the last change of order did.
	Moved string
}

type customizeService struct {
	ID, Name string
	Shown    bool
	Tables   []customizeTable
}

type customizeTable struct {
	ID, Title, Lang string
	Document        string // set when the service has several
	Shown, Unread   bool
}

type customizeBlock struct {
	ID, Title, Lang string
	Source          string // set for a table
	First, Last     bool
	// Focus is the button that takes the focus: "up", "down" or nothing.
	Focus string
}

func (s *Server) customize(w http.ResponseWriter, r *http.Request) {
	l, q := s.locale(r), r.URL.Query()
	states := s.Collector.States()
	y := readLayout(r, states)
	p := customizePage{Saved: q.Has("saved"), Full: q.Has("full"), Rows: excerptRows}
	for i := range states {
		st := &states[i]
		one := customizeService{ID: st.ID, Name: st.Name, Shown: slices.Contains(y.Shown, st.ID)}
		for j := range st.Documents {
			d := &st.Documents[j]
			for k := range d.Views {
				t := customizeTable{ID: st.ID + "/" + d.ID + "/" + d.Views[k].ID}
				t.Title, t.Lang = l.text(d.Views[k].Title)
				t.Shown = slices.Contains(y.Shown, t.ID)
				if len(st.Documents) > 1 {
					t.Document, _ = l.text(d.Title)
				}
				one.Tables = append(one.Tables, t)
			}
		}
		// A chosen table that cannot be read now must not be lost by saving.
		for _, id := range y.Shown {
			if b := locate(id, states); b.State.ID == st.ID && b.isTable() && b.View == nil {
				t := customizeTable{ID: id, Shown: true, Unread: true}
				t.Title, _ = l.name(b)
				one.Tables = append(one.Tables, t)
			}
		}
		p.Services = append(p.Services, one)
	}
	for i, id := range y.Shown {
		b := locate(id, states)
		c := customizeBlock{ID: id, First: i == 0, Last: i == len(y.Shown)-1}
		c.Title, c.Lang = l.name(b)
		if b.isTable() {
			c.Source = b.State.Name
		}
		up, down := q.Get("up") == id, q.Get("down") == id
		if up || down {
			// The same button is pressed again to go further, until the end.
			c.Focus = "up"
			if down && !c.Last || c.First {
				c.Focus = "down"
			}
			name := c.Title
			if c.Source != "" {
				name += " (" + c.Source + ")"
			}
			p.Moved = l.T("customize.moved", "name", name, "n", i+1, "total", len(y.Shown))
		}
		p.Order = append(p.Order, c)
	}
	s.render(w, r, http.StatusOK, "customize", "customize.title", p)
}

func (s *Server) saveCustomize(w http.ResponseWriter, r *http.Request) {
	states := s.Collector.States()
	y := readLayout(r, states)
	done := url.Values{}
	up, down := r.PostFormValue("up"), r.PostFormValue("down")
	switch {
	case r.PostFormValue("reset") != "":
		s.forget(w, "overview")
		http.Redirect(w, r, "/customize?saved", http.StatusSeeOther)
		return
	case up != "" && y.move(up, -1):
		done.Set("up", up)
	case down != "" && y.move(down, 1):
		done.Set("down", down)
	case r.PostFormValue("choose") != "":
		y = y.choose(r.PostForm["block"], states)
		done.Set("saved", "")
	}
	if len(done) > 0 && !s.writeLayout(w, y) {
		done = url.Values{"full": {""}}
	}
	http.Redirect(w, r, "/customize?"+done.Encode(), http.StatusSeeOther)
}
