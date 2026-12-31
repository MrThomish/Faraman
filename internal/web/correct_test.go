package web

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MrThomish/faraman/internal/auth"
	"github.com/MrThomish/faraman/internal/collector"
	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/module"
)

// A form that stayed open does not give back what was taken away since. It
// shows what the account or the group has become.
func TestAFormThatStayedOpen(t *testing.T) {
	s := admin(t)
	old := s.get("/admin/users/guest/edit")
	s.send("POST", "/admin/users/guest/edit", url.Values{"seen": {field(old, "seen")}, "role": {"user"}, "email": {"guest@example.org"}})
	resp, body := s.send("POST", "/admin/users/guest/edit", url.Values{"seen": {field(old, "seen")}, "role": {"admin"}, "group": {"remote"}, "email": {"other@example.org"}})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status %d", resp.StatusCode)
	}
	s.has(body, "Quelqu’un l’a modifié", `value="guest@example.org"`, `name="group" value="remote">`)
	if a, _ := s.demo.Users.Read(); len(a.User("guest").Groups) != 0 || a.User("guest").Role != auth.RoleUser {
		t.Error("the old form gave rights back")
	}
	// The form that comes back can be sent.
	_, body = s.send("POST", "/admin/users/guest/edit", url.Values{"seen": {field(body, "seen")}, "role": {"user"}, "group": {"remote"}, "email": {"guest@example.org"}})
	s.has(body, "Vos modifications sont enregistrées")

	old = s.get("/admin/groups/remote")
	s.send("POST", "/admin/groups/remote", url.Values{"seen": {field(old, "seen")}, "name": {"Remote access"}})
	_, body = s.send("POST", "/admin/groups/remote", url.Values{"seen": {field(old, "seen")}, "name": {"Mine"}, "all": {"yes"}})
	s.has(body, "Quelqu’un l’a modifié", `value="Remote access"`)
	if a, _ := s.demo.Users.Read(); len(a.Group("remote").Sources) != 0 || a.Group("remote").Name != "Remote access" {
		t.Error("the old form gave sources back")
	}
	// Any other refusal keeps what was typed, and what the form was made from.
	now := field(s.get("/admin/groups/remote"), "seen")
	_, body = s.send("POST", "/admin/groups/remote", url.Values{"seen": {now}, "name": {"Network"}, "all": {"yes"}})
	s.has(body, "Un groupe porte déjà ce nom", `value="Network"`)
	if field(body, "seen") != now {
		t.Error("the form lost what it was made from")
	}
}

// The person lost their phone, and their password was reset by mistake.
func TestTheWrongFactorWasReset(t *testing.T) {
	s := admin(t)
	choices := func(body string) string {
		var out []string
		for _, m := range regexp.MustCompile(`name="what" value="(\w+)"( checked)?`).FindAllStringSubmatch(body, -1) {
			out = append(out, m[1]+m[2])
		}
		return strings.Join(out, ", ")
	}
	for _, c := range []struct{ first, then string }{{"password", "password checked, both"}, {"code", "code checked, both"}} {
		if got := choices(s.get("/admin/users/guest/reset")); got != "password checked, code, both" {
			t.Fatalf("offered at first: %s", got)
		}
		s.send("POST", "/admin/users/guest/reset", url.Values{"what": {c.first}})
		if got := choices(s.get("/admin/users/guest/reset")); got != c.then {
			t.Errorf("offered after %s: %s", c.first, got)
		}
		// The same again replaces the link, and nothing else.
		s.send("POST", "/admin/users/guest/reset", url.Values{"what": {c.first}})
		a, _ := s.demo.Users.Read()
		if u := a.User("guest"); (u.Password == "") == (u.TOTP == "") {
			t.Errorf("after %s twice: password %t, code %t", c.first, u.Password != "", u.TOTP != "")
		}
		_, body := s.send("POST", "/admin/users/guest/reset", url.Values{"what": {"both"}})
		s.has(s.get(s.link(body)), "Choisissez un mot de passe", "Clé")
		if got := choices(s.get("/admin/users/guest/reset")); got != "" {
			t.Errorf("offered when nothing is left: %s", got)
		}
		if err := s.demo.Users.Set("guest", auth.HashPassword("faraman-demo"), auth.NewSecret(), nil); err != nil {
			t.Fatal(err)
		}
	}
}

// A reader types what they see, with the signs of their keyboard.
func TestFilterComparesWhatIsShown(t *testing.T) {
	l := locale{Lang: "fr", zone: time.UTC, now: time.Now()}
	text := func(s string) contract.Text { return contract.Text{"fr": s} }
	v := contract.View{ID: "v", Kind: contract.KindTable, Columns: []contract.Column{
		{ID: "name", Title: text("Nom"), Type: contract.TypeText, Search: true},
		{ID: "state", Title: text("État"), Type: contract.TypeState, States: map[string]contract.State{"declined": {Label: text("Conflit d’adresse")}, "ok": {Label: text("Actif : oui")}}},
		{ID: "size", Title: text("Taille"), Type: contract.TypeBytes},
		{ID: "peers", Title: text("Pairs"), Type: contract.TypeNumber},
		{ID: "since", Title: text("Depuis"), Type: contract.TypeDuration},
		{ID: "used", Title: text("Rempli"), Type: contract.TypePercent},
	}, Rows: [][]string{
		{"a", "declined", "53373120", "1021", "5400", "94"},
		{"déclinaison d'hiver", "ok", "1", "7", "60", "5"},
	}}
	for q, want := range map[string]string{
		"conflit d'adresse": "a", "Conflit d’adresse": "a", "50,9 Mio": "a", "1 021": "a", "1021": "a", "1 h 30": "a", "94 %": "a", "d’hiver": "déclinaison d'hiver",
		"declin": "déclinaison d'hiver", "actif : oui": "déclinaison d'hiver",
		"5337": "", "5400": "", "declined": "", "50.9": "",
	} {
		rows, _, _, _ := l.selectRows(&v, url.Values{"q": {q}})
		got := ""
		if len(rows) == 1 {
			got = rows[0][0]
		}
		if got != want || len(rows) > 1 {
			t.Errorf("%q finds %d rows, %q instead of %q", q, len(rows), got, want)
		}
	}
	// The link of the search page only looks where the search did.
	if rows, _, _, _ := l.selectRows(&v, url.Values{"q": {"a"}, "in": {"search"}}); len(rows) != 2 {
		t.Errorf("%d rows", len(rows))
	}
	if rows, _, _, _ := l.selectRows(&v, url.Values{"q": {"conflit"}, "in": {"search"}}); len(rows) != 0 {
		t.Error("the state is searched")
	}
}

func TestSearchAndItsLinkAgree(t *testing.T) {
	s := open(t).signIn()
	body := s.get("/search?q=10")
	links := regexp.MustCompile(`href="(/s/[^"]*in=search[^"]*)"`).FindAllStringSubmatch(body, -1)
	if len(links) < 2 {
		t.Fatalf("%d links", len(links))
	}
	shown := regexp.MustCompile(`<th scope="row">`)
	groups := strings.Split(body, "<section>")[1:]
	for i, m := range links {
		path := strings.ReplaceAll(m[1], "&amp;", "&")
		if n := len(shown.FindAllString(groups[i], -1)); n < maxGroup {
			if got := len(shown.FindAllString(s.get(path), -1)); got != n {
				t.Errorf("%s: %d rows instead of %d", path, got, n)
			}
		}
	}
}

// A page made of facts has one row: an address typed by hand cannot take it away.
func TestFactsCannotBeFiltered(t *testing.T) {
	s := open(t).signIn()
	want := s.get("/s/linux/linux/machine")
	for _, q := range []string{"?q=nothing-like-this", "?page=2", "?sort=name&dir=desc"} {
		s.has(s.get("/s/linux/linux/machine"+q), "files-demo", "Debian GNU/Linux 13 (trixie)")
		if _, body := s.send("GET", "/s/linux/linux/machine/csv"+q, nil); !strings.Contains(body, "files-demo") {
			t.Errorf("%s empties the file", q)
		}
	}
	s.has(want, "files-demo")
}

// What was just done is said once, not each time that the table is sorted.
func TestDoneIsSaidOnce(t *testing.T) {
	s := open(t).signIn()
	body := s.get("/admin/users?done=saved&sort=name")
	s.has(body, "Vos modifications sont enregistrées", "sort=name")
	if strings.Contains(body, "done=") {
		t.Error("a link of the page says it again")
	}
	s.has(s.get("/display?saved"), `href="/display" aria-current="page"`)
	for in, want := range map[string]string{"/a?done=x": "/a", "/a?b=c&done=x": "/a?b=c", "/a%2Fb?q=%C3%A9": "/a%2Fb?q=%C3%A9", "/": "/"} {
		u, _ := url.Parse(in)
		if got := lasting(u); got != want {
			t.Errorf("%s becomes %s", in, got)
		}
	}
}

func TestSignInAgain(t *testing.T) {
	s := open(t)
	// A refusal keeps the length that was chosen.
	_, body := s.send("POST", "/login", url.Values{"name": {"demo"}, "password": {"x"}, "code": {"0"}, "duration": {"long"}})
	s.has(body, `value="long" selected`)
	if _, body = s.send("GET", "/s/vpn/vpn/sessions", nil); strings.Contains(body, "Votre session est terminée") {
		t.Error("someone who never signed in is told that their session is over")
	}
	jar, _ := cookiejar.New(nil)
	gone := &site{t, s.url, s.demo, &http.Client{Jar: jar}}
	base, _ := url.Parse(s.url)
	jar.SetCookies(base, []*http.Cookie{{Name: "faraman-demo", Value: "ended", Path: "/"}})
	resp, body := gone.send("GET", "/s/vpn/vpn/sessions?q=a", nil)
	if got := resp.Request.URL.Query().Get("next"); got != "/s/vpn/vpn/sessions?q=a" {
		t.Errorf("leads back to %s", got)
	}
	gone.has(body, "Votre session est terminée", `value="/s/vpn/vpn/sessions?q=a"`)
	_, body = gone.send("POST", "/logout", url.Values{})
	gone.has(body, "Votre session est terminée")
}

// While the file of the accounts cannot be read, the page says so. The session
// is still there afterwards.
func TestAccountsThatCannotBeRead(t *testing.T) {
	s := open(t).signIn()
	path := s.demo.Users.Path()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, where := range []string{"/", "/s/dhcp/dhcp/leases", "/account", "/access?key=x"} {
		resp, body := s.send("GET", where, nil)
		if resp.StatusCode != http.StatusServiceUnavailable {
			t.Errorf("%s: %d", where, resp.StatusCode)
		}
		s.has(body, "Les comptes ne peuvent pas être lus")
		s.lacks(body, "DHCP-DEMO")
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	s.has(s.get("/"), "DHCP-DEMO")
}

// The spaces that French writes before some signs do not end a line.
func TestFrenchSpaces(t *testing.T) {
	broken := regexp.MustCompile(`« | [»:;?!]`)
	for key, text := range catalogs["fr"] {
		if m := broken.FindString(text); m != "" {
			t.Errorf("%s: %q can end a line", key, m)
		}
	}
	d := open(t).demo
	l := locale{Lang: "fr", zone: time.UTC, now: time.Now()}
	for _, st := range d.Collector.States() {
		for _, doc := range st.Documents {
			texts := []contract.Text{doc.Title}
			for _, v := range doc.Views {
				texts = append(texts, v.Title, v.Note)
				for _, c := range v.Columns {
					texts = append(texts, c.Title)
					for _, s := range c.States {
						texts = append(texts, s.Label)
					}
				}
			}
			for _, text := range texts {
				if shown, _ := l.text(text); broken.MatchString(shown) {
					t.Errorf("%s: %q", doc.ID, shown)
				}
			}
		}
	}
	if got, _ := (locale{Lang: "en"}).text(contract.Text{"en": "a : b"}); got != "a : b" {
		t.Errorf("English is changed: %q", got)
	}
}

// Times are those of the configuration, and the page says which.
func TestTimeZone(t *testing.T) {
	d := open(t).demo
	zone := time.FixedZone("Test/Zone", 5*3600+1800)
	serve := func(zone *time.Location) *site {
		h, err := (&Server{Collector: d.Collector, Auth: auth.New(d.Users), Zone: zone, Refresh: time.Minute, Version: "test", Insecure: true, Demo: d}).Handler()
		if err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(h)
		t.Cleanup(server.Close)
		jar, _ := cookiejar.New(nil)
		return (&site{t, server.URL, d, &http.Client{Jar: jar}}).signIn()
	}
	s := serve(zone)
	body := s.get("/s/vpn/vpn/sessions")
	s.has(body, "Fuseau horaire : Test/Zone")
	times := regexp.MustCompile(`<time datetime="([^"]+)">([^<]+)</time>`).FindAllStringSubmatch(body, -1)
	if len(times) == 0 {
		t.Fatal("no time on the page")
	}
	for _, m := range times {
		at, _ := time.Parse(time.RFC3339, m[1])
		if want := at.In(zone).Format("02/01/2006 15:04"); m[2] != want {
			t.Errorf("%s is shown as %s", m[1], m[2])
		}
	}
	_, file := s.send("GET", "/s/vpn/vpn/sessions/csv", nil)
	s.has(file, "(Test/Zone)", strings.ReplaceAll(times[0][2], "/", "")[4:8])

	l := locale{Lang: "fr", zone: time.Local, now: time.Now()}
	if got := l.ZoneName(); got == "Local" || got == "" {
		t.Errorf("the time zone of the machine is named %q", got)
	}
	if got := (locale{zone: time.UTC, now: time.Now()}).ZoneName(); got != "UTC" {
		t.Error(got)
	}
}

// The cookie that opens Faraman is out of reach of scripts, of other sites and
// of connections in clear.
func TestSessionCookie(t *testing.T) {
	d := open(t).demo
	h, err := (&Server{Collector: d.Collector, Auth: auth.New(d.Users), Zone: time.UTC, Refresh: time.Minute, Version: "test"}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	one := d.Accounts()[0]
	r := httptest.NewRequest("POST", "https://faraman.example.org/login", strings.NewReader(url.Values{"name": {one[0]}, "password": {one[1]}, "code": {one[2]}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	got := w.Result().Cookies()
	if len(got) != 1 {
		t.Fatalf("%d cookies: %d", len(got), w.Code)
	}
	if c := got[0]; c.Name != "__Host-faraman" || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" || c.MaxAge != 0 || len(c.Value) < 40 {
		t.Errorf("%+v", c)
	}
	if hsts := w.Result().Header.Get("Strict-Transport-Security"); hsts != "max-age=31536000" {
		t.Errorf("HSTS: %q", hsts)
	}
	// Signing out takes it away.
	r = httptest.NewRequest("POST", "https://faraman.example.org/logout", nil)
	r.AddCookie(got[0])
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if c := w.Result().Cookies(); len(c) != 1 || c[0].Name != "__Host-faraman" || c[0].MaxAge >= 0 || !c[0].Secure {
		t.Errorf("%+v", c)
	}
}

// Signing in never leads to another site, whatever the link said.
func TestSignInLeadsNowhereElse(t *testing.T) {
	s := open(t)
	s.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for _, next := range []string{"//evil.example.org", "https://evil.example.org/", `/\evil.example.org`, "/\t/evil.example.org"} {
		one := s.demo.Accounts()[0]
		resp, _ := s.send("POST", "/login", url.Values{"name": {one[0]}, "password": {one[1]}, "code": {one[2]}, "next": {next}})
		if to := resp.Header.Get("Location"); resp.StatusCode == http.StatusSeeOther && to != "/" {
			t.Errorf("%q leads to %q", next, to)
		}
		// Now signed in, the page of sign-in leads on by itself.
		resp, _ = s.send("GET", "/login?"+url.Values{"next": {next}}.Encode(), nil)
		if to := resp.Header.Get("Location"); to != "/" {
			t.Errorf("signed in, %q leads to %q (%d)", next, to, resp.StatusCode)
		}
	}
}

// A form is small. A larger one is not read, by anyone.
func TestLargeFormsAreRefused(t *testing.T) {
	s := open(t)
	one := s.demo.Accounts()[0]
	form := url.Values{"name": {one[0]}, "password": {one[1]}, "code": {one[2]}, "next": {"/" + strings.Repeat("a", 17<<10)}}
	resp, _ := s.send("POST", "/login", form)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("a form of 17 KiB: %d", resp.StatusCode)
	}
	form.Set("next", "/"+strings.Repeat("a", 8<<10))
	s.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if resp, _ = s.send("POST", "/login", form); resp.StatusCode != http.StatusSeeOther {
		t.Errorf("a form of 8 KiB: %d", resp.StatusCode)
	}
}

type fixed struct{ contract.View }

func (f fixed) Read(context.Context) contract.Document {
	return contract.Document{Title: contract.Text{"en": "Test"}, Status: contract.StatusOK, ReadAt: time.Now(), Views: []contract.View{f.View}}
}

// showing starts an interface that has one table, and signs in.
func showing(t *testing.T, view contract.View) *site {
	t.Helper()
	d := open(t).demo
	c := collector.New([]collector.Source{{ID: "s", Name: "S", Runners: []*module.Runner{{ID: "m", Type: "m", Module: fixed{view}, Timeout: time.Second}}}}, nil, time.Minute)
	c.ReadAll(t.Context())
	h, err := (&Server{Collector: c, Auth: auth.New(d.Users), Zone: time.UTC, Refresh: time.Minute, Version: "test", Insecure: true, Demo: d}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	jar, _ := cookiejar.New(nil)
	return (&site{t, server.URL, d, &http.Client{Jar: jar}}).signIn()
}

// The file that a spreadsheet opens holds no formula, whoever chose the names.
func TestFormulasInAnExportedFile(t *testing.T) {
	evil := []string{"=cmd|' /C calc'!A0", "+1", "-1", "@SUM(A1)", "\t=1", "＝1", "fine"}
	view := contract.View{ID: "v", Kind: contract.KindTable, Title: contract.Text{"en": "V"},
		Columns: []contract.Column{{ID: "a", Title: contract.Text{"en": "A"}, Type: contract.TypeText}, {ID: "b", Title: contract.Text{"en": "B"}, Type: contract.TypeText}}}
	for _, name := range evil {
		view.Rows = append(view.Rows, []string{"x", name})
	}
	s := showing(t, view)
	_, body := s.send("GET", "/s/s/m/v/csv", nil, "Accept-Language", "en")
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(body, "\ufeff"))).ReadAll()
	if err != nil || len(rows) != len(evil)+1 {
		t.Fatalf("%d rows, %v: %s", len(rows), err, body)
	}
	for i, name := range evil {
		if want := map[bool]string{true: name, false: "'" + name}[name == "fine"]; rows[i+1][1] != want {
			t.Errorf("%q is written %q", name, rows[i+1][1])
		}
	}
}

// A page never holds more rows than a browser and the memory can take. The file
// has them all.
func TestLargeTables(t *testing.T) {
	view := func(rows int) contract.View {
		v := contract.View{ID: "v", Kind: contract.KindTable, Title: contract.Text{"en": "V"},
			Columns: []contract.Column{{ID: "a", Title: contract.Text{"en": "A"}, Type: contract.TypeText}}}
		for i := range rows {
			v.Rows = append(v.Rows, []string{fmt.Sprintf("name-%05d-%s", i, strings.Repeat("x", 200))})
		}
		return v
	}
	for rows, shown := range map[int]int{maxShown: maxShown, maxShown + 1: 100} {
		s := showing(t, view(rows))
		if body := s.get("/s/s/m/v"); strings.Contains(body, "page=all") != (shown == rows) {
			t.Errorf("%d rows: the button to show them all is wrong", rows)
		}
		body := s.get("/s/s/m/v?page=all")
		if n := strings.Count(body, `<th scope="row"`); n != shown || !strings.HasSuffix(strings.TrimSpace(body), "</html>") {
			t.Errorf("%d rows on the page of %d, want %d", n, rows, shown)
		}
		if _, file := s.send("GET", "/s/s/m/v/csv", nil); strings.Count(file, "name-") != rows {
			t.Errorf("%d rows in the file of %d", strings.Count(file, "name-"), rows)
		}
	}
}

// A page is sent as it is written, after a start that is kept: a fault gives an
// error, never half a page that looks whole.
func TestDraft(t *testing.T) {
	part := bytes.Repeat([]byte("x"), draftSize/2)
	w := httptest.NewRecorder()
	d := &draft{to: w, status: http.StatusNotFound, lang: "fr"}
	for i := range 6 {
		if n, err := d.Write(part); n != len(part) || err != nil {
			t.Fatal(n, err)
		}
		if d.start.Len() > draftSize || (w.Body.Len() > 0) != (i > 1) {
			t.Errorf("part %d: %d bytes kept, %d sent", i, d.start.Len(), w.Body.Len())
		}
	}
	if d.send() != nil || w.Body.Len() != 3*draftSize || w.Code != http.StatusNotFound || w.Header().Get("Content-Language") != "fr" {
		t.Errorf("%d bytes, status %d", w.Body.Len(), w.Code)
	}
}

// Large pages take memory: one person cannot ask for hundreds at once.
func TestTooManyPagesAtOnce(t *testing.T) {
	v := contract.View{ID: "v", Kind: contract.KindTable, Title: contract.Text{"en": "V"},
		Columns: []contract.Column{{ID: "a", Title: contract.Text{"en": "A"}, Type: contract.TypeText}},
		Rows:    slices.Repeat([][]string{{strings.Repeat("x", contract.MaxCellBytes)}}, maxShown)}
	s := showing(t, v)
	var open []*http.Response
	defer func() {
		for _, r := range open {
			_ = r.Body.Close()
		}
	}()
	for i := range pagesEach { // 32 MiB each, that nobody reads
		r, err := s.client.Get(s.url + "/s/s/m/v?page=all")
		if err != nil || r.StatusCode != http.StatusOK {
			t.Fatal(i, err)
		}
		open = append(open, r)
	}
	r, body := s.send("GET", "/", nil)
	if r.StatusCode != http.StatusServiceUnavailable || r.Header.Get("Retry-After") == "" {
		t.Errorf("one page too many: %d", r.StatusCode)
	}
	s.has(body, "Trop de pages à la fois")
}
