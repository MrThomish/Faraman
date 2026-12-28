package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/MrThomish/planier/internal/contract"
)

// maxGroup is how many results of one table the search page shows.
const maxGroup = 20

type searchPage struct {
	Text       string
	TooShort   bool
	Total      int
	Groups     []searchGroup
	Incomplete string
}

type searchGroup struct {
	Source, Title string
	Kept          string
	Total         int
	Link          string
	Table         table
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	l := s.locale(r)
	p := searchPage{Text: strings.TrimSpace(r.URL.Query().Get("q"))}
	if utf8.RuneCountInString(p.Text) < 2 {
		p.TooShort = true
		s.render(w, r, http.StatusOK, "search", "search.title", p)
		return
	}
	var missing []string
	for _, st := range s.Collector.States() {
		if len(st.Documents) == 0 {
			missing = append(missing, st.Name)
		}
		for i := range st.Documents {
			d := &st.Documents[i]
			h := l.health(&st, d)
			if h.Status != "ok" && !slices.Contains(missing, st.Name) {
				missing = append(missing, st.Name)
			}
			for j := range d.Views {
				v := &d.Views[j]
				rows := find(v, p.Text)
				if len(rows) == 0 {
					continue
				}
				title, _ := l.text(v.Title)
				path := viewPath(st.ID, d.ID, v.ID)
				g := searchGroup{Source: st.Name, Title: title, Total: len(rows), Kept: h.Kept,
					Link: path + "?" + url.Values{"q": {p.Text}}.Encode()}
				shown := *v
				shown.Rows = rows[:min(len(rows), maxGroup)]
				g.Table = l.table(&shown, path, nil)
				g.Table.Caption = title + " – " + st.Name
				for k := range g.Table.Columns {
					g.Table.Columns[k].Link = "" // results are not sorted here
				}
				p.Total += len(rows)
				p.Groups = append(p.Groups, g)
			}
		}
	}
	p.Incomplete = strings.Join(missing, ", ")
	s.render(w, r, http.StatusOK, "search", "search.title", p)
}

// find returns the rows of a view whose searchable cells contain the text.
// Exact matches come first: "192.0.2.1" before "192.0.2.10".
func find(v *contract.View, text string) [][]string {
	folded := fold(text)
	digits := macQuery(folded)
	var exact, partial [][]string
	for _, row := range v.Rows {
		best := 0
		for i, c := range v.Columns {
			if !c.Search || row[i] == "" {
				continue
			}
			cell := fold(row[i])
			switch {
			case cell == folded, c.Type == contract.TypeMAC && digits != "" && separators.Replace(cell) == digits:
				best = 2
			case strings.Contains(cell, folded), c.Type == contract.TypeMAC && matchMAC(cell, folded, digits):
				best = max(best, 1)
			}
		}
		switch best {
		case 2:
			exact = append(exact, row)
		case 1:
			partial = append(partial, row)
		}
	}
	return append(exact, partial...)
}
