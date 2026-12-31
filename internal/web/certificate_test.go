package web

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"html"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MrThomish/faraman/internal/agent"
	"github.com/MrThomish/faraman/internal/auth"
	"github.com/MrThomish/faraman/internal/webcert"
)

// area returns the text of a field on several lines.
func (s *site) area(body, id string) string {
	s.Helper()
	m := regexp.MustCompile(`(?s)<textarea id="` + id + `"[^>]*>(.*?)</textarea>`).FindStringSubmatch(body)
	if m == nil {
		s.Fatalf("no field %s", id)
	}
	return html.UnescapeString(m[1])
}

// asked prepares a request, and returns what the authority of the
// demonstration makes of it.
func (s *site) asked(names string) string {
	s.Helper()
	if _, body := s.send("POST", "/admin/certificate/new-request", url.Values{"names": {names}}); !strings.Contains(body, "La demande est prête.") {
		s.Fatal("no request")
	}
	return s.area(s.get("/admin/certificate/import"), "signed")
}

func TestTheCertificateIsHiddenFromOthers(t *testing.T) {
	s := open(t)
	guest := s.as("guest")
	for _, path := range []string{"", "/faraman.csr", "/new-request", "/import", "/original", "/keep", "/stop"} {
		for _, method := range []string{"GET", "POST"} {
			want := http.StatusNotFound
			if path == "" && method == "POST" || (path == "/keep" || path == "/stop") && method == "GET" {
				want = http.StatusMethodNotAllowed
			}
			if code := guest.status(method, "/admin/certificate"+path, url.Values{"names": {"faraman.example.org"}}); code != want && code != http.StatusNotFound {
				t.Errorf("%s %s: %d", method, path, code)
			}
		}
	}
	if request, err := s.demo.Certificate.Request(); request != nil || err != nil {
		t.Error("someone else prepared a request")
	}
}

func TestTheCertificateAsksForThePassword(t *testing.T) {
	s := open(t).signIn()
	form := url.Values{"names": {"faraman.example.org, 192.0.2.10"}}
	for _, password := range []string{"", "wrong"} {
		problem := "Plus de 10 minutes ont passé"
		if password != "" {
			form["current-password"], form["current-code"] = []string{password}, []string{"000000"}
			problem = "Le mot de passe ou le code est faux"
		}
		resp, body := s.send("POST", "/admin/certificate/new-request", form)
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("password %q: %d", password, resp.StatusCode)
		}
		s.has(body, problem, "faraman.example.org, 192.0.2.10</textarea>")
		if request, _ := s.demo.Certificate.Request(); request != nil {
			t.Error("a request was made")
		}
	}
}

func TestLifeOfACertificate(t *testing.T) {
	var log strings.Builder
	var mu sync.Mutex
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewTextHandler(writer(func(b []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return log.Write(b)
	}), nil)))
	s := admin(t)

	page := s.get("/admin/certificate")
	s.has(page, "Certificat utilisé", "Faraman private authority", "faraman.example.org", "Certificat d’origine", "Valable", "Préparer une demande")
	s.lacks(page, "/original", "/import", "Apple", "/keep")
	// Nothing waits, so there is nothing to import nor to give up.
	for _, path := range []string{"/import", "/original"} {
		if resp, _ := s.send("GET", "/admin/certificate"+path, nil); resp.Request.URL.Path != "/admin/certificate" {
			t.Errorf("%s: %s", path, resp.Request.URL)
		}
	}
	if code := s.status("GET", "/admin/certificate/faraman.csr", nil); code != http.StatusNotFound {
		t.Errorf("a request that does not exist: %d", code)
	}

	// The form proposes the names of now, and the address in use.
	s.has(s.get("/admin/certificate/new-request"), "localhost, faraman.example.org, 127.0.0.1</textarea>")
	signed := s.asked("faraman.example.org, 127.0.0.1")
	page = s.get("/admin/certificate")
	s.has(page, "Demande en attente de son certificat", "faraman.example.org, 127.0.0.1.", "Importer le certificat signé", "Certificat d’origine")
	resp, file := s.send("GET", "/admin/certificate/faraman.csr", nil)
	if got := resp.Header.Get("Content-Disposition"); got != `attachment; filename="faraman.csr"` {
		t.Errorf("name of the file: %s", got)
	}
	if file != s.area(page, "request") || !strings.HasPrefix(file, "-----BEGIN CERTIFICATE REQUEST-----") || strings.Contains(file, "PRIVATE") {
		t.Errorf("the file is not the request:\n%s", file)
	}

	// On trial, then given up.
	_, page = s.send("POST", "/admin/certificate/import", url.Values{"pasted": {signed}})
	s.has(page, "À l’essai jusqu’à", "Garder ce certificat", "Example Web Authority", "Demande faite sur cette page")
	s.lacks(page, "Demande en attente", "/new-request", "/original")
	_, page = s.send("POST", "/admin/certificate/stop", url.Values{})
	s.has(page, "Le certificat précédent est de nouveau utilisé.", "Faraman private authority", "Demande en attente")

	// On trial, then kept.
	s.send("POST", "/admin/certificate/import", url.Values{"pasted": {signed}})
	_, page = s.send("POST", "/admin/certificate/keep", url.Values{})
	s.has(page, "Le certificat est gardé.", "Example Web Authority", "Revenir au certificat d’origine")
	s.lacks(page, "À l’essai", "Demande en attente")

	// Back to the original one, on trial too.
	s.has(s.get("/admin/certificate/original"), "à l’essai pendant 10 minutes")
	_, page = s.send("POST", "/admin/certificate/original", url.Values{})
	s.has(page, "À l’essai jusqu’à", "Faraman private authority")
	if !s.demo.Certificate.State().Own {
		t.Error("the certificate was deleted before the end of the trial")
	}
	_, page = s.send("POST", "/admin/certificate/keep", url.Values{})
	s.has(page, "Le certificat est gardé.", "Faraman private authority")
	s.lacks(page, "/original")

	resp, page = s.send("POST", "/admin/certificate/keep", url.Values{})
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("keep without a trial: %d", resp.StatusCode)
	}
	s.has(page, "L’essai est terminé")
	s.send("POST", "/admin/certificate/stop", url.Values{})

	mu.Lock()
	defer mu.Unlock()
	var actions []string
	for _, m := range regexp.MustCompile(`msg="certificate of the pages" action=("[^"]*"|\S+) by=demo address=127\.0\.0\.1\n`).FindAllStringSubmatch(log.String(), -1) {
		actions = append(actions, strings.Trim(m[1], `"`))
	}
	if want := []string{"request", "trial", "stop", "trial", "keep", "trial of the original", "keep"}; !slices.Equal(actions, want) {
		t.Errorf("log: %q", actions)
	}
	s.lacks(log.String(), "BEGIN", "MII")
}

func TestRefusedCertificates(t *testing.T) {
	s := admin(t)
	other := s.asked("faraman.example.org")
	s.asked("faraman.example.org")
	request := s.area(s.get("/admin/certificate"), "request")
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	secret := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	for why, c := range map[string]struct{ sent, words string }{
		"nothing":        {"", "ne trouve pas de certificat lisible"},
		"not one":        {"<b>hello</b>", "ne trouve pas de certificat lisible"},
		"the request":    {request, "C’est la demande elle-même"},
		"of another key": {other, "n’a pas été fait pour la demande en attente"},
		"a key":          {other + secret, "clé privée"},
	} {
		resp, body := s.send("POST", "/admin/certificate/import", url.Values{"pasted": {c.sent}})
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", why, resp.StatusCode)
		}
		s.has(body, c.words, "Erreur – Importer")
		s.lacks(body, "<b>hello", "PRIVATE KEY")
		if again := strings.TrimSpace(s.area(body, "pasted")); strings.HasPrefix(c.sent, "-----BEGIN") && why != "a key" && again != strings.TrimSpace(c.sent) {
			t.Errorf("%s: what was pasted is lost", why)
		}
	}
	resp, body := s.send("POST", "/admin/certificate/import", url.Values{"pasted": {strings.Repeat("a", importLimit)}})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("too large: %d", resp.StatusCode)
	}
	s.has(body, "trop gros")
	resp, body = s.send("POST", "/admin/certificate/new-request", url.Values{"names": {"https://faraman.example.org"}})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("wrong name: %d", resp.StatusCode)
	}
	s.has(body, "https://faraman.example.org</textarea>", "sans https://")
	if now := s.demo.Certificate.State(); !now.Original || !now.Until.IsZero() {
		t.Error("a refused certificate serves")
	}
}

// The other pages do not need large requests.
func TestOnlyTheImportTakesALargeRequest(t *testing.T) {
	s := admin(t)
	if code := s.status("POST", "/admin/certificate/new-request", url.Values{"names": {strings.Repeat("a,", 9<<10)}}); code != http.StatusUnprocessableEntity {
		t.Errorf("large request: %d", code)
	}
	if request, _ := s.demo.Certificate.Request(); request != nil {
		t.Error("a part of the request was used")
	}
}

func TestImportAFile(t *testing.T) {
	s := admin(t)
	block, _ := pem.Decode([]byte(s.asked("faraman.example.org")))
	upload := func(content []byte) (*http.Response, string) {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		file, err := form.CreateFormFile("file", "faraman.cer")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = file.Write(content)
		_ = form.WriteField("pasted", "")
		_ = form.Close()
		req, _ := http.NewRequest("POST", s.url+"/admin/certificate/import", &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		req.Header.Set("Accept-Language", "fr")
		resp, err := s.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		page, _ := io.ReadAll(resp.Body)
		return resp, string(page)
	}
	resp, page := upload(bytes.Repeat([]byte("a"), importLimit))
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("too large: %d", resp.StatusCode)
	}
	s.has(page, "trop gros")
	resp, _ = upload(block.Bytes) // binary, as an authority under Windows gives it
	if now := s.demo.Certificate.State(); now.Until.IsZero() || webcert.Signer(now.Certificate.Leaf) != "Example Web Authority" {
		t.Errorf("not on trial: %d", resp.StatusCode)
	}
}

func TestEveryRefusalHasItsText(t *testing.T) {
	for _, why := range []webcert.Refusal{webcert.BadNames, webcert.BadFormat, webcert.HoldsKey, webcert.IsRequest, webcert.NoRequest, webcert.OtherKey,
		webcert.TooEarly, webcert.Expired, webcert.NoName, webcert.NotForWeb, webcert.Weak, webcert.Unrelated, webcert.TrialIsOver, "connection", "too-large"} {
		if catalogs["en"]["certificate.refused."+string(why)] == "" {
			t.Errorf("%s has no text", why)
		}
	}
	for _, state := range []string{"valid", "soon", "expired", "early"} {
		if catalogs["en"]["certificate.state."+state] == "" {
			t.Errorf("%s has no text", state)
		}
	}
}

// Over HTTPS, a certificate is kept only by someone who reached the pages
// through it, and browsers are not told to insist on it before that.
func TestACertificateIsKeptThroughItself(t *testing.T) {
	d := open(t).demo
	h, err := (&Server{Collector: d.Collector, Auth: auth.New(d.Users), Zone: time.UTC, Refresh: time.Minute, Version: "test", Demo: d, Certificate: d.Certificate}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := agent.Server(h) // as faraman serve does
	server.TLSConfig, server.ConnContext = d.Certificate.TLS(), webcert.Context
	go func() { _ = server.ServeTLS(d.Certificate.Listen(l), "", "") }()
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	browser := func() *http.Client {
		return &http.Client{Jar: jar, Transport: &http.Transport{
			ForceAttemptHTTP2: true, MaxIdleConnsPerHost: 6,
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // #nosec G402 -- the test looks at the certificate itself
		}}
	}
	s := (&site{t, "https://" + l.Addr().String(), d, browser()}).signIn()
	hsts := func(resp *http.Response) bool { return resp.Header.Get("Strict-Transport-Security") != "" }
	signer := func(resp *http.Response) string { return webcert.Signer(resp.TLS.PeerCertificates[0]) }

	// several leaves six connections open, as a browser does.
	several := func() {
		var all []*http.Response
		for range 6 {
			resp, err := s.client.Get(s.url + "/healthz")
			if err != nil {
				t.Fatal(err)
			}
			all = append(all, resp)
		}
		for _, resp := range all {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}
	}

	resp, page := s.send("GET", "/admin/certificate", nil)
	if !hsts(resp) || signer(resp) != "Faraman private authority" || resp.ProtoMajor != 1 {
		t.Errorf("before: %v, %s, %s", hsts(resp), signer(resp), resp.Proto)
	}
	s.lacks(page, "ne couvre pas")

	// The change comes from elsewhere, so that this connection stays open.
	names, err := webcert.Names("faraman.example.org")
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Certificate.Ask(names); err != nil {
		t.Fatal(err)
	}
	request, _ := d.Certificate.Request()
	several()
	if err := d.Certificate.Try([]byte(d.Sign(request.PEM))); err != nil {
		t.Fatal(err)
	}
	resp, _ = s.send("GET", "/admin/certificate", nil)
	if signer(resp) != "Faraman private authority" {
		t.Errorf("someone else takes part in the trial: %s", signer(resp))
	}
	resp, page = s.send("POST", "/admin/certificate/keep", url.Values{})
	if resp.StatusCode != http.StatusConflict || signer(resp) != "Faraman private authority" {
		t.Errorf("kept through the previous certificate: %d, %s", resp.StatusCode, signer(resp))
	}
	s.has(page, "Votre navigateur utilisait encore le certificat précédent", "Actualiser</a>")
	s.lacks(page, "Garder ce certificat</button>")

	// That answer closed its connection. The page closes the others too, one
	// after the other, before it opens through the new certificate.
	resp, page = s.send("GET", "/admin/certificate?again=1", nil)
	if hsts(resp) || signer(resp) != "Example Web Authority" {
		t.Errorf("on trial: %v, %s", hsts(resp), signer(resp))
	}
	s.has(page, "Garder ce certificat", "Vous lisez cette page à l’adresse 127.0.0.1")

	// Once the trial has ended, a connection that began during it is closed. It
	// must not tell the browser to insist: the certificate of before may be one
	// that this browser does not trust.
	d.Certificate.Stop()
	resp, _ = s.send("GET", "/", nil)
	if hsts(resp) || signer(resp) != "Example Web Authority" {
		t.Errorf("connection of the trial: %v, %s", hsts(resp), signer(resp))
	}
	resp, _ = s.send("GET", "/", nil)
	if !hsts(resp) || signer(resp) != "Faraman private authority" {
		t.Errorf("after the trial: %v, %s", hsts(resp), signer(resp))
	}
	if err := d.Certificate.Try([]byte(d.Sign(request.PEM))); err != nil {
		t.Fatal(err)
	}
	s.send("GET", "/admin/certificate", nil) // closes the connection of before
	resp, _ = s.send("POST", "/admin/certificate/keep", url.Values{})
	if resp.StatusCode != http.StatusOK || !hsts(resp) || signer(resp) != "Example Web Authority" {
		t.Errorf("not kept: %d, %v, %s", resp.StatusCode, hsts(resp), signer(resp))
	}
}

// Without the right to write, the page only shows the certificate.
func TestTheCertificateIsOnlyShownWhenNothingCanBeWritten(t *testing.T) {
	d := open(t).demo
	folder := t.TempDir()
	if err := auth.CreateKey(filepath.Join(folder, "users.key")); err != nil {
		t.Fatal(err)
	}
	key, err := auth.ReadKey(filepath.Join(folder, "users.key"))
	if err != nil {
		t.Fatal(err)
	}
	users := auth.UsersAt(filepath.Join(folder, "users.json"), key)
	all, err := d.Users.Read()
	if err != nil {
		t.Fatal(err)
	}
	if err := users.Change(func(a *auth.Accounts) error {
		*a = *all
		a.Users = slices.Clone(all.Users)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(folder, 0o500); err != nil { // #nosec G302 -- a folder
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(folder, 0o700) }() // #nosec G302 -- a folder
	h, err := (&Server{Collector: d.Collector, Auth: auth.New(users), Zone: time.UTC, Refresh: time.Minute, Version: "test", Insecure: true, Demo: d, Certificate: d.Certificate}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(h)
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	s := (&site{t, server.URL, d, &http.Client{Jar: jar}}).signIn()
	page := s.get("/admin/certificate")
	s.has(page, "Faraman private authority")
	if os.Getuid() == 0 || runtime.GOOS == "windows" {
		// Root writes everywhere. Windows only runs the demonstration, where one
		// person owns everything.
		s.has(page, "/new-request")
		s.lacks(page, "lecture seule")
		return
	}
	s.has(page, "Le certificat est ici en lecture seule")
	s.lacks(page, "/new-request")
}

func TestWithoutACertificate(t *testing.T) {
	d := open(t).demo
	h, err := (&Server{Collector: d.Collector, Auth: auth.New(d.Users), Zone: time.UTC, Refresh: time.Minute, Version: "test", Insecure: true, Demo: d}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(h)
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	s := (&site{t, server.URL, d, &http.Client{Jar: jar}}).signIn()
	s.lacks(s.get("/admin/users"), "/admin/certificate")
	if code := s.status("GET", "/admin/certificate", nil); code != http.StatusNotFound {
		t.Errorf("%d", code)
	}
}
