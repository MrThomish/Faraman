package web

import (
	"encoding/json"
	"html"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MrThomish/faraman/internal/auth"
)

// as opens the same site in another browser, signed in with an account of the
// demonstration.
func (s *site) as(name string) *site {
	s.Helper()
	jar, _ := cookiejar.New(nil)
	other := &site{s.T, s.url, s.demo, &http.Client{Jar: jar}}
	for _, one := range s.demo.Accounts() {
		if one[0] == name {
			if _, body := other.send("POST", "/login", url.Values{"name": {name}, "password": {one[1]}, "code": {one[2]}}); !strings.Contains(body, "Vue d’ensemble") {
				s.Fatal("sign-in failed")
			}
			return other
		}
	}
	s.Fatalf("%s cannot sign in", name)
	return nil
}

// admin signs in with an administrator whose session is confirmed. Codes work
// once, so another account confirms with the code of the same moment.
func admin(t *testing.T) *site {
	t.Helper()
	s := open(t)
	s.Helper()
	secret := auth.NewSecret()
	if err := s.demo.Users.Change(func(a *auth.Accounts) error {
		a.BuiltIn().TOTP = secret
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// The code of the previous period signs in, the current one confirms. Near
	// the end of a period, the first one would be refused a moment later.
	if left := 30*time.Second - time.Duration(time.Now().UnixNano())%(30*time.Second); left < 3*time.Second {
		time.Sleep(left)
	}
	before, _ := auth.Code(secret, time.Now().Add(-30*time.Second))
	now, _ := auth.Code(secret, time.Now())
	if _, body := s.send("POST", "/login", url.Values{"name": {"demo"}, "password": {"faraman-demo"}, "code": {before}}); !strings.Contains(body, "Vue d’ensemble") {
		t.Fatal("sign-in failed")
	}
	resp, body := s.send("POST", "/admin/new-group", url.Values{"name": {"Network"}, "source": {"dhcp"}, "current-password": {"faraman-demo"}, "current-code": {now}})
	if resp.Request.URL.Path != "/admin/groups" {
		t.Fatalf("not confirmed: %s", body)
	}
	return s
}

func (s *site) lacks(body string, texts ...string) {
	s.Helper()
	body = plain.Replace(body)
	for _, t := range texts {
		if strings.Contains(body, plain.Replace(t)) {
			s.Errorf("should not be there: %s", t)
		}
	}
}

func (s *site) status(method, path string, form url.Values) int {
	s.Helper()
	resp, _ := s.send(method, path, form)
	return resp.StatusCode
}

var linkPattern = regexp.MustCompile(`value="http://[^"]*(/access\?key=[A-Z2-7]+)"`)

func (s *site) link(body string) string {
	s.Helper()
	m := linkPattern.FindStringSubmatch(body)
	if m == nil {
		s.Fatalf("no link in: %s", body)
	}
	return m[1]
}

func field(body, name string) string {
	m := regexp.MustCompile(`name="` + name + `" value="([^"]*)"`).FindStringSubmatch(body)
	if m == nil {
		return ""
	}
	return html.UnescapeString(m[1])
}

func TestAUserSeesOnlyTheirSources(t *testing.T) {
	s := open(t).as("guest")
	home := s.get("/")
	s.has(home, "VPN-DEMO", "La source répond")
	for _, path := range []string{"/", "/machines", "/search?q=alice", "/search?q=nas", "/search?q=LINUX", "/device?mac=02:00:5e:00:00:0d", "/device?mac=02:00:5e:00:00:00", "/s/vpn/vpn/sessions", "/s/vpn/linux/machine", "/account", "/help", "/display", "/missing"} {
		_, body := s.send("GET", path, nil)
		s.lacks(body, "DHCP-DEMO", "PVE-DEMO", "NTP-DEMO", "LINUX-DEMO", "198.18.10.", "Administration", "/admin/")
	}
	s.has(s.get("/s/vpn/vpn/sessions"), "phone-bob")
	for _, path := range []string{"/s/dhcp/dhcp/leases", "/s/dhcp/dhcp/leases/csv", "/s/pve/pve/guests", "/s/pve/pve/guests/csv", "/s/dhcp/linux/machine", "/s/linux/linux/machine"} {
		resp, body := s.send("GET", path, nil)
		_, unknown := s.send("GET", strings.Replace(path, "/s/", "/s/no-such-", 1), nil)
		if resp.StatusCode != http.StatusNotFound || len(body)-len(unknown) > 0 && !strings.Contains(body, "Page introuvable") {
			t.Errorf("%s: %d", path, resp.StatusCode)
		}
	}
	// Nor can a layout of the overview reach the others, chosen or made up.
	for _, block := range []string{"dhcp", "dhcp/dhcp/leases"} {
		_, body := s.send("POST", "/layout", url.Values{"do": {"add"}, "block": {block}})
		s.lacks(body, "dhcp")
	}
	for _, path := range []string{"/", "/?did=add&block=dhcp", "/?did=remove&block=dhcp&at=0"} {
		_, body := s.send("GET", path, nil, "Cookie", "faraman-overview=dhcp.dhcp/dhcp/leases.pve/pve/guests")
		s.has(body, "VPN-DEMO")
		s.lacks(body, "dhcp", "198.18.10.", "pve")
	}
	// A source that fails is not named to those who may not see it.
	open(t).signIn()
	if err := s.demo.Apply("dhcp", "down"); err != nil {
		t.Fatal(err)
	}
	s.demo.Collector.ReadAll(t.Context())
	s.lacks(s.get("/search?q=alice"), "DHCP-DEMO", "La recherche est incomplète")
}

// Every page reads sources through states, which applies the rights.
func TestPagesDoNotGoRoundTheRights(t *testing.T) {
	allowed := map[string]int{
		"web.go":      1, // states itself
		"accounts.go": 2, // names of the sources, for administrators and for one's own list
	}
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		b, _ := os.ReadFile(f.Name())
		if n := strings.Count(string(b), "Collector.States()"); n != allowed[f.Name()] {
			t.Errorf("%s reads the collector directly %d times instead of %d: use s.states(r)", f.Name(), n, allowed[f.Name()])
		}
	}
}

func TestAdministrationIsHiddenFromOthers(t *testing.T) {
	s := open(t).as("guest")
	for _, path := range []string{"/admin/users", "/admin/groups", "/admin/sessions", "/admin/new-user", "/admin/new-group", "/admin/users/demo",
		"/admin/users/demo/edit", "/admin/users/demo/block", "/admin/users/demo/reset", "/admin/users/demo/delete", "/admin/groups/remote",
		"/admin/groups/remote/delete", "/admin/sessions/x/end"} {
		for _, method := range []string{"GET", "POST"} {
			if code := s.status(method, path, url.Values{"name": {"mallory"}, "role": {"admin"}, "all": {"yes"}}); code != http.StatusNotFound {
				t.Errorf("%s %s: %d", method, path, code)
			}
		}
	}
	if a, _ := s.demo.Users.Read(); len(a.Users) != 2 || len(a.Groups) != 1 || a.User("demo").Blocked {
		t.Error("something changed")
	}
}

func TestAChangeAsksForThePasswordAndACode(t *testing.T) {
	s := open(t).signIn()
	form := url.Values{"name": {"claire"}, "email": {"claire@example.org"}, "role": {"admin"}}
	resp, body := s.send("POST", "/admin/new-user", form)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("without a password: %d", resp.StatusCode)
	}
	// What was typed is kept, and the reason is told. Nothing was asked for yet,
	// so that nothing is said to be wrong and no try is counted.
	s.has(body, "Plus de 10 minutes ont passé", `name="current-code"`, `value="claire"`, `value="claire@example.org"`, `value="admin" checked`, "Erreur – Nouveau compte")
	form.Set("current-password", "")
	if _, body = s.send("POST", "/admin/new-user", form); true {
		s.has(body, "Le mot de passe ou le code est faux", `value="claire"`)
	}
	for _, path := range []string{"/admin/users/guest/block", "/admin/users/guest/delete", "/admin/users/guest/reset", "/admin/users/guest/edit",
		"/admin/groups/remote", "/admin/groups/remote/delete", "/account/password"} {
		if code := s.status("POST", path, url.Values{"name": {"x"}, "what": {"both"}, "new-password": {"a long enough sentence"}, "again": {"a long enough sentence"}}); code == http.StatusOK || code == http.StatusSeeOther {
			t.Errorf("%s: %d", path, code)
		}
	}
	if a, _ := s.demo.Users.Read(); len(a.Users) != 2 || len(a.Groups) != 1 || a.User("guest").Blocked || !a.User("guest").Ready() {
		t.Error("something changed")
	}
}

func TestLifeOfAnAccount(t *testing.T) {
	s := admin(t)
	groups, _ := s.demo.Users.Read()
	network := groups.Groups[1].ID
	_, body := s.send("POST", "/admin/new-user", url.Values{"name": {" Claire "}, "email": {"claire@example.org"}, "role": {"user"}, "group": {network, "unknown"}})
	s.has(body, "Lien d’accès pour claire", "Copiez-le maintenant")
	link := s.link(body)
	s.has(s.get("/admin/users"), "claire", "En attente de la personne", "claire@example.org")

	// The person chooses. Reading the page does not use the link up.
	jar, _ := cookiejar.New(nil)
	claire := &site{t, s.url, s.demo, &http.Client{Jar: jar}}
	claire.get(link)
	page := claire.get(link)
	claire.has(page, `value="claire"`, `role="img"`, "Clé")
	choose := func(page, password, again string) (*http.Response, string) {
		code := regexp.MustCompile(`nouvelle clé est (\d{6})`).FindStringSubmatch(page)
		return claire.send("POST", "/access", url.Values{"key": {field(page, "key")}, "sealed": {field(page, "sealed")},
			"new-password": {password}, "again": {again}, "code": {code[1]}})
	}
	_, refused := choose(page, "Tr0uble-in-Paris", "another")
	claire.has(refused, "Les deux mots de passe sont différents")
	if field(refused, "sealed") != field(page, "sealed") {
		t.Error("the person must scan again")
	}
	_, refused = choose(page, "claire-12345678", "claire-12345678")
	claire.has(refused, "trop court")
	_, refused = claire.send("POST", "/access", url.Values{"key": {field(page, "key")}, "sealed": {"forged"}, "new-password": {"Tr0uble-in-Paris"}, "again": {"Tr0uble-in-Paris"}})
	claire.has(refused, "Cette page était trop ancienne")
	resp, body := choose(page, "Tr0uble-in-Paris", "Tr0uble-in-Paris")
	if resp.Request.URL.Path != "/login" {
		t.Fatalf("refused: %s", body)
	}
	claire.has(body, "Votre accès est prêt")
	if resp, _ := claire.send("GET", link, nil); resp.StatusCode != http.StatusNotFound {
		t.Error("the link works twice")
	}

	// She sees what her group gives.
	all, _ := s.demo.Users.Read()
	next, _ := auth.Code(all.User("claire").TOTP, time.Now().Add(30*time.Second))
	_, home := claire.send("POST", "/login", url.Values{"name": {"claire"}, "password": {"Tr0uble-in-Paris"}, "code": {next}})
	claire.has(home, "DHCP-DEMO")
	claire.lacks(home, "VPN-DEMO", "PVE-DEMO", "Administration")
	claire.has(claire.get("/account"), "Network", "DHCP-DEMO", "Utilisateur", "127.0.0.1")
	s.has(s.get("/admin/sessions"), "claire", "Cette session", "Mettre fin")
	s.has(s.get("/admin/users/claire"), "Actif", "Bloquer", "Réinitialiser", "Supprimer")

	// Her rights change at once.
	edit := func(group string) string {
		_, body := s.send("POST", "/admin/users/claire/edit", url.Values{"seen": {field(s.get("/admin/users/claire/edit"), "seen")}, "role": {"user"}, "group": {group}})
		return body
	}
	s.has(edit("remote"), "Vos modifications sont enregistrées")
	if home = claire.get("/"); strings.Contains(home, "DHCP-DEMO") || !strings.Contains(home, "VPN-DEMO") {
		t.Error("the change of group waits")
	}
	s.send("POST", "/admin/groups/remote/delete", url.Values{})
	claire.has(claire.get("/"), "Aucune source n’est visible")

	out := func(what string) {
		t.Helper()
		if resp, _ := claire.send("GET", "/", nil); resp.Request.URL.Path != "/login" {
			t.Errorf("%s: still signed in", what)
		}
	}
	id := regexp.MustCompile(`/admin/sessions/[A-Z2-7]+/end`).FindString(s.get("/admin/users/claire"))
	s.has(s.get(id), "Mettre fin à une session de claire")
	_, body = s.send("POST", id, url.Values{})
	s.has(body, "La session est fermée")
	out("session ended")
	_, body = s.send("POST", "/admin/users/claire/block", url.Values{})
	s.has(body, "Le compte est bloqué", "Débloquer")
	_, body = s.send("POST", "/admin/users/claire/unblock", url.Values{})
	s.has(body, "peut de nouveau se connecter")
	_, body = s.send("POST", "/admin/users/claire/reset", url.Values{"what": {"code"}})
	link = s.link(body)
	page = claire.get(link)
	claire.has(page, "Votre mot de passe ne change pas", "Mot de passe actuel", "Clé")
	claire.lacks(page, "Nouveau mot de passe")
	_, body = s.send("POST", "/admin/users/claire/delete", url.Values{})
	s.has(body, "Le compte est supprimé")
	s.lacks(body, ">claire<")
	if resp, _ := claire.send("GET", link, nil); resp.StatusCode != http.StatusNotFound {
		t.Error("the link of a deleted account works")
	}
}

func TestOwnAccount(t *testing.T) {
	s := admin(t)
	_, body := s.send("POST", "/account/password", url.Values{"new-password": {"Tr0uble-in-Paris"}, "again": {"Tr0uble-in-Pari"}})
	s.has(body, "Les deux mots de passe sont différents")
	_, body = s.send("POST", "/account/password", url.Values{"new-password": {"Tr0uble-in"}, "again": {"Tr0uble-in"}})
	s.has(body, "trop court")
	_, body = s.send("POST", "/account/password", url.Values{})
	s.has(body, "trop court")
	_, body = s.send("POST", "/account/password", url.Values{"new-password": {"Tr0uble-in-Paris"}, "again": {"Tr0uble-in-Paris"}})
	s.has(body, "Votre mot de passe est changé")

	_, body = s.send("POST", "/account/email", url.Values{"email": {"demo"}})
	s.has(body, "Elle doit ressembler à nom@example.org", `value="demo"`)
	_, body = s.send("POST", "/account/email", url.Values{"email": {"demo@example.org"}})
	s.has(body, "Votre adresse e-mail est changée", "demo@example.org")

	page := s.get("/account/code")
	code := regexp.MustCompile(`nouvelle clé est (\d{6})`).FindStringSubmatch(page)[1]
	_, body = s.send("POST", "/account/code", url.Values{"sealed": {field(page, "sealed")}, "code": {"000000"}})
	s.has(body, "Le code est faux")
	_, body = s.send("POST", "/account/code", url.Values{"sealed": {field(page, "sealed")}, "code": {code}})
	s.has(body, "Votre second facteur est changé")
	s.get("/admin/users") // still signed in

	// An administrator does not harm their own account by mistake.
	s.lacks(s.get("/admin/users/demo"), "/admin/users/demo/block", "/admin/users/demo/delete", "/admin/users/demo/reset")
	for _, action := range []string{"block", "delete", "reset"} {
		_, body := s.send("POST", "/admin/users/demo/"+action, url.Values{"what": {"both"}})
		s.has(body, "votre propre compte")
	}
	s.has(s.get("/admin/users/demo/edit"), "reste toujours administrateur")
}

// A person can read and take away all that is kept about them, and nothing
// about others.
func TestOwnData(t *testing.T) {
	s := open(t).as("guest")
	if err := s.demo.Users.Change(func(a *auth.Accounts) error {
		a.User("guest").Email = "guest@example.org"
		a.User("demo").Email = "demo@example.org"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	all, _ := s.demo.Users.Read()
	guest := all.User("guest")
	page := s.get("/account")
	s.has(page, "guest@example.org", "127.0.0.1", "Remote access", "/account/data")
	resp, body := s.send("GET", "/account/data", nil)
	if !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Error("the file is not offered for download")
	}
	var data struct {
		Name     string
		Email    string
		Groups   []string
		Sessions []struct{ Address string } `json:"open_sessions"`
	}
	if err := json.Unmarshal([]byte(body), &data); err != nil {
		t.Fatal(err)
	}
	if data.Name != "guest" || data.Email != "guest@example.org" || len(data.Groups) != 1 || len(data.Sessions) != 1 || data.Sessions[0].Address != "127.0.0.1" {
		t.Errorf("incomplete: %s", body)
	}
	for _, text := range []string{page, body} {
		s.lacks(text, guest.TOTP, guest.Password, "argon2", "demo@example.org")
	}
}

// The log says who did what, without what people type nor their address.
func TestTheLogKeepsNoSecret(t *testing.T) {
	var log strings.Builder
	old := slog.Default()
	defer slog.SetDefault(old)
	var mu sync.Mutex
	slog.SetDefault(slog.New(slog.NewTextHandler(writer(func(b []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return log.Write(b)
	}), nil)))
	s := admin(t)
	s.send("POST", "/login", url.Values{"name": {"my-secret-password"}, "password": {"other"}, "code": {"000000"}})
	_, body := s.send("POST", "/admin/new-user", url.Values{"name": {"claire"}, "email": {"claire@example.org"}, "role": {"user"}})
	link := s.link(body)
	s.get(link)
	s.send("POST", "/admin/users/claire/block", url.Values{})
	s.send("POST", "/admin/users/claire/reset", url.Values{"what": {"both"}})
	s.send("POST", "/account/email", url.Values{"email": {"demo@example.org"}})
	s.send("POST", "/admin/users/claire/delete", url.Values{})
	mu.Lock()
	defer mu.Unlock()
	s.has(log.String(), `action="save group" on=Network by=demo`, "action=create on=claire by=demo", "action=block on=claire by=demo",
		"action=reset on=claire by=demo", "action=delete on=claire by=demo", `action="own email" on=demo by=demo`, "sign-in refused")
	s.lacks(log.String(), "my-secret-password", "example.org", strings.TrimPrefix(link, "/access?key="))
}

type writer func([]byte) (int, error)

func (w writer) Write(b []byte) (int, error) { return w(b) }

// An installation of an earlier version has no key: the pages say why nothing
// can be changed, and nothing is.
func TestAccountsWithoutAKeyCannotBeChanged(t *testing.T) {
	s := open(t).signIn()
	all, err := s.demo.Users.Read()
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(all)
	path := filepath.Join(t.TempDir(), "users.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	users, err := auth.OpenUsers(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	h, err := (&Server{Collector: s.demo.Collector, Auth: auth.New(users), Zone: time.UTC, Refresh: time.Minute, Version: "test", Insecure: true, Demo: s.demo}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	old := httptest.NewServer(h)
	defer old.Close()
	jar, _ := cookiejar.New(nil)
	s = &site{t, old.URL, s.demo, &http.Client{Jar: jar}}
	s.signIn()
	for _, page := range []string{"/admin/users", "/admin/groups", "/account", "/admin/users/guest"} {
		body := s.get(page)
		s.has(body, "users_key")
		s.lacks(body, "/admin/new-", "/block", "/account/password", "/account/code", "/delete")
	}
	s.has(s.get("/admin/sessions"), "127.0.0.1")
	secret := all.BuiltIn().TOTP
	next, _ := auth.Code(secret, time.Now().Add(30*time.Second))
	_, body := s.send("POST", "/admin/users/guest/block", url.Values{"current-password": {"faraman-demo"}, "current-code": {next}})
	s.has(body, "n’a pas le droit de modifier les comptes ici")
	if after, _ := os.ReadFile(path); string(after) != string(raw) {
		t.Error("the file changed")
	}
}

func TestOwnTablesHaveTheirTexts(t *testing.T) {
	for _, key := range []string{"users.name", "users.role", "users.state", "users.email", "groups.title", "groups.name", "groups.sources", "groups.members",
		"sessions.title", "sessions.address", "sessions.since", "sessions.length", "sessions.last", "sessions.until"} {
		for lang, text := range both(key) {
			if text == "" {
				t.Errorf("%s: %s is missing", lang, key)
			}
		}
	}
	keys := []string{"weak.short", "weak.long", "weak.plain", "login.blocked", "login.wrong", "login.too-many", "login.unavailable", "obstacle.no-key", "obstacle.read-only"}
	for _, r := range []auth.Refusal{auth.BadName, auth.NameTaken, auth.BadEmail, auth.BadGroup, auth.GroupTaken, auth.UnknownName, auth.Yourself,
		auth.NotAllowed, auth.KeepBuiltIn, auth.NothingSet, auth.CannotWrite, auth.BadLink} {
		keys = append(keys, "refused."+string(r))
	}
	for _, action := range []string{"block", "unblock", "delete", "reset"} {
		keys = append(keys, action, action+".title", action+".text")
	}
	for state := range roleStates {
		keys = append(keys, "role."+state)
	}
	for state := range accountStates {
		keys = append(keys, "state."+state)
	}
	for _, key := range keys {
		if catalogs["en"][key] == "" {
			t.Errorf("%s is missing", key)
		}
	}
}
