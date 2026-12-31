package web

import (
	"net/http"
	"slices"
	"strings"

	"github.com/MrThomish/faraman/internal/collector"
	"github.com/MrThomish/faraman/internal/contract"
)

// machineModule reads the machine on which an agent runs. It is the only module
// that the interface knows by its name: an agent often reads a service and its
// machine, and each of them has its own place. The services are in the menu, the
// machines are together on one page.
const machineModule = "linux"

// machinesBlock is the list of the machines on the overview. No source can have
// this name.
const machinesBlock = "@machines"

func isMachine(d *collector.Document) bool { return d.Module == machineModule }

// onlyMachine tells a source that reads no service. One that was never read may
// have some.
func onlyMachine(st *collector.State) bool {
	return len(st.Documents) > 0 && !slices.ContainsFunc(st.Documents, func(d collector.Document) bool { return !isMachine(&d) })
}

// machineOf finds the machine of a source, if it is read.
func machineOf(st *collector.State) *collector.Document {
	for i := range st.Documents {
		if isMachine(&st.Documents[i]) {
			return &st.Documents[i]
		}
	}
	return nil
}

func hasMachines(states []collector.State) bool {
	return slices.ContainsFunc(states, func(st collector.State) bool { return machineOf(&st) != nil })
}

// firstPage is the address of the first view of a document, if it has one.
func firstPage(st *collector.State, d *collector.Document) string {
	if d == nil || len(d.Views) == 0 {
		return ""
	}
	return viewPath(st.ID, d.ID, d.Views[0].ID)
}

type machineList struct {
	Columns []problem // titles
	Rows    []machineRow
	Total   int
}

type machineRow struct {
	Name, System string
	Link         string        // empty when nothing could be read
	Health       *health       // nil when all is well
	Agent        *agentVersion // nil unless it differs, and no service says it
	Cells        []cell
}

// calls tells whether something on the machine needs a look.
func (m machineRow) calls() bool {
	return m.Health != nil || slices.ContainsFunc(m.Cells, func(c cell) bool {
		return c.Tone == contract.ToneWarning || c.Tone == contract.ToneBad
	})
}

// machines makes one row for each machine, in the order of the configuration.
// When there is no room for all of them, those that need a look come first. The
// columns are the states and the shares of the summary of a machine, which is the
// first view that holds facts: what tells at once whether there is something to do.
func (l locale) machines(states []collector.State, own string, most int) *machineList {
	list := &machineList{}
	var columns []contract.Column
	var cells []map[string]cell
	add := func(st *collector.State, d *collector.Document) {
		h := l.health(st, d)
		row := machineRow{Name: st.Name, Link: firstPage(st, d), System: strings.TrimSpace(d.Service.Name + " " + d.Service.Version)}
		if h.Status != string(contract.StatusOK) {
			row.Health = &h
		}
		if a := l.agentVersion(st, own); a != nil && a.Differs && onlyMachine(st) {
			row.Agent = a
		}
		found := map[string]cell{}
		if n := slices.IndexFunc(d.Views, func(v contract.View) bool { return v.Kind == contract.KindFacts }); n >= 0 {
			facts := &d.Views[n]
			if h.Kept != "" {
				facts = old(facts)
			}
			for i := range facts.Columns {
				c := &facts.Columns[i]
				if c.Type != contract.TypeState && c.Type != contract.TypePercent {
					continue
				}
				if !slices.ContainsFunc(columns, func(o contract.Column) bool { return o.ID == c.ID }) {
					columns = append(columns, *c)
				}
				found[c.ID] = l.cell(c, facts.Rows[0][i])
			}
		}
		list.Rows, cells = append(list.Rows, row), append(cells, found)
	}
	for i := range states {
		for j := range states[i].Documents {
			if d := &states[i].Documents[j]; isMachine(d) {
				add(&states[i], d)
			}
		}
	}
	for i := range columns {
		title, lang := l.text(columns[i].Title)
		list.Columns = append(list.Columns, problem{title, lang})
		for j := range list.Rows {
			c, ok := cells[j][columns[i].ID]
			if !ok {
				c = cell{Empty: true} // an older agent, or an option that is off
			}
			list.Rows[j].Cells = append(list.Rows[j].Cells, c)
		}
	}
	if list.Total = len(list.Rows); list.Total > most {
		slices.SortStableFunc(list.Rows, func(a, b machineRow) int {
			switch {
			case a.calls() == b.calls():
				return 0
			case a.calls():
				return -1
			}
			return 1
		})
		list.Rows = list.Rows[:most]
	}
	return list
}

// neighbours are the services read by the agent of a machine.
func (l locale) neighbours(st *collector.State) (out []menuLink) {
	for i := range st.Documents {
		d := &st.Documents[i]
		if link := firstPage(st, d); link != "" && !isMachine(d) {
			title, lang := l.text(d.Title)
			out = append(out, menuLink{Title: title, Lang: lang, Link: link})
		}
	}
	return out
}

// amongMachines tells the menu where the reader is among the machines: "page" on their
// list, "true" on one of them, "false" elsewhere. It is empty without a machine.
func amongMachines(states []collector.State, path string) string {
	if !hasMachines(states) {
		return ""
	}
	if path == "/machines" {
		return "page"
	}
	for i := range states {
		for j := range states[i].Documents {
			if d := &states[i].Documents[j]; isMachine(d) && strings.HasPrefix(path, viewPath(states[i].ID, d.ID, "")) {
				return "true"
			}
		}
	}
	return "false"
}

// machinesPage lists the machines that this person may see.
func (s *Server) machinesPage(w http.ResponseWriter, r *http.Request) {
	states := s.states(r)
	if !hasMachines(states) {
		s.message(w, r, http.StatusNotFound, "notfound")
		return
	}
	s.render(w, r, http.StatusOK, "machines", "machines.title", s.locale(r).machines(states, s.Version, len(states)))
}
