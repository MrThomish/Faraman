package web

import (
	"cmp"
	"maps"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/MrThomish/faraman/internal/contract"
)

// maxShown is how many rows a page can hold at once. More would take seconds to
// be read by a browser, and could stop Faraman when several people ask for them.
// The file gives all of them.
const (
	pageSize = 100
	maxShown = 2000
)

// table is a view of the contract, filtered, sorted and formatted.
type table struct {
	ID       string // of the caption, on the page
	Caption  string
	Lang     string // of the caption, set only when it differs from the page
	Source   string // follows the caption when the page shows several sources
	Path     string // address of the table, without parameters
	Columns  []column
	Rows     [][]cell
	Total    int // before filters
	Matching int // after filters
	Filters  []filter
	Contains string
	Filtered bool
	Page     int
	Pages    int
	All      bool
	Previous string
	Next     string
	Toggle   string // shows all rows, or goes back to pages; empty when there are too many
	CSV      string
	// Hidden repeats the sort order when filters are applied.
	Sort, Dir string
	// Action is the text of a link at the end of each row, and Links are
	// their addresses. NoLink replaces a link that is empty. Only the
	// interface's own tables have them.
	Action, NoLink string
	Links          []string

	raw [][]string // the rows shown, as the contract gives them
}

// sheet tells which part of a long table the page holds.
func (t table) sheet() (page, pages int) { return t.Page, t.Pages }

type column struct {
	ID, Title, Lang string
	Numeric         bool
	Sort            string // aria-sort, empty when the table is not sorted by it
	Link            string
	LinkHint        string
}

type filter struct {
	ID, Title, Lang string
	Options         []option
}

type option struct {
	choice
	Lang string // set only when it differs from the page
}

type choice struct {
	Value, Label string
	Selected     bool
}

type cell struct {
	Type     contract.Type
	Text     string
	Lang     string // set only when it differs from the page
	Detail   string
	DateTime string
	Tone     contract.Tone
	Percent  int
	Empty    bool
	Numeric  bool
	Short    bool // short texts stay on one line
	Link     string
}

func (l locale) text(t contract.Text) (value, lang string) {
	value, used := t.In(l.Lang)
	if used == "fr" {
		value = unbroken.Replace(value)
	}
	if used != l.Lang {
		return value, used
	}
	return value, ""
}

func isNumeric(t contract.Type) bool {
	switch t {
	case contract.TypeBytes, contract.TypeDuration, contract.TypeNumber, contract.TypePercent:
		return true
	}
	return false
}

func (l locale) cell(c *contract.Column, raw string) cell {
	out := cell{Type: c.Type, Text: raw, Numeric: isNumeric(c.Type), Empty: raw == "", Short: utf8.RuneCountInString(raw) <= 32}
	if out.Empty {
		return out
	}
	n, _ := strconv.ParseUint(raw, 10, 64)
	switch c.Type {
	case contract.TypeState:
		s := c.States[raw]
		out.Text, out.Lang = l.text(s.Label)
		out.Tone = s.Tone
	case contract.TypeTime:
		t, _ := time.Parse(time.RFC3339, raw)
		out.Text, out.Detail, out.DateTime = l.minute(t), l.relative(t), raw
	case contract.TypeBytes:
		out.Text = l.bytes(n)
	case contract.TypeNumber:
		out.Text = l.number(n)
	case contract.TypePercent:
		out.Text, out.Percent = raw+"\u00a0%", int(min(n, 100)) // #nosec G115 -- bounded
	case contract.TypeDuration:
		out.Text = l.exactDuration(n)
	}
	return out
}

// selectRows applies the filters and the sort order found in the address.
// Unknown values are ignored: an old bookmark must still work.
func (l locale) selectRows(v *contract.View, q url.Values) (rows [][]string, sortedBy int, desc, filtered bool) {
	contains := fold(strings.TrimSpace(q.Get("q")))
	searched := q.Get("in") == "search"
	wanted := map[int]string{}
	sortedBy = -1
	for i, c := range v.Columns {
		if value := q.Get("is-" + c.ID); c.Type == contract.TypeState && value != "" {
			if _, ok := c.States[value]; ok {
				wanted[i] = value
			}
		}
		if q.Get("sort") == c.ID {
			sortedBy = i
		}
	}
	desc = q.Get("dir") == "desc"
	filtered = contains != "" || len(wanted) > 0
	mac := macQuery(contains)
	for _, row := range v.Rows {
		keep := true
		for i, value := range wanted {
			keep = keep && row[i] == value
		}
		if keep && contains != "" {
			keep = l.rowContains(v, row, contains, mac, searched)
		}
		if keep {
			rows = append(rows, row)
		}
	}
	if sortedBy >= 0 {
		c := &v.Columns[sortedBy]
		slices.SortStableFunc(rows, func(a, b []string) int {
			x, y := a[sortedBy], b[sortedBy]
			if x == "" || y == "" { // unknown values stay last, both ways
				return cmp.Compare(btoi(x == ""), btoi(y == ""))
			}
			r := l.compare(c, x, y)
			if desc {
				return -r
			}
			return r
		})
	}
	return rows, sortedBy, desc, filtered
}

// rowContains compares what the page shows, so that a reader finds what they
// see. With searched, only the columns of the search page count.
func (l locale) rowContains(v *contract.View, row []string, contains, mac string, searched bool) bool {
	for i, raw := range row[:len(v.Columns)] {
		c := &v.Columns[i]
		if raw == "" || searched && !c.Search {
			continue
		}
		found := false
		switch c.Type {
		case contract.TypeMAC:
			found = matchMAC(raw, contains, mac)
		case contract.TypeNumber: // also without the spaces or commas between thousands
			found = strings.Contains(raw, contains) || strings.Contains(fold(l.cell(c, raw).Text), contains)
		default:
			found = strings.Contains(fold(l.cell(c, raw).Text), contains)
		}
		if found {
			return true
		}
	}
	return false
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (l locale) compare(c *contract.Column, a, b string) int {
	switch c.Type {
	case contract.TypeIP:
		x, _ := netip.ParseAddr(a)
		y, _ := netip.ParseAddr(b)
		return x.Compare(y)
	case contract.TypeBytes, contract.TypeDuration, contract.TypeNumber, contract.TypePercent:
		x, _ := strconv.ParseUint(a, 10, 64)
		y, _ := strconv.ParseUint(b, 10, 64)
		return cmp.Compare(x, y)
	case contract.TypeTime:
		x, _ := time.Parse(time.RFC3339, a)
		y, _ := time.Parse(time.RFC3339, b)
		return x.Compare(y)
	case contract.TypeState:
		x, _ := l.text(c.States[a].Label)
		y, _ := l.text(c.States[b].Label)
		return compareText(x, y)
	}
	// A list of subnets sorts like addresses.
	if x, err := netip.ParsePrefix(a); err == nil {
		if y, err := netip.ParsePrefix(b); err == nil {
			return cmp.Or(x.Addr().Compare(y.Addr()), cmp.Compare(x.Bits(), y.Bits()))
		}
	}
	return compareText(a, b)
}

// compareText puts whole numbers first, in their own order: 200 before 1000.
func compareText(a, b string) int {
	x, err1 := strconv.ParseUint(a, 10, 64)
	y, err2 := strconv.ParseUint(b, 10, 64)
	switch {
	case err1 == nil && err2 == nil:
		return cmp.Compare(x, y)
	case err1 == nil:
		return -1
	case err2 == nil:
		return 1
	}
	return cmp.Compare(fold(a), fold(b))
}

func (l locale) table(v *contract.View, path string, q url.Values) table {
	rows, sortedBy, desc, filtered := l.selectRows(v, q)
	caption, lang := l.text(v.Title)
	t := table{
		ID: "table" + strings.ReplaceAll(path, "/", "-"), Caption: caption, Lang: lang, Path: path, Total: len(v.Rows), Matching: len(rows), Filtered: filtered,
		Contains: q.Get("q"), All: q.Get("page") == "all" && len(rows) <= maxShown, Page: 1, Pages: 1,
	}
	link := func(change ...string) string {
		next := url.Values{}
		for k := range q {
			if !passing[k] {
				next.Set(k, q.Get(k))
			}
		}
		for i := 0; i < len(change); i += 2 {
			next.Set(change[i], change[i+1])
			if change[i+1] == "" {
				next.Del(change[i])
			}
		}
		if len(next) == 0 {
			return path
		}
		return path + "?" + next.Encode()
	}
	if sortedBy >= 0 {
		t.Sort, t.Dir = v.Columns[sortedBy].ID, q.Get("dir")
	}
	for i, c := range v.Columns {
		h := column{ID: c.ID, Numeric: isNumeric(c.Type), LinkHint: l.T("table.sort-asc"), Link: link("sort", c.ID, "dir", "", "page", "")}
		h.Title, h.Lang = l.text(c.Title)
		if i == sortedBy {
			h.Sort = "ascending"
			if desc {
				h.Sort = "descending"
			} else {
				h.LinkHint, h.Link = l.T("table.sort-desc"), link("sort", c.ID, "dir", "desc", "page", "")
			}
		}
		t.Columns = append(t.Columns, h)
		if c.Type == contract.TypeState && len(c.States) > 1 {
			f := filter{ID: "is-" + c.ID, Title: h.Title, Lang: h.Lang}
			for value, s := range c.States {
				label, lang := l.text(s.Label)
				f.Options = append(f.Options, option{choice{value, label, q.Get(f.ID) == value}, lang})
			}
			slices.SortFunc(f.Options, func(a, b option) int { return compareText(a.Label, b.Label) })
			t.Filters = append(t.Filters, f)
		}
	}
	if len(rows) > pageSize {
		t.Pages = (len(rows) + pageSize - 1) / pageSize
		if t.All {
			t.Toggle = link("page", "")
		} else {
			if len(rows) <= maxShown {
				t.Toggle = link("page", "all")
			}
			n, _ := strconv.Atoi(q.Get("page"))
			t.Page = min(max(n, 1), t.Pages)
			if t.Page > 1 {
				t.Previous = link("page", strconv.Itoa(t.Page-1))
			}
			if t.Page < t.Pages {
				t.Next = link("page", strconv.Itoa(t.Page+1))
			}
			rows = rows[(t.Page-1)*pageSize : min(t.Page*pageSize, len(rows))]
		}
	}
	t.CSV = strings.Replace(link("page", ""), path, path+"/csv", 1)
	t.Rows, t.raw = l.format(v, rows), rows
	for _, row := range rows {
		if len(row) > len(v.Columns) {
			t.Links = append(t.Links, row[len(v.Columns)])
		}
	}
	return t
}

// ownTable is for the tables of the interface itself: each row holds one more
// value than there are columns, the address of what the action opens.
func (l locale) ownTable(v *contract.View, path string, q url.Values, action string) table {
	t := l.table(v, path, q)
	t.CSV = ""
	t.Action = action
	return t
}

// old is a view of data that could not be read again. What was fine may no
// longer be, so that nothing in it is shown as good. A problem stays one: hiding
// it would be worse. The view belongs to the collector and is not changed.
func old(v *contract.View) *contract.View {
	out := *v
	out.Columns = slices.Clone(v.Columns)
	for i := range out.Columns {
		c := &out.Columns[i]
		c.States = maps.Clone(c.States)
		for value, s := range c.States {
			if s.Tone == contract.ToneGood {
				s.Tone = contract.ToneNeutral
				c.States[value] = s
			}
		}
	}
	return &out
}

// excerpt is a table with only some rows, for a page that shows several tables.
// It cannot be sorted: the order would only cover these rows.
func (l locale) excerpt(v *contract.View, path, source string, rows [][]string) table {
	some := *v
	some.Rows = rows
	t := l.table(&some, path, nil)
	t.Source = source
	for i := range t.Columns {
		t.Columns[i].Link = ""
	}
	return t
}

func (l locale) format(v *contract.View, rows [][]string) [][]cell {
	out := make([][]cell, len(rows))
	for i, row := range rows {
		out[i] = make([]cell, len(v.Columns))
		for j := range v.Columns {
			out[i][j] = l.cell(&v.Columns[j], row[j])
		}
	}
	return out
}

var accents = strings.NewReplacer("à", "a", "â", "a", "ä", "a", "ç", "c", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"î", "i", "ï", "i", "ô", "o", "ö", "o", "ù", "u", "û", "u", "ü", "u", "œ", "oe", "ñ", "n",
	"’", "'", "\u00a0", " ", "\u202f", " ")

// fold ignores case, common accents, and what a keyboard does not write: the
// curved apostrophe and the spaces that hold a line together.
func fold(s string) string { return accents.Replace(strings.ToLower(s)) }

var separators = strings.NewReplacer(":", "", "-", "", ".", "", " ", "")

// macQuery returns the hexadecimal digits of a query that may be part of a
// hardware address, whatever its separators.
func macQuery(q string) string {
	digits := separators.Replace(q)
	if len(digits) < 4 || strings.Trim(digits, "0123456789abcdef") != "" {
		return ""
	}
	return digits
}

func matchMAC(mac, folded, digits string) bool {
	return mac != "" && (strings.Contains(mac, folded) || digits != "" && strings.Contains(separators.Replace(mac), digits))
}
