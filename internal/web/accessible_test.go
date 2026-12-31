package web

import (
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/MrThomish/faraman/internal/contract"
)

var (
	wrongFields = regexp.MustCompile(`<(?:input|textarea|select) id="([^"]+)"[^>]*aria-invalid="true"`)
	described   = regexp.MustCompile(`<(?:input|textarea|select) id="([^"]+)"[^>]*aria-describedby="([^"]+)"`)
	fieldNeeded = regexp.MustCompile(`<(?:input|textarea|select) id="([^"]+)"[^>]* required`)
	titlePart   = regexp.MustCompile(`(?s)<title>(.*?)</title>`)
)

// wrong checks which fields a refused form points at. Each one is tied to the
// reason, and every text that describes a field is on the page.
func (s *site) wrong(body string, want ...string) {
	s.Helper()
	var marked []string
	for _, m := range wrongFields.FindAllStringSubmatch(body, -1) {
		marked = append(marked, m[1])
	}
	if !slices.Equal(marked, want) {
		s.Errorf("marked as wrong: %q, want %q", marked, want)
	}
	reasons := map[string]string{}
	for _, m := range described.FindAllStringSubmatch(body, -1) {
		reasons[m[1]] = m[2]
		for id := range strings.FieldsSeq(m[2]) {
			if strings.Count(body, `id="`+id+`"`) != 1 {
				s.Errorf("%s is described by %s, which is not there once", m[1], id)
			}
		}
	}
	for _, id := range marked {
		if !strings.HasPrefix(reasons[id], "problem") {
			s.Errorf("%s does not say what is wrong: %q", id, reasons[id])
		}
	}
}

// needs checks that the label of each field that must be filled says so.
func (s *site) needs(body string) {
	s.Helper()
	for _, m := range fieldNeeded.FindAllStringSubmatch(body, -1) {
		label := regexp.MustCompile(`(?s)<label for="` + m[1] + `">(.*?)</label>`).FindStringSubmatch(body)
		if label == nil || !strings.Contains(label[1], "(obligatoire)") {
			s.Errorf("%s does not say that it must be filled: %q", m[1], label)
		}
	}
}

func windowTitle(body string) string {
	if m := titlePart.FindStringSubmatch(body); m != nil {
		return plain.Replace(html.UnescapeString(strings.Join(strings.Fields(m[1]), " ")))
	}
	return ""
}

func TestARefusedFormPointsAtTheField(t *testing.T) {
	s := admin(t)
	for _, c := range []struct {
		path, wrong string
		form        url.Values
	}{
		{"/admin/new-user", "name", url.Values{"name": {"Not a name"}, "role": {"user"}}},
		{"/admin/new-user", "name", url.Values{"name": {"guest"}, "role": {"user"}}},
		{"/admin/new-user", "email", url.Values{"name": {"zoe"}, "role": {"user"}, "email": {"zoe"}}},
		{"/admin/users/guest/edit", "email", url.Values{"role": {"user"}, "email": {"guest"}}},
		{"/admin/new-group", "name", url.Values{"name": {strings.Repeat("a", 41)}}},
		{"/admin/new-group", "name", url.Values{"name": {"Network"}}},
		{"/account/email", "email", url.Values{"email": {"demo"}}},
		{"/account/password", "new-password", url.Values{}},
		{"/account/password", "new-password", url.Values{"new-password": {"short"}, "again": {"short"}}},
		{"/account/password", "again", url.Values{"new-password": {"Tr0uble-in-Paris"}, "again": {"Tr0uble-in-Pari"}}},
		{"/admin/certificate/new-request", "names", url.Values{"names": {"https://faraman.example.org"}}},
	} {
		s.wrong(s.get(c.path)) // nothing is wrong before anything was sent
		_, body := s.send("POST", c.path, c.form)
		s.has(body, "<title>Erreur – ", `role="alert"`)
		s.wrong(body, c.wrong)
		s.needs(body)
	}

	page := s.get("/account/code")
	_, body := s.send("POST", "/account/code", url.Values{"sealed": {field(page, "sealed")}, "code": {"000000"}})
	s.wrong(body, "code")
	s.needs(body)

	s.asked("faraman.example.org")
	for _, sent := range []string{"", "<b>hello</b>", s.area(s.get("/admin/certificate"), "request")} {
		_, body = s.send("POST", "/admin/certificate/import", url.Values{"pasted": {sent}})
		s.wrong(body, "pasted")
	}
}

// The link of a new account leads to a form that has every kind of field.
func TestARefusedLinkPointsAtTheField(t *testing.T) {
	s := admin(t)
	_, body := s.send("POST", "/admin/new-user", url.Values{"name": {"zoe"}, "role": {"user"}})
	link := s.link(body)
	page := s.get(link)
	s.wrong(page)
	s.needs(page)
	send := func(password, again, code string) string {
		_, body := s.send("POST", "/access", url.Values{"key": {field(page, "key")}, "sealed": {field(page, "sealed")},
			"new-password": {password}, "again": {again}, "code": {code}})
		return body
	}
	s.wrong(send("Tr0uble-in-Paris", "Tr0uble-in-Pari", "000000"), "again")
	s.wrong(send("short", "short", "000000"), "new-password")
	s.wrong(send("Tr0uble-in-Paris", "Tr0uble-in-Paris", "000000"), "code")
}

// Which of the password and the code is wrong is never said: both fields give
// the reason, and neither is marked.
func TestAWrongConfirmationMarksNoField(t *testing.T) {
	s := open(t).signIn()
	_, body := s.send("POST", "/account/email", url.Values{"email": {"demo@example.org"}, "current-password": {"wrong"}, "current-code": {"000000"}})
	s.wrong(body)
	s.needs(body)
	tied := map[string]string{}
	for _, m := range described.FindAllStringSubmatch(body, -1) {
		tied[m[1]] = m[2]
	}
	if tied["current-password"] != "problem" || tied["current-code"] != "problem current-code-help" {
		t.Errorf("the fields give no reason: %v", tied)
	}
}

func TestSignInSaysWhatMustBeFilled(t *testing.T) {
	s := open(t)
	s.needs(s.get("/login"))
	s.needs(s.get("/forgot"))
}

// The title of a window is the first thing that a screen reader says, and what
// tells one tab from another.
func TestTitlesTellPagesApart(t *testing.T) {
	s := admin(t)
	seen := map[string]string{}
	for path, want := range map[string]string{
		"/account":                       "Votre compte – Faraman",
		"/admin/users/guest":             "Compte guest – Faraman",
		"/admin/users/demo":              "Compte demo – Faraman",
		"/admin/users/guest/edit":        "",
		"/admin/users/guest/block":       "",
		"/admin/users/guest/reset":       "",
		"/admin/users/guest/delete":      "",
		"/admin/users":                   "",
		"/admin/groups":                  "",
		"/admin/sessions":                "",
		"/admin/new-user":                "",
		"/admin/new-group":               "",
		"/admin/certificate":             "",
		"/admin/certificate/new-request": "",
		"/account/password":              "",
		"/account/code":                  "",
		"/account/email":                 "",
		"/":                              "",
		"/help":                          "",
		"/display":                       "",
		"/privacy":                       "",
		"/search?q=nas":                  "Recherche : nas – Faraman",
		"/search?q=alice":                "Recherche : alice – Faraman",
		"/search?q=":                     "",
		"/s/dhcp/dhcp/leases":            "Baux – DHCP-DEMO – Faraman",
		"/s/dhcp/dhcp/leases?page=2":     "Baux – DHCP-DEMO – Page 2 sur 2 – Faraman",
		"/s/dhcp/dhcp/subnets":           "",
		"/s/vpn/vpn/sessions":            "",
		"/s/linux/linux/services":        "",
	} {
		title := windowTitle(s.get(path))
		if want != "" && title != want {
			t.Errorf("%s: %q, want %q", path, title, want)
		}
		if other, ok := seen[title]; ok {
			t.Errorf("%s and %s have the same title: %q", path, other, title)
		}
		seen[title] = path
	}
}

// An agent may give its texts in English only. The page then says so to a
// screen reader, that would read them with a French voice otherwise.
func TestTextsOfAgentsSayTheirLanguage(t *testing.T) {
	view := contract.View{ID: "v", Kind: contract.KindTable, Title: contract.Text{"en": "Doors"},
		Columns: []contract.Column{
			{ID: "a", Title: contract.Text{"en": "Name"}, Type: contract.TypeText, Search: true},
			{ID: "b", Title: contract.Text{"en": "Position"}, Type: contract.TypeState, States: map[string]contract.State{
				"open":   {Label: contract.Text{"en": "Wide open"}, Tone: contract.ToneGood},
				"closed": {Label: contract.Text{"en": "Closed", "fr": "Fermée"}, Tone: contract.ToneBad},
			}},
		},
		Rows: [][]string{{"front", "open"}, {"back", "closed"}}}
	s := showing(t, view)
	body := s.get("/s/s/m/v")
	s.has(body, `<h1><span lang="en">Doors</span>`, `<span lang="en">Doors</span></caption>`, `<label for="is-b" lang="en">Position</label>`,
		`<span lang="en">Name</span><svg`,
		`<option value="open" lang="en">Wide open</option>`, `<option value="closed">Fermée</option>`)
	s.has(s.get("/search?q=front"), `<h2><span lang="en">Doors</span>`, ` – <span lang="en">Doors</span>, S</span></a>`)
	s.has(s.get("/"), `<span class="name" lang="en">Doors</span> <span>2 lignes</span>`)
}
