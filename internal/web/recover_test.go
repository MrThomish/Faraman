package web

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/MrThomish/faraman/internal/auth"
)

var mailedLink = regexp.MustCompile(`http://[^\s]+(/access\?key=[A-Z2-7]+)`)

// mailbox returns the messages, the most recent first.
func (s *site) mailbox(want int) [][3]string {
	s.Helper()
	m := s.demo.Messages()
	if len(m) != want {
		s.Fatalf("%d messages instead of %d", len(m), want)
	}
	return m
}

func TestLostPassword(t *testing.T) {
	s := open(t)
	s.has(s.get("/login"), `href="/forgot"`)
	s.has(s.get("/forgot"), "M’envoyer un lien", "Vous avez perdu les deux")
	s.has(s.get("/privacy"), "passent par le serveur de messagerie", "ne sert qu’à deux choses")

	// The same answer for any name, and no message for those that do not exist.
	_, unknown := s.send("POST", "/forgot", url.Values{"name": {"nobody"}, "lost": {"password"}})
	s.mailbox(0)
	resp, known := s.send("POST", "/forgot", url.Values{"name": {" Guest "}, "lost": {"password"}}, "X-Forwarded-Host", "evil.example.org")
	m := s.mailbox(1)[0]
	if resp.Request.URL.String() != s.url+"/forgot?sent" || !strings.HasPrefix(known, strings.SplitAfter(unknown, "<h2>")[0]) {
		t.Error("the answer tells which accounts exist")
	}
	if m[0] != "guest@example.org" || plain.Replace(m[1]) != "Faraman : choisissez un nouveau mot de passe" {
		t.Errorf("to %s: %s", m[0], m[1])
	}
	s.has(m[2], "Bonjour guest", "127.0.0.1", "Ce n’était pas vous")
	found := mailedLink.FindStringSubmatch(m[2])
	if found == nil || strings.Contains(m[2], "evil") {
		t.Fatalf("link: %s", m[2])
	}

	page := s.get(found[1])
	s.has(page, "Choisissez un nouveau mot de passe", "Code de vérification")
	s.lacks(page, `role="img"`, "Mot de passe actuel")
	all, _ := s.demo.Users.Read()
	code, _ := auth.Code(all.User("guest").TOTP, time.Now())
	_, body := s.send("POST", "/access", url.Values{"key": {field(page, "key")}, "new-password": {"Tr0uble-in-Paris"}, "again": {"Tr0uble-in-Paris"}, "code": {code}})
	s.has(body, "Votre accès est prêt")
	m = s.mailbox(2)[0]
	if m[0] != "guest@example.org" || !strings.Contains(m[1], "votre mot de passe a été changé") || strings.Contains(m[2], "/access") {
		t.Errorf("notice: %v", m)
	}
}

func TestLostSecondFactor(t *testing.T) {
	s := open(t)
	s.send("POST", "/forgot", url.Values{"name": {"guest"}, "lost": {"code"}})
	page := s.get(mailedLink.FindStringSubmatch(s.mailbox(1)[0][2])[1])
	s.has(page, "Votre mot de passe ne change pas", `role="img"`)
	code := regexp.MustCompile(`nouvelle clé est (\d{6})`).FindStringSubmatch(page)[1]
	form := url.Values{"key": {field(page, "key")}, "sealed": {field(page, "sealed")}, "current-password": {"wrong"}, "code": {code}}
	_, body := s.send("POST", "/access", form)
	s.has(body, "faux")
	form.Set("current-password", "faraman-demo")
	_, body = s.send("POST", "/access", form)
	s.has(body, "Votre accès est prêt")
	s.has(s.mailbox(2)[0][1], "votre second facteur a été changé")
}

// Each change of access is announced to the person, at the address in place
// before the change.
func TestChangesAreAnnounced(t *testing.T) {
	s := admin(t)
	s.send("POST", "/admin/users/guest/reset", url.Values{"what": {"code"}})
	// The language of the person is not known: only that of the administrator is.
	if m := s.mailbox(1)[0]; m[0] != "guest@example.org" || !strings.Contains(m[1], "réinitialisé") || !strings.Contains(m[1], "reset your access") ||
		!strings.Contains(m[2], "Bonjour guest") || !strings.Contains(m[2], "Hello guest") || mailedLink.MatchString(m[2]) || strings.Contains(m[2], "depuis") {
		t.Errorf("reset: %v", m)
	}
	s.send("POST", "/admin/users/guest/edit", url.Values{"seen": {field(s.get("/admin/users/guest/edit"), "seen")}, "role": {"user"}, "email": {"new@example.org"}})
	if m := s.mailbox(2)[0]; m[0] != "guest@example.org" || strings.Contains(m[2], "new@example.org") || !strings.Contains(m[1], "un administrateur") || strings.Contains(m[2], "depuis") {
		t.Errorf("address: %v", m)
	}
	s.send("POST", "/account/email", url.Values{"email": {""}})
	if m := s.mailbox(3)[0]; m[0] != "demo@example.org" || strings.Contains(m[2], "Hello") {
		t.Errorf("own address: %v", m)
	}
	s.has(s.get("/account"), "seul un administrateur pourra vous aider")
	first := s.mailbox(3)[0]
	s.send("POST", "/account/password", url.Values{"new-password": {"Tr0uble-in-Paris"}, "again": {"Tr0uble-in-Paris"}})
	if s.mailbox(3)[0] != first {
		t.Error("a message without address")
	}
}

func TestTooManyMessages(t *testing.T) {
	s := open(t)
	for range 3 {
		s.send("POST", "/forgot", url.Values{"name": {"guest"}})
	}
	resp, body := s.send("POST", "/forgot", url.Values{"name": {"guest"}})
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("status %d", resp.StatusCode)
	}
	s.has(body, "Trop de demandes", `role="alert"`)
}

// Without a mail server, the page says whom to ask.
func TestWithoutAMailServer(t *testing.T) {
	s := open(t)
	h, err := (&Server{Collector: s.demo.Collector, Auth: auth.New(s.demo.Users), Zone: time.UTC, Refresh: time.Minute, Version: "test",
		Insecure: true, Support: "poste <4242>"}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	plain := httptest.NewServer(h)
	defer plain.Close()
	jar, _ := cookiejar.New(nil)
	s = &site{t, plain.URL, s.demo, &http.Client{Jar: jar}}
	body := s.get("/forgot")
	s.has(body, "Adressez-vous à un administrateur", "poste &lt;4242&gt;")
	s.lacks(body, "<form method=\"post\" action=\"/forgot\"", "M’envoyer")
	if code := s.status("POST", "/forgot", url.Values{"name": {"guest"}}); code != http.StatusNotFound {
		t.Errorf("status %d", code)
	}
	s.mailbox(0)
	s.has(s.get("/privacy"), "Il n’envoie rien à ses auteurs ni à personne")
	s.lacks(s.get("/privacy"), "messagerie")
	s.signIn()
	s.has(s.get("/admin/new-user"), "n’a pas de serveur de messagerie")
}
