package web

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/MrThomish/faraman/internal/collector"
	"github.com/MrThomish/faraman/internal/contract"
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
// A block is named after what it shows: "vpn" is a service, "vpn/vpn/sessions"
// one of its tables, as in the address of its page, and "@machines" the list of
// the machines.
type layout struct {
	Shown []string // in order
	// Removed holds services and the machines, never a table. What is in neither
	// list is new: it is shown last, so that nobody misses it.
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
	known := func(source string, table bool) bool {
		if source == machinesBlock {
			return !table && hasMachines(states)
		}
		// A source that only reads its machine is in the list of the machines.
		return slices.ContainsFunc(states, func(st collector.State) bool { return st.ID == source && (table || !onlyMachine(&st)) })
	}
	for part := range strings.SplitSeq(text, ".") {
		id, removed := strings.CutPrefix(part, "-")
		source, table, isTable := strings.Cut(id, "/")
		if !known(source, isTable) || slices.Contains(y.Shown, id) || slices.Contains(y.Removed, id) {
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
	add := func(id string) {
		if known(id, false) && !slices.Contains(y.Shown, id) && !slices.Contains(y.Removed, id) {
			y.Shown = append(y.Shown, id)
		}
	}
	for i := range states {
		add(states[i].ID)
	}
	add(machinesBlock)
	return y
}

// place puts a block at a position, wherever it was before.
func (y *layout) place(id string, at int) {
	y.take(id)
	y.Shown = slices.Insert(y.Shown, min(max(at, 0), len(y.Shown)), id)
}

// remove takes a block away. A service or the machines are remembered as removed:
// a table is shown when it was asked for.
func (y *layout) remove(id string) {
	y.take(id)
	if !strings.Contains(id, "/") {
		y.Removed = append(y.Removed, id)
	}
}

func (y *layout) take(id string) {
	is := func(other string) bool { return other == id }
	y.Shown, y.Removed = slices.DeleteFunc(y.Shown, is), slices.DeleteFunc(y.Removed, is)
}

// block is a block of the overview with what it shows. Document and View are
// missing when the service has not given them, and State for the machines.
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
	if id == machinesBlock {
		return b
	}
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
	case b.ID == machinesBlock:
		return l.T("machines.title"), ""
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
	v := b.View
	if t.Health.Kept != "" {
		v = old(v)
	}
	t.Table = l.excerpt(v, t.Link, b.State.Name, b.View.Rows[:min(t.Total, excerptRows)])
	return t
}

// label names a block in a sentence or for a screen reader.
func (l locale) label(b block) string {
	title, _ := l.name(b)
	if b.isTable() {
		title += " (" + b.State.Name + ")"
	}
	return title
}

// --- changes -------------------------------------------------------------------

// arrange changes one block, then shows the overview again. The address says
// what was done, for overview to tell it and to put the focus back.
func (s *Server) arrange(w http.ResponseWriter, r *http.Request) {
	states := s.states(r)
	y := readLayout(r, states)
	do, id := r.PostFormValue("do"), r.PostFormValue("block")
	at := slices.Index(y.Shown, id)
	to, err := strconv.Atoi(r.PostFormValue("to"))
	if err != nil {
		to = len(y.Shown)
	}
	done := url.Values{"did": {do}, "block": {id}}
	switch {
	case do == "reset":
		s.forget(w, "overview")
		http.Redirect(w, r, "/?did=reset", http.StatusSeeOther)
		return
	case do == "add" && at < 0, do == "move" && at >= 0:
		y.place(id, to)
	case do == "before" && at >= 0:
		y.place(id, at-1)
	case do == "after" && at >= 0:
		y.place(id, at+1)
	case do == "remove" && at >= 0:
		y.remove(id)
		done.Set("at", strconv.Itoa(at))
	default: // the block was changed in another window
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	// The block comes from a form, so it is checked like a cookie.
	if !s.writeLayout(w, parseLayout(y.String(), states)) {
		done = url.Values{"did": {"full"}}
	}
	if height, err := strconv.ParseUint(r.PostFormValue("y"), 10, 31); err == nil {
		done.Set("y", strconv.FormatUint(height, 10))
	}
	http.Redirect(w, r, "/?"+done.Encode(), http.StatusSeeOther)
}

// notice tells what the last change did.
type notice struct {
	Text string
	Bad  bool
	// Undo is the block to put back at the position UndoAt.
	Undo   string
	UndoAt int
}

// notice reads the address. It says nothing that the layout contradicts.
func (l locale) notice(q url.Values, y layout, states []collector.State) *notice {
	did, id := q.Get("did"), q.Get("block")
	at := slices.Index(y.Shown, id)
	switch did {
	case "full":
		return &notice{Text: l.T("arrange.full"), Bad: true}
	case "reset":
		return &notice{Text: l.T("arrange.was-reset")}
	case "add", "move", "before", "after":
		if at < 0 {
			return nil
		}
		key := "arrange.placed"
		if did == "add" {
			key = "arrange.added"
		}
		return &notice{Text: l.T(key, "name", l.label(locate(id, states)), "n", at+1, "total", len(y.Shown))}
	case "remove":
		// Read as if it came back, the identifier is checked like a cookie.
		back := y
		back.Shown = slices.Clone(y.Shown)
		back.Removed = slices.Clone(y.Removed)
		n, err := strconv.Atoi(q.Get("at"))
		if at >= 0 || err != nil {
			return nil
		}
		back.place(id, n)
		if !slices.Contains(parseLayout(back.String(), states).Shown, id) {
			return nil
		}
		return &notice{Text: l.T("arrange.removed", "name", l.label(locate(id, states))), Undo: id, UndoAt: n}
	}
	return nil
}

// focus returns the control of a block that takes the focus after a change:
// the one that was used, so that it can be used again, unless it is at its end.
func focus(did string, at, last int) string {
	switch {
	case last == 0 || did == "move" || did == "add":
		return "handle"
	case did == "before" && at > 0, did == "after" && at == last:
		return "before"
	case did == "before" || did == "after":
		return "after"
	}
	return ""
}

// addGroup lists what a service offers and the overview does not show.
type addGroup struct {
	Name   string
	Blocks []addBlock
}

type addBlock struct {
	ID, Title, Lang string
	Document        string // set when the service has several
}

func (l locale) missing(y layout, states []collector.State) []addGroup {
	var out []addGroup
	for i := range states {
		st := &states[i]
		g := addGroup{Name: st.Name}
		if !slices.Contains(y.Shown, st.ID) && !onlyMachine(st) {
			g.Blocks = append(g.Blocks, addBlock{ID: st.ID, Title: l.T("arrange.service")})
		}
		for j := range st.Documents {
			d := &st.Documents[j]
			for k := range d.Views {
				b := addBlock{ID: st.ID + "/" + d.ID + "/" + d.Views[k].ID}
				if slices.Contains(y.Shown, b.ID) {
					continue
				}
				b.Title, b.Lang = l.text(d.Views[k].Title)
				if len(st.Documents) > 1 {
					b.Document, _ = l.text(d.Title)
				}
				g.Blocks = append(g.Blocks, b)
			}
		}
		if len(g.Blocks) > 0 {
			out = append(out, g)
		}
	}
	if hasMachines(states) && !slices.Contains(y.Shown, machinesBlock) {
		out = append(out, addGroup{Name: l.T("machines.title"), Blocks: []addBlock{{ID: machinesBlock, Title: l.T("machines.all")}}})
	}
	return out
}
