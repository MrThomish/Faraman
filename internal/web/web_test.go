package web

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MrThomish/faraman/internal/auth"
	"github.com/MrThomish/faraman/internal/collector"
	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/demo"
)

// site is the interface in front of the made-up services of the demonstration.
type site struct {
	*testing.T
	url    string
	demo   *demo.Demo
	client *http.Client
}

func open(t *testing.T) *site {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	d, err := demo.Start(ctx, "test", 180)
	if err != nil {
		t.Fatal(err)
	}
	d.Collector.ReadAll(ctx)
	faraman := &Server{Collector: d.Collector, Auth: auth.New(d.Users), Zone: time.UTC, Refresh: 10 * time.Second,
		Version: "test", Insecure: true, Demo: d, Mail: d, Certificate: d.Certificate}
	h, err := faraman.Handler()
	if err != nil {
		t.Fatal(err)
	}
	faraman.Start(ctx)
	s := httptest.NewServer(h)
	t.Cleanup(func() { s.Close(); cancel(); d.Close() })
	jar, _ := cookiejar.New(nil)
	return &site{t, s.URL, d, &http.Client{Jar: jar}}
}

func (s *site) send(method, path string, form url.Values, headers ...string) (*http.Response, string) {
	s.Helper()
	req, _ := http.NewRequest(method, s.url+path, strings.NewReader(form.Encode()))
	req.Header.Set("Accept-Language", "fr")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := s.client.Do(req)
	if err != nil {
		s.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func (s *site) get(path string) string {
	s.Helper()
	resp, body := s.send("GET", path, nil)
	if resp.StatusCode != http.StatusOK {
		s.Fatalf("GET %s: %d", path, resp.StatusCode)
	}
	if strings.Contains(body, "..<") {
		s.Errorf("GET %s: a sentence ends twice", path)
	}
	return body
}

func (s *site) signIn() *site {
	s.Helper()
	user, password, code := s.demo.Accounts()[0][0], s.demo.Accounts()[0][1], s.demo.Accounts()[0][2]
	_, body := s.send("POST", "/login", url.Values{"name": {user}, "password": {password}, "code": {code}})
	if !strings.Contains(body, "Vue d’ensemble") {
		s.Fatal("sign-in failed")
	}
	return s
}

// plain writes the spaces that hold a line together as ordinary ones.
var plain = strings.NewReplacer("\u00a0", " ", "\u202f", " ")

func (s *site) has(body string, texts ...string) {
	s.Helper()
	body = plain.Replace(body)
	for _, t := range texts {
		if !strings.Contains(body, plain.Replace(t)) {
			s.Errorf("missing: %s", t)
		}
	}
}

// The age of the data is a whole sentence, also before the first reading and
// when it failed.
func TestAgeIsOneSentence(t *testing.T) {
	d := open(t).demo
	c := collector.New([]collector.Source{{ID: "off", Name: "Off", URL: "https://127.0.0.1:1"}}, nil, time.Minute)
	h, err := (&Server{Collector: c, Auth: auth.New(d.Users), Zone: time.UTC, Refresh: time.Minute, Version: "test", Insecure: true, Demo: d}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(h)
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	s := (&site{t, server.URL, d, &http.Client{Jar: jar}}).signIn()
	s.has(s.get("/"), "<span>Première lecture en cours. Actualisez la page dans un instant.</span>")
	c.ReadAll(t.Context())
	s.has(s.get("/"), "<span>Jamais lu depuis le démarrage de Faraman.</span>")
}

func TestNothingIsVisibleWithoutSigningIn(t *testing.T) {
	s := open(t)
	for _, path := range []string{"/", "/layout", "/s/dhcp/dhcp/leases", "/s/dhcp/dhcp/leases/csv", "/machines", "/search?q=alice", "/anything", "/account", "/account/password", "/admin/users", "/admin/sessions", "/admin/new-user"} {
		resp, body := s.send("GET", path, nil)
		if resp.Request.URL.Path != "/login" {
			t.Errorf("%s leads to %s", path, resp.Request.URL.Path)
		}
		if strings.Contains(body, "198.18.") || strings.Contains(body, "DHCP-DEMO") {
			t.Errorf("%s shows data", path)
		}
	}
	if resp, body := s.send("GET", "/access?key=x", nil); resp.StatusCode != http.StatusNotFound || strings.Contains(body, "demo.") {
		t.Errorf("/access with a wrong key: %d", resp.StatusCode)
	}
	for _, path := range []string{"/help", "/display", "/privacy", "/healthz"} {
		if body := s.get(path); strings.Contains(body, "DHCP-DEMO") {
			t.Errorf("%s shows data", path)
		}
	}
}

func TestAcceptance(t *testing.T) {
	s := open(t).signIn()

	// Find a device by its name, its address and its hardware address.
	for _, q := range []string{"laptop-alice", "198.18.10.100", "02:00:5e:00:00:00", "02-00-5E-00-00-00", "0200.5e00.0000"} {
		body := s.get("/search?q=" + url.QueryEscape(q))
		s.has(body, "laptop-alice", "198.18.10.100", "Baux")
	}
	s.has(s.get("/search?q=laptop-alice"), "203.0.113.24", "Sessions") // also in the VPN
	s.has(s.get("/search?q=nowhere"), "Rien ne correspond")

	// Read every table.
	s.has(s.get("/s/dhcp/dhcp/subnets"), "198.18.10.0/24", "198.18.10.1", "Occupation")
	s.has(s.get("/s/dhcp/dhcp/options"), "domain-name-servers", "198.18.10.53", "Tous les réseaux")
	s.has(s.get("/s/dhcp/dhcp/reservations"), "scanner", "Aucun")
	s.has(s.get("/s/dhcp/dhcp/leases"), "Conflit d’adresse", "Page 1 sur 2")
	s.has(s.get("/s/vpn/vpn/sessions"), "phone-bob", "Pas encore accepté, ou refusé", "Lu il y a")
	s.has(s.get("/s/pve/pve/guests"), "wiki", "En marche", "Arrêtée", "Modèle", "Conteneur", "Sauvegarde")
	s.has(s.get("/s/pve/pve/nodes"), "pve-demo", "En ligne")
	s.has(s.get("/s/pve/pve/storage"), "nas-backup", "Disponible", "Pas de mesure récente")
	s.has(s.get("/s/pve/pve/network"), "02:00:5e:00:00:0d", "vmbr0", "Sans étiquette")
	s.has(s.get("/s/linux/linux/machine"), ">nas<", "Debian GNU/Linux 13 (trixie)", "4, dont 3 de sécurité")
	s.has(s.get("/s/linux/linux/updates"), "openssl", "3.5.4-1~deb13u2", "tzdata")
	s.has(s.get("/s/linux/linux/services"), "backup.service")
	s.has(s.get("/s/linux/linux/disks"), "/srv/files", "94\u00a0%")
	s.has(s.get("/s/linux/linux/certificates"), "wiki.example.org", "Expire bientôt", "Valide")
	s.has(s.get("/s/vpn/linux/integrity"), "37 différences", "51\u202f207", "jamais le nom d’un fichier")
	s.has(s.get("/s/pve/pve/backups"), "wiki", "Dernière réussie", "Trop ancienne")
	// A hardware address leads from the lease to the virtual machine.
	s.has(s.get("/search?q=02:00:5e:00:00:0d"), "Baux", "Cartes réseau", "PVE-DEMO")

	// Cut a source: the other one stays readable and the failure is explained.
	situation := func(source, name string) string {
		_, body := s.send("POST", "/demo", url.Values{"source": {source}, "situation": {name}})
		return body
	}
	s.has(situation("vpn", "down"), "Lecture impossible", "l’agent ne fonctionne pas", "1 source sur 5")
	s.has(s.get("/s/vpn/vpn/sessions"), "phone-bob", "Données anciennes")
	s.has(s.get("/s/dhcp/dhcp/leases"), "Données à jour", "laptop-alice")
	s.has(s.get("/search?q=alice"), "La recherche est incomplète", "VPN-DEMO")
	s.has(situation("vpn", "stopped"), "OpenVPN ne met plus à jour")
	s.has(situation("vpn", "unknown"), "Non pris en charge")
	s.has(situation("pve", "refused"), "refuse le jeton")
	s.has(s.get("/s/pve/pve/guests"), "wiki", "Données anciennes")
	s.has(situation("pve", "writer"), "Faraman refuse de l’utiliser")
	s.has(situation("pve", "stopped"), "pvestatd", "Incomplet")
	s.has(situation("pve", "down"), "pveproxy")
	s.has(situation("pve", "unknown"), "Faraman connaît la version 9")
	if body := situation("pve", "ok"); strings.Contains(body, "Faraman connaît") {
		t.Error("the failure of Proxmox VE stays after the repair")
	}
	if body := situation("vpn", "ok"); strings.Contains(body, "Non pris en charge") {
		t.Error("the failure stays after the repair")
	}
}

func TestVersionOfTheAgents(t *testing.T) {
	s := open(t).signIn()
	situation := func(name string) string {
		_, body := s.send("POST", "/demo", url.Values{"source": {"dhcp"}, "situation": {name}})
		return body
	}
	// Three agents that read a service, and Proxmox VE which has none.
	if n := strings.Count(s.get("/"), "Agent Faraman, version test"); n != 3 {
		t.Errorf("%d agents give the version of the interface", n)
	}
	for name, text := range map[string]string{
		"other-agent": "L’agent est en version 0.0.1 de Faraman, et l’interface en version test.",
		"old-agent":   "L’agent ne donne pas sa version, car il est plus ancien que l’interface, qui est en version test.",
	} {
		body := situation(name)
		s.has(body, text, "Les 5 sources répondent.") // the data itself is right
		// One of them gives two services: OpenVPN and WireGuard. The machines only
		// say when something is wrong.
		if n := strings.Count(body, "Données à jour"); n != 5 {
			t.Errorf("%s: %d services with data up to date", name, n)
		}
	}
	// Nobody knows what an agent that does not answer has become.
	if n := strings.Count(situation("down"), "gent Faraman, version"); n != 2 {
		t.Errorf("%d versions while an agent is cut off", n)
	}
}

func TestMenuFoldsTheServices(t *testing.T) {
	s := open(t).signIn()
	unfolded := func(path string) string {
		t.Helper()
		body := s.get(path)
		var ids []string
		for _, m := range regexp.MustCompile(`<details data-source="([^"]*)" open>`).FindAllStringSubmatch(body, -1) {
			ids = append(ids, m[1])
		}
		return strings.Join(ids, " ")
	}
	if got := unfolded("/"); got != "" {
		t.Errorf("unfolded at first: %s", got)
	}
	// The link of the current page is always visible.
	if got := unfolded("/s/vpn/vpn/sessions"); got != "vpn" {
		t.Errorf("unfolded on a page of the VPN: %s", got)
	}
	// What the reader unfolded stays so. Unknown names are ignored.
	base, _ := url.Parse(s.url)
	s.client.Jar.SetCookies(base, []*http.Cookie{{Name: "faraman-menu", Value: "pve.gone.<b>..dhcp"}})
	if got := unfolded("/"); got != "dhcp pve" {
		t.Errorf("unfolded by the reader: %s", got)
	}
	if got := unfolded("/s/vpn/vpn/sessions"); got != "dhcp vpn pve" {
		t.Errorf("unfolded on a page of the VPN: %s", got)
	}
}

func TestMenuWithoutTables(t *testing.T) {
	l := locale{Lang: "en", zone: time.UTC, now: time.Now()}
	s := &Server{}
	if _, err := s.Handler(); err != nil {
		t.Fatal(err)
	}
	m := menu(l, []collector.State{{Source: collector.Source{ID: "vpn", Name: "VPN"}}}, "/", nil)
	var out strings.Builder
	if err := s.pages["help"].Execute(&out, page{locale: l, User: "demo", Menu: m}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), l.T("menu.empty")) {
		t.Error("a service that was never read is not explained")
	}
}

func rowHeaders(body string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`(?s)<th scope="row">.*?>([^<>]+)</span>(?:</a>)?</th>`).FindAllStringSubmatch(body, -1) {
		out = append(out, strings.TrimSpace(m[1]))
	}
	return out
}

func TestSortFilterAndPages(t *testing.T) {
	s := open(t).signIn()
	const path = "/s/dhcp/dhcp/leases"
	if n := len(rowHeaders(s.get(path))); n != 100 {
		t.Errorf("%d rows on the first page", n)
	}
	if n := len(rowHeaders(s.get(path + "?page=2"))); n != 80 {
		t.Errorf("%d rows on the second page", n)
	}
	if n := len(rowHeaders(s.get(path + "?page=all"))); n != 180 {
		t.Errorf("%d rows in all", n)
	}
	// 198.18.10.20 comes before 198.18.10.100: addresses are not sorted as text.
	up := rowHeaders(s.get(path + "?sort=ip&page=all"))
	down := rowHeaders(s.get(path + "?sort=ip&dir=desc&page=all"))
	if up[0] != "198.18.10.20" || up[2] != "198.18.10.100" {
		t.Errorf("order: %v", up[:3])
	}
	slices.Reverse(down)
	if !slices.Equal(up, down) {
		t.Error("the two orders do not match")
	}
	body := s.get(path + "?is-state=declined")
	if n := len(rowHeaders(body)); n != 1 {
		t.Errorf("%d conflicts", n)
	}
	s.has(body, "1 ligne sur 180")
	// Unknown values in an old bookmark are ignored.
	if n := len(rowHeaders(s.get(path + "?is-state=x&sort=y&page=-4&dir=z"))); n != 100 {
		t.Errorf("%d rows with an old bookmark", n)
	}
}

func TestNumbersInTextsSortAsNumbers(t *testing.T) {
	s := open(t).signIn()
	const path = "/s/pve/pve/guests"
	if got := rowHeaders(s.get(path + "?sort=vmid&dir=desc")); got[0] != "debian-template" || got[1] != "wiki" {
		t.Errorf("order: %v", got)
	}
	got := []string{"b", "1000", "9", "A", "200"}
	slices.SortFunc(got, compareText)
	if want := []string{"9", "200", "1000", "A", "b"}; !slices.Equal(got, want) {
		t.Errorf("order: %v", got)
	}
}

// A port or the identifier of a network is not a quantity.
func TestIdentifiersAreNotGrouped(t *testing.T) {
	s := open(t).signIn()
	if body := s.get("/s/vpn/wireguard/interfaces"); !strings.Contains(body, ">51820<") {
		t.Error("the port of WireGuard is not written as it is typed")
	}
	for _, st := range s.demo.Collector.States() {
		for _, d := range st.Documents {
			for _, v := range d.Views {
				for _, c := range v.Columns {
					if (c.ID == "port" || c.ID == "id") && c.Type != contract.TypeText {
						t.Errorf("%s/%s/%s: %s is a %s", st.ID, d.ID, v.ID, c.ID, c.Type)
					}
				}
			}
		}
	}
}

// What was fine at the last reading may no longer be. A problem stays one.
func TestOldDataIsNotShownAsGood(t *testing.T) {
	s := open(t).signIn()
	s.arrange("add", "vpn/wireguard/peers")
	pages := []string{"/s/vpn/vpn/sessions", "/s/vpn/wireguard/peers", "/s/dhcp/dhcp/leases", "/s/pve/pve/guests", "/s/linux/linux/certificates",
		"/s/ntp/time/sources", "/search?q=alice", "/machines", "/"}
	// The state of the source itself stays out of this, also beside the name of a
	// machine: only tables count.
	tables, names := regexp.MustCompile(`(?s)<tbody>.*?</tbody>`), regexp.MustCompile(`(?s)<th scope="row">.*?</th>`)
	tones := func(path string) (good, neutral, bad int) {
		body := names.ReplaceAllString(strings.Join(tables.FindAllString(s.get(path), -1), ""), "")
		return strings.Count(body, `class="tone good"`), strings.Count(body, `class="tone neutral"`), strings.Count(body, `class="tone bad"`)
	}
	all := func(situation string) {
		for _, source := range []string{"dhcp", "vpn", "pve", "ntp", "linux"} {
			s.send("POST", "/demo", url.Values{"source": {source}, "situation": {situation}})
		}
	}
	before := map[string][3]int{}
	for _, path := range pages {
		good, neutral, bad := tones(path)
		if good == 0 {
			t.Errorf("%s: nothing is good before the failure", path)
		}
		before[path] = [3]int{good, neutral, bad}
	}
	if before["/s/dhcp/dhcp/leases"][2] == 0 {
		t.Error("no problem to look for in the leases")
	}
	all("down")
	for _, path := range pages {
		was := before[path]
		if good, neutral, bad := tones(path); good != 0 || neutral != was[0]+was[1] || bad != was[2] {
			t.Errorf("%s: %d good, %d neutral and %d bad, after %v", path, good, neutral, bad, was)
		}
	}
	s.has(s.get("/s/vpn/vpn/sessions"), "Connecté", "Données anciennes")
	all("ok")
	for _, path := range pages {
		if good, _, _ := tones(path); good != before[path][0] {
			t.Errorf("%s: %d good after the repair, %d before", path, good, before[path][0])
		}
	}
}

// Far from the page, the name of the file still says when its data was read, and
// whether it is old or incomplete.
func TestNameOfCSV(t *testing.T) {
	s := open(t).signIn()
	name := func(path string) string {
		resp, _ := s.send("GET", path+"/csv", nil)
		return resp.Header.Get("Content-Disposition")
	}
	for _, c := range []struct{ source, situation, path, want string }{
		{"vpn", "ok", "/s/vpn/vpn/sessions", `vpn-vpn-sessions-\d{8}-\d{4}`},
		{"vpn", "stopped", "/s/vpn/vpn/sessions", `vpn-vpn-sessions-donnees-incompletes-\d{8}-\d{4}`},
		{"vpn", "unknown", "/s/vpn/vpn/sessions", `vpn-vpn-sessions-donnees-anciennes-\d{8}-\d{4}`},
		{"vpn", "down", "/s/vpn/wireguard/peers", `vpn-wireguard-peers-donnees-anciennes-\d{8}-\d{4}`},
		{"pve", "refused", "/s/pve/pve/guests", `pve-pve-guests-donnees-anciennes-\d{8}-\d{4}`},
	} {
		s.send("POST", "/demo", url.Values{"source": {c.source}, "situation": {c.situation}})
		if got := name(c.path); !regexp.MustCompile(`^attachment; filename="faraman-` + c.want + `\.csv"$`).MatchString(got) {
			t.Errorf("%s: %s", c.situation, got)
		}
	}
}

func TestCSV(t *testing.T) {
	s := open(t).signIn()
	resp, body := s.send("GET", "/s/dhcp/dhcp/leases/csv?q=alice", nil)
	if !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment; filename=\"faraman-dhcp-dhcp-leases-") {
		t.Error(resp.Header.Get("Content-Disposition"))
	}
	lines := strings.Split(strings.TrimSpace(body), "\r\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "\ufeffAdresse;Nom;") || !strings.HasPrefix(lines[1], "198.18.10.100;laptop-alice;") {
		t.Errorf("%q", lines)
	}
	for in, want := range map[string]string{"=1+1": "'=1+1", "@x": "'@x", "-2": "'-2", "\n=1": "'\n=1", "＝1+1": "'＝1+1", "laptop": "laptop", "": ""} {
		if got := harmless(in); got != want {
			t.Errorf("%q becomes %q", in, got)
		}
	}
}

// Who saved a table is written, not what this person was looking for.
func TestExportIsWrittenInTheLog(t *testing.T) {
	s := open(t).signIn()
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(before)
	s.get("/s/dhcp/dhcp/leases/csv?q=alice")
	if got := log.String(); !strings.Contains(got, "address=127.0.0.1 user=demo table=dhcp/dhcp/leases") || strings.Contains(got, "alice") {
		t.Error(got)
	}
}

func TestForeignRequestsAreRefused(t *testing.T) {
	s := open(t).signIn()
	for _, path := range []string{"/logout", "/display", "/layout", "/demo", "/login"} {
		resp, _ := s.send("POST", path, url.Values{}, "Sec-Fetch-Site", "cross-site")
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s: %d", path, resp.StatusCode)
		}
	}
	s.get("/") // still signed in
}

func TestSignOut(t *testing.T) {
	s := open(t).signIn()
	s.send("POST", "/logout", url.Values{})
	if resp, _ := s.send("GET", "/", nil); resp.Request.URL.Path != "/login" {
		t.Error("still signed in")
	}
}

func TestRedirectionStaysInside(t *testing.T) {
	for next, want := range map[string]string{
		"/s/a/b/c?q=x": "/s/a/b/c?q=x", "": "/", "//evil.example": "/", "https://evil.example/": "/",
		`/\evil.example`: "/", "/\t/evil.example": "/", "javascript:alert(1)": "/", "/login?next=/": "/", "x": "/",
	} {
		if got := local(next); got != want {
			t.Errorf("%q leads to %q", next, got)
		}
	}
}

func TestHeaders(t *testing.T) {
	s := open(t).signIn()
	resp, body := s.send("GET", "/", nil)
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || strings.Contains(csp, "unsafe") {
		t.Errorf("policy: %s", csp)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Error("pages can be cached")
	}
	if regexp.MustCompile(`(?:src|href|action)="(?:https?:)?//`).MatchString(body) {
		t.Error("a page loads something from outside")
	}
	if strings.Contains(body, " style=") || strings.Contains(body, "onclick") {
		t.Error("inline style or script")
	}
}

func TestHostileNamesAreOnlyText(t *testing.T) {
	l := locale{Lang: "en", zone: time.UTC, now: time.Now()}
	evil := `<script>alert(1)</script>`
	v := contract.View{ID: "v", Kind: contract.KindTable, Title: contract.Text{"en": evil},
		Columns: []contract.Column{{ID: "a", Title: contract.Text{"en": evil}, Type: contract.TypeText}},
		Rows:    [][]string{{evil}}}
	s := &Server{}
	if _, err := s.Handler(); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	err := s.pages["view"].Execute(&out, page{locale: l, Body: viewPage{Title: evil, Source: evil, Table: l.table(&v, "/s/a/b/v", nil)}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), evil) || !strings.Contains(out.String(), "&lt;script&gt;") {
		t.Error("a name is not escaped")
	}
}

func TestCatalogsMatch(t *testing.T) {
	holes := regexp.MustCompile(`\{\w+\}`)
	for _, l := range Languages[1:] {
		for key, text := range catalogs["en"] {
			other, ok := catalogs[l.Code][key]
			if !ok {
				t.Errorf("%s: %s is missing", l.Code, key)
				continue
			}
			a, b := holes.FindAllString(text, -1), holes.FindAllString(other, -1)
			slices.Sort(a)
			slices.Sort(b)
			if !slices.Equal(a, b) {
				t.Errorf("%s: %s has %v instead of %v", l.Code, key, b, a)
			}
		}
		if len(catalogs[l.Code]) != len(catalogs["en"]) {
			t.Errorf("%s has %d texts instead of %d", l.Code, len(catalogs[l.Code]), len(catalogs["en"]))
		}
	}
}

func TestEveryTextExists(t *testing.T) {
	files, _ := templateFiles.ReadDir("templates")
	for _, f := range files {
		b, _ := templateFiles.ReadFile("templates/" + f.Name())
		for _, m := range regexp.MustCompile(`\.T "([^"]+)"`).FindAllStringSubmatch(string(b), -1) {
			if _, ok := catalogs["en"][m[1]]; !ok {
				t.Errorf("%s: %s does not exist", f.Name(), m[1])
			}
		}
	}
}

func TestFormats(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	en, fr := locale{"en", time.UTC, now}, locale{"fr", time.UTC, now}
	for got, want := range map[string]string{
		en.bytes(1536):                     "1.5\u00a0KiB",
		fr.bytes(1536):                     "1,5\u00a0Kio",
		fr.bytes(0):                        "0\u00a0o",
		en.number(1234567):                 "1,234,567",
		fr.exactDuration(5400):             "1\u00a0h 30\u00a0min",
		en.relative(now.Add(-time.Minute)): "60 s ago",
		fr.relative(now.Add(time.Hour)):    "dans 60\u00a0min",
		fr.T("overview.rows", "n", 0):      "0 ligne",
		en.T("overview.rows", "n", 0):      "0 rows",
	} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
