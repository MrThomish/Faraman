package web

import (
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/MrThomish/faraman/internal/contract"
)

// maxGroup is how many results of one table the search page shows.
const maxGroup = 20

type searchPage struct {
	Heading    string // of the window: it tells one search from another
	Text       string
	TooShort   bool
	Total      int
	Groups     []searchGroup
	Incomplete string
}

func (p searchPage) title() string { return p.Heading }

type searchGroup struct {
	Source, Title, Lang string
	Kept                string
	Total               int
	Link                string
	Table               table
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	l := s.locale(r)
	p := searchPage{Heading: l.T("search.title"), Text: strings.TrimSpace(r.URL.Query().Get("q"))}
	if utf8.RuneCountInString(p.Text) < 2 {
		p.TooShort = true
		s.render(w, r, http.StatusOK, "search", "search.title", p)
		return
	}
	p.Heading = l.T("search.of", "q", p.Text)
	states := s.states(r)
	for _, st := range states {
		for i := range st.Documents {
			d := &st.Documents[i]
			h := l.health(&st, d)
			for j := range d.Views {
				v := &d.Views[j]
				rows := matching(v, p.Text)
				if len(rows) == 0 {
					continue
				}
				title, lang := l.text(v.Title)
				path := viewPath(st.ID, d.ID, v.ID)
				g := searchGroup{Source: st.Name, Title: title, Lang: lang, Total: len(rows), Kept: h.Kept,
					Link: path + "?" + url.Values{"q": {p.Text}, "in": {"search"}}.Encode()}
				if h.Kept != "" {
					v = old(v)
				}
				g.Table = l.excerpt(v, path, st.Name, rows[:min(len(rows), maxGroup)])
				linkDevices(&g.Table, v, states)
				p.Total += len(rows)
				p.Groups = append(p.Groups, g)
			}
		}
	}
	p.Incomplete = strings.Join(l.unread(states), ", ")
	s.render(w, r, http.StatusOK, "search", "search.title", p)
}

// matching returns the rows of a view whose searchable cells contain the text.
// Exact matches come first: "192.0.2.1" before "192.0.2.10".
func matching(v *contract.View, text string) [][]string {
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
