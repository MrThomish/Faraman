// Package web serves the interface.
//
// Pages are plain HTML made by the server. Everything works without
// JavaScript: scripts only tell the reader that a page is getting old, remember
// which lists of the menu are unfolded, and drag the blocks of the overview.
package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/MrThomish/faraman/internal/auth"
	"github.com/MrThomish/faraman/internal/collector"
	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/limit"
	"github.com/MrThomish/faraman/internal/webcert"
)

//go:embed templates/*.html
var templateFiles embed.FS

//go:embed static
var staticFiles embed.FS

// Demo adds the controls of the demonstration.
type Demo interface {
	// Accounts returns the made-up accounts that can sign in: the name, the
	// password when it is known, and the current code.
	Accounts() [][3]string
	// Messages returns the last e-mails, which are not sent: the address, the
	// subject and the text of each, the most recent first.
	Messages() [][3]string
	// Sign plays the authority that signs the certificate of the pages.
	Sign(request []byte) string
	// Situations returns the possible situations of a source and the current one.
	Situations(source string) (all []string, current string)
	// Apply changes the situation of a source.
	Apply(source, situation string) error
}

// Server is the web interface.
type Server struct {
	Collector *collector.Collector
	Auth      *auth.Auth
	Zone      *time.Location
	Refresh   time.Duration
	Version   string
	Privacy   *Privacy // nil when the configuration does not give it
	// Insecure is set only by the demonstration, served on this machine
	// without HTTPS.
	Insecure bool
	Demo     Demo
	// Mail is nil when there is no mail server. MailURL is then not used.
	Mail    Mailer
	MailURL string // address of Faraman, without a final slash
	Support string // whom to ask for help, may be empty
	// Certificate is that of the pages themselves.
	Certificate *webcert.Store

	jobs chan func(context.Context)

	pages  map[string]*template.Template
	assets string // changes with the content of the static files
}

// Handler builds the HTTP handler.
func (s *Server) Handler() (http.Handler, error) {
	s.pages = map[string]*template.Template{}
	s.jobs = make(chan func(context.Context), maxWaiting)
	for _, name := range []string{"overview", "view", "machines", "search", "device", "login", "display", "help", "privacy", "message",
		"accounts", "account", "form", "link", "forgot", "certificate"} {
		t, err := template.New("layout.html").Funcs(template.FuncMap{"dict": dict}).
			ParseFS(templateFiles, "templates/layout.html", "templates/parts.html", "templates/"+name+".html")
		if err != nil {
			return nil, err
		}
		s.pages[name] = t
	}
	static, err := fs.Sub(staticFiles, "static")
	if err != nil {
		return nil, err
	}
	sum := sha256.New()
	for _, name := range []string{"style.css", "app.js", "overview.js", "icon.svg"} {
		b, err := fs.ReadFile(static, name)
		if err != nil {
			return nil, err
		}
		sum.Write(b)
	}
	s.assets = hex.EncodeToString(sum.Sum(nil))[:12]

	private := http.NewServeMux()
	private.HandleFunc("GET /{$}", s.overview)
	private.HandleFunc("POST /layout", s.arrange)
	private.HandleFunc("GET /s/{source}/{doc}/{view}", s.view)
	private.HandleFunc("GET /s/{source}/{doc}/{view}/csv", s.csv)
	private.HandleFunc("GET /search", s.search)
	private.HandleFunc("GET /device", s.device)
	private.HandleFunc("GET /machines", s.machinesPage)
	private.HandleFunc("POST /logout", s.logout)
	s.accountPages(private)
	if s.Demo != nil {
		private.HandleFunc("POST /demo", s.demo)
	}
	private.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		s.message(w, r, http.StatusNotFound, "notfound")
	})

	// A page can hold a table of a few MiB. A browser asks for six at once at
	// most, and someone can use two of them.
	limited := limit.Handler(private, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "10")
		s.message(w, r, http.StatusServiceUnavailable, "busy")
	}), pagesAtOnce, pagesEach, func(r *http.Request) string { return viewer(r).Name })

	mux := http.NewServeMux()
	files := http.StripPrefix("/static/", http.FileServerFS(static))
	mux.HandleFunc("GET /static/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("v") == s.assets {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		files.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	mux.HandleFunc("GET /login", s.login)
	mux.HandleFunc("POST /login", s.signIn)
	mux.HandleFunc("GET /access", s.access)
	mux.HandleFunc("POST /access", s.useAccess)
	mux.HandleFunc("GET /forgot", s.forgot)
	mux.HandleFunc("POST /forgot", s.askRecovery)
	mux.HandleFunc("GET /display", s.display)
	mux.HandleFunc("POST /display", s.saveDisplay)
	mux.HandleFunc("GET /help", func(w http.ResponseWriter, r *http.Request) {
		s.render(w, r, http.StatusOK, "help", "help.title", nil)
	})
	mux.HandleFunc("GET /privacy", s.privacy)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if viewer(r) == nil {
			q := url.Values{}
			if r.Method == http.MethodGet && r.URL.Path != "/" {
				q.Set("next", r.URL.RequestURI())
			}
			if _, err := r.Cookie(s.cookieName()); err == nil {
				if _, err := s.Auth.Accounts(); err != nil { // the session may still be good
					s.failed(w, r, err)
					return
				}
				q.Set("ended", "")
			}
			next := "/login"
			if len(q) > 0 {
				next += "?" + q.Encode()
			}
			http.Redirect(w, r, next, http.StatusSeeOther)
			return
		}
		limited.ServeHTTP(w, r)
	})

	// Requests that change something must come from Faraman's own pages.
	guard := http.NewCrossOriginProtection()
	guard.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.message(w, r, http.StatusForbidden, "forbidden")
	}))
	return s.protect(guard.Handler(s.identify(mux))), nil
}

type identityKey struct{}

// identity is who is asking. The token changes when the person confirms.
type identity struct {
	viewer *auth.Viewer
	token  string
}

// identify finds once, for the whole request, who is asking.
func (s *Server) identify(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			if c, err := r.Cookie(s.cookieName()); err == nil {
				if v, ok := s.Auth.Session(c.Value); ok {
					r = r.WithContext(context.WithValue(r.Context(), identityKey{}, &identity{v, c.Value}))
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// viewer returns the person who is signed in, or nil.
func viewer(r *http.Request) *auth.Viewer { return who(r).viewer }

func who(r *http.Request) *identity {
	if i, ok := r.Context().Value(identityKey{}).(*identity); ok {
		return i
	}
	return &identity{}
}

// states returns what the person may see. Pages must not read the collector
// directly: a source that is left out here appears nowhere.
func (s *Server) states(r *http.Request) []collector.State {
	v := viewer(r)
	if v == nil {
		return nil
	}
	return slices.DeleteFunc(s.Collector.States(), func(st collector.State) bool { return !v.Sees(st.ID) })
}

func (s *Server) protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; img-src 'self'; "+
			"form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=()")
		h.Set("Cache-Control", "no-store")
		if s.insist(w, r) {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		size := int64(16 << 10)
		if r.URL.Path == certificatePage+"/import" {
			size = importLimit
		}
		r.Body = http.MaxBytesReader(w, r.Body, size)
		start := time.Now()
		next.ServeHTTP(w, r)
		// The query is left out: it may hold the name of a person's device.
		slog.Debug("request", "method", r.Method, "path", r.URL.Path, "duration", time.Since(start))
	})
}

// page is what every template receives.
type page struct {
	locale
	Title    string
	Part     string // of a table that takes several pages
	User     string
	Admin    bool
	Section  string // part of the site named in the header
	Version  string
	Assets   string
	Palette  string
	Theme    string
	Size     string
	Spacing  string
	Path     string // current address, to come back to it
	Query    string
	Menu     []menuSource
	Machines string // whether the reader is there, see amongMachines
	StaleMS  int64
	Stale    int // minutes
	Demo     bool
	Home     bool
	Error    bool
	Body     any
}

type menuSource struct {
	ID, Name string
	Open     bool // the list of links is unfolded
	Links    []menuLink
}

type menuLink struct {
	Title, Lang, Link string
	Count             int
	Current           bool
}

func (s *Server) locale(r *http.Request) locale {
	l := locale{Lang: "en", zone: s.Zone, now: time.Now()}
	known := func(code string) bool {
		return slices.ContainsFunc(Languages, func(o Language) bool { return o.Code == code })
	}
	if c := pref(r, "lang"); known(c) {
		l.Lang = c
		return l
	}
	// Browsers list languages in order of preference.
	for part := range strings.SplitSeq(r.Header.Get("Accept-Language"), ",") {
		code, _, _ := strings.Cut(strings.TrimSpace(part), ";")
		code, _, _ = strings.Cut(strings.ToLower(code), "-")
		if known(code) {
			l.Lang = code
			break
		}
	}
	return l
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, name, title string, body any) {
	l := s.locale(r)
	p := page{
		locale: l, Title: l.T(title), Version: s.Version, Assets: s.assets,
		Palette: oneOf(pref(r, "palette"), palettes), Theme: oneOf(pref(r, "theme"), themes), Size: oneOf(pref(r, "size"), sizes), Spacing: oneOf(pref(r, "spacing"), spacings),
		Path: lasting(r.URL), Demo: s.Demo != nil, Body: body, Home: r.URL.Path == "/",
	}
	if r.Method != http.MethodGet || p.Home {
		p.Path = "/"
	}
	stale := max(2*time.Minute, 2*s.Refresh).Round(time.Minute)
	p.StaleMS, p.Stale = stale.Milliseconds(), int(stale/time.Minute)
	if v := viewer(r); v != nil {
		p.User, p.Admin = v.Name, v.Admin
		all := s.states(r)
		p.Menu = menu(l, all, r.URL.Path, strings.Split(pref(r, "menu"), "."))
		p.Machines = amongMachines(all, r.URL.Path)
	}
	_, p.Section, _ = strings.Cut(r.URL.Path, "/")
	p.Section, _, _ = strings.Cut(p.Section, "/")
	if t, ok := body.(interface{ title() string }); ok {
		p.Title = t.title()
	}
	if t, ok := body.(interface{ sheet() (page, pages int) }); ok {
		if n, all := t.sheet(); n > 1 {
			p.Part = l.T("table.page", "page", n, "pages", all)
		}
	}
	if b, ok := body.(interface{ failed() bool }); ok {
		// Nothing gets old in a form, and refreshing would empty it.
		p.Error, p.StaleMS = b.failed(), 0
	}
	if name == "search" {
		p.Query = r.URL.Query().Get("q")
	}
	out := &draft{to: w, status: status, lang: l.Lang}
	err := s.pages[name].Execute(out, p)
	switch {
	case err == nil:
		_ = out.send()
	case out.gone != nil: // nobody reads any more
	default:
		slog.Error("page cannot be built", "page", name, "error", err)
		if out.sent {
			panic(http.ErrAbortHandler) // the browser says that the page is cut
		}
		http.Error(w, "Internal error", http.StatusInternalServerError)
	}
}

// draft keeps the start of a page, so that a fault gives an error instead of
// half a page. The rest goes to the browser as it is written: a large table read
// slowly by several people does not fill the memory.
type draft struct {
	to     http.ResponseWriter
	status int
	lang   string
	start  bytes.Buffer
	sent   bool
	gone   error
}

const draftSize = 256 << 10

const (
	pagesAtOnce = 24
	pagesEach   = 12
)

func (d *draft) Write(b []byte) (int, error) {
	if !d.sent && d.start.Len()+len(b) <= draftSize {
		return d.start.Write(b)
	}
	if d.send() != nil {
		return 0, d.gone
	}
	n, err := d.to.Write(b)
	d.gone = err
	return n, err
}

func (d *draft) send() error {
	if d.sent || d.gone != nil {
		return d.gone
	}
	d.sent = true
	d.to.Header().Set("Content-Type", "text/html; charset=utf-8")
	d.to.Header().Set("Content-Language", d.lang)
	d.to.WriteHeader(d.status)
	_, d.gone = d.start.WriteTo(d.to)
	return d.gone
}

// passing are the parameters that tell once what was just done.
var passing = map[string]bool{"done": true, "saved": true, "sent": true, "again": true}

// lasting is the address of a page without what is only said once.
func lasting(u *url.URL) string {
	q := u.Query()
	for k := range passing {
		q.Del(k)
	}
	if len(q) == 0 {
		return u.EscapedPath()
	}
	return u.EscapedPath() + "?" + q.Encode()
}

func viewPath(source, doc, view string) string { return "/s/" + source + "/" + doc + "/" + view }

// menu lists the services with their links, by source. Machines have a page of
// their own, so that nothing is there twice. A source is unfolded when the reader
// left it so, or when it holds the current page: that link is always visible.
func menu(l locale, states []collector.State, current string, open []string) []menuSource {
	var out []menuSource
	for _, st := range states {
		if onlyMachine(&st) {
			continue
		}
		m := menuSource{ID: st.ID, Name: st.Name, Open: slices.Contains(open, st.ID)}
		for i := range st.Documents {
			d := &st.Documents[i]
			if isMachine(d) {
				continue
			}
			for j := range d.Views {
				v := &d.Views[j]
				link := menuLink{Link: viewPath(st.ID, d.ID, v.ID), Count: len(v.Rows)}
				link.Title, link.Lang = l.text(v.Title)
				link.Current = link.Link == current
				m.Open = m.Open || link.Current
				m.Links = append(m.Links, link)
			}
		}
		out = append(out, m)
	}
	return out
}

func (s *Server) message(w http.ResponseWriter, r *http.Request, status int, key string) {
	s.render(w, r, status, "message", key+".title", key)
}

// --- sign-in ---------------------------------------------------------------

type loginPage struct {
	Problem   string
	SignedOut bool
	Ended     bool
	Long      bool
	Name      string
	Next      string
	Ready     bool
	Demo      [][3]string
}

func (p loginPage) failed() bool { return p.Problem != "" }

func (s *Server) cookieName() string {
	if s.Insecure {
		return "faraman-demo"
	}
	return "__Host-faraman"
}

func (s *Server) setToken(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(), Value: token, Path: "/", HttpOnly: true, Secure: !s.Insecure, SameSite: http.SameSiteStrictMode}) // #nosec G124 -- Secure except in the local demonstration
}

func address(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if viewer(r) != nil {
		http.Redirect(w, r, local(r.URL.Query().Get("next")), http.StatusSeeOther) // #nosec G710 -- see local
		return
	}
	s.showLogin(w, r, http.StatusOK, loginPage{Next: r.URL.Query().Get("next"), SignedOut: r.URL.Query().Has("signed-out"), Ended: r.URL.Query().Has("ended"), Ready: r.URL.Query().Has("ready")})
}

func (s *Server) showLogin(w http.ResponseWriter, r *http.Request, status int, p loginPage) {
	if s.Demo != nil {
		p.Demo = s.Demo.Accounts()
	}
	s.render(w, r, status, "login", "login.title", p)
}

func (s *Server) signIn(w http.ResponseWriter, r *http.Request) {
	name := strings.ToLower(strings.TrimSpace(r.PostFormValue("name")))
	long := r.PostFormValue("duration") == "long"
	token, why := s.Auth.SignIn(name, r.PostFormValue("password"), r.PostFormValue("code"), address(r), long)
	if why != auth.Accepted {
		slog.Warn("sign-in refused", "address", address(r), "reason", string(why))
		status := http.StatusUnauthorized
		switch why {
		case auth.TooMany:
			status = http.StatusTooManyRequests
		case auth.Unavailable:
			status = http.StatusServiceUnavailable
		}
		s.showLogin(w, r, status, loginPage{Problem: "login." + string(why), Name: name, Long: long, Next: r.PostFormValue("next")})
		return
	}
	slog.Info("signed in", "address", address(r), "user", name)
	s.setToken(w, token)
	http.Redirect(w, r, local(r.PostFormValue("next")), http.StatusSeeOther) // #nosec G710 -- see local
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	s.Auth.SignOut(who(r).token)
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(), Path: "/", MaxAge: -1, HttpOnly: true, Secure: !s.Insecure, SameSite: http.SameSiteStrictMode}) // #nosec G124 -- Secure except in the local demonstration
	http.Redirect(w, r, "/login?signed-out", http.StatusSeeOther)
}

// local accepts only an address inside Faraman, so that a crafted link cannot
// send the reader to another site after sign-in.
func local(next string) string {
	u, err := url.Parse(next)
	if err != nil || u.IsAbs() || u.Host != "" || u.User != nil || !strings.HasPrefix(next, "/") ||
		strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n\t") || strings.HasPrefix(u.Path, "/login") {
		return "/"
	}
	return next
}

// --- display choices ---------------------------------------------------------

var (
	palettes = []string{"lighthouse", "slate", "salt", "garrigue", "contrast"} // sets of colours of style.css
	themes   = []string{"auto", "light", "dark"}
	sizes    = []string{"normal", "large", "larger"}
	spacings = []string{"compact", "wide"}
)

func oneOf(v string, allowed []string) string {
	if slices.Contains(allowed, v) {
		return v
	}
	return allowed[0]
}

func pref(r *http.Request, name string) string {
	c, err := r.Cookie("faraman-" + name)
	if err != nil {
		return ""
	}
	return c.Value
}

// keep remembers a choice in the browser. It holds nothing secret.
func (s *Server) keep(w http.ResponseWriter, name, value string) {
	// #nosec G124 -- Secure except in the local demonstration
	http.SetCookie(w, &http.Cookie{Name: "faraman-" + name, Value: value, Path: "/", MaxAge: 365 * 24 * 3600,
		HttpOnly: true, Secure: !s.Insecure, SameSite: http.SameSiteLaxMode})
}

func (s *Server) forget(w http.ResponseWriter, name string) {
	// #nosec G124 -- Secure except in the local demonstration
	http.SetCookie(w, &http.Cookie{Name: "faraman-" + name, Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: !s.Insecure, SameSite: http.SameSiteLaxMode})
}

type displayPage struct {
	Languages []Language
	Palettes  []string
	Themes    []string
	Sizes     []string
	Spacings  []string
	Saved     bool
}

func (s *Server) display(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, "display", "display.title",
		displayPage{Languages, palettes, themes, sizes, spacings, r.URL.Query().Has("saved")})
}

func (s *Server) saveDisplay(w http.ResponseWriter, r *http.Request) {
	var codes []string
	for _, l := range Languages {
		codes = append(codes, l.Code)
	}
	for name, allowed := range map[string][]string{"lang": codes, "palette": palettes, "theme": themes, "size": sizes, "spacing": spacings} {
		if v := r.PostFormValue(name); slices.Contains(allowed, v) {
			s.keep(w, name, v)
		}
	}
	http.Redirect(w, r, "/display?saved", http.StatusSeeOther)
}

// --- data --------------------------------------------------------------------

// health sums up a document, or a source that has none.
type health struct {
	Status   string // key under "status."
	Tone     contract.Tone
	Problems []problem
	Read     string
	Data     string
	Kept     string
}

type problem struct{ Text, Lang string }

func (l locale) health(st *collector.State, d *collector.Document) health {
	h := health{Status: "ok", Tone: contract.ToneGood}
	set := func(status contract.Status) {
		h.Status = string(status)
		switch status {
		case contract.StatusPartial:
			h.Tone = contract.ToneWarning
		case contract.StatusUnavailable, contract.StatusUnsupported:
			h.Tone = contract.ToneBad
		}
	}
	if d != nil {
		set(d.Status)
	}
	if st.LastTry.IsZero() {
		return health{Status: "waiting", Tone: contract.ToneNeutral, Read: l.T("overview.waiting")}
	}
	if st.Failure != collector.ReasonNone {
		set(contract.StatusUnavailable)
		h.Problems = append(h.Problems, problem{Text: l.T("failure." + string(st.Failure))})
	}
	if d != nil {
		// The messages that came with the data shown still hold for it.
		for _, m := range slices.Concat(d.Messages, d.KeptMessages) {
			text, lang := l.text(m)
			h.Problems = append(h.Problems, problem{text, lang})
		}
	}
	if st.Skew != 0 {
		if h.Status == "ok" {
			set(contract.StatusPartial)
		}
		h.Problems = append(h.Problems, problem{Text: l.T("skew", "d", l.duration(st.Skew))})
	}
	switch {
	case st.LastSuccess.IsZero():
		h.Read = l.T("fresh.never")
	case d != nil && d.Kept:
		h.Kept = l.T("fresh.kept", "ago", l.relative(d.KeptFrom), "at", l.dateTime(d.KeptFrom))
	case st.Failure != collector.ReasonNone:
		h.Kept = l.T("fresh.kept", "ago", l.relative(st.LastSuccess), "at", l.dateTime(st.LastSuccess))
	default:
		h.Read = l.T("fresh.read", "ago", l.relative(st.LastSuccess), "at", l.clock(st.LastSuccess))
	}
	if d != nil && d.DataAt != nil {
		h.Data = l.T("fresh.data", "ago", l.relative(*d.DataAt), "at", l.dateTime(*d.DataAt))
	}
	return h
}

// agentVersion tells which version of Faraman an agent runs. It says nothing
// about the data, whose state is in health.
type agentVersion struct {
	Text    string
	Differs bool // from the version of the interface
}

// agentVersion returns nil for a source without agent, and for an agent that
// did not answer: it may be another one when it comes back.
func (l locale) agentVersion(st *collector.State, own string) *agentVersion {
	switch {
	case len(st.Runners) > 0, st.LastTry.IsZero(), st.Failure != collector.ReasonNone:
		return nil
	case st.Version == own:
		return &agentVersion{Text: l.T("agent.same", "v", own)}
	case st.Version == "":
		return &agentVersion{Text: l.T("agent.old", "own", own), Differs: true}
	}
	return &agentVersion{Text: l.T("agent.other", "v", st.Version, "own", own), Differs: true}
}

type overviewPage struct {
	Summary string
	Good    bool
	Nothing bool // no source is visible to this person
	Blocks  []overviewBlock
	// Unseen names the services in trouble that the reader removed.
	Unseen string
	Notice *notice
	Add    []addGroup
	Rows   int  // of a table that would be added
	Moved  bool // the reader changed the original view
	Demo   []demoSource
}

// overviewBlock is a service, the machines, or the beginning of a table.
type overviewBlock struct {
	ID, Label   string
	First, Last bool
	Focus       string // "handle", "before", "after" or nothing
	Service     *overviewSource
	Table       *overviewTable
	Machines    *machineList
}

type overviewSource struct {
	ID, Name  string
	Agent     *agentVersion // nil when there is nothing to say
	Health    *health       // set when there is no document to show
	Documents []overviewDocument
	Machine   string // page of the machine that runs it, if it is read
}

type overviewDocument struct {
	ID, Title, Lang string
	Service         string
	Health          health
	Views           []menuLink
}

type demoSource struct {
	ID, Name   string
	Situations []choice
}

// overviewSource sums up a source, and tells whether its services and its
// machine were read without a problem.
func (l locale) overviewSource(st *collector.State) (o overviewSource, services, machine bool) {
	o = overviewSource{ID: st.ID, Name: st.Name, Machine: firstPage(st, machineOf(st))}
	services, machine = true, true
	for j := range st.Documents {
		d := &st.Documents[j]
		od := overviewDocument{ID: d.ID, Health: l.health(st, d), Service: strings.TrimSpace(d.Service.Name + " " + d.Service.Version)}
		od.Title, od.Lang = l.text(d.Title)
		if isMachine(d) {
			machine = machine && od.Health.Status == "ok"
			continue
		}
		services = services && od.Health.Status == "ok"
		for k := range d.Views {
			v := &d.Views[k]
			link := menuLink{Link: viewPath(st.ID, d.ID, v.ID), Count: len(v.Rows)}
			link.Title, link.Lang = l.text(v.Title)
			od.Views = append(od.Views, link)
		}
		o.Documents = append(o.Documents, od)
	}
	if len(st.Documents) == 0 {
		h := l.health(st, nil)
		o.Health, services = &h, false
	}
	return o, services, machine
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	l := s.locale(r)
	states := s.states(r)
	y := readLayout(r, states)
	p := overviewPage{Nothing: len(states) == 0}
	bad := 0
	services := map[string]*overviewSource{}
	var unseen []string
	for i := range states {
		st := &states[i]
		o, good, machine := l.overviewSource(st)
		o.Agent = l.agentVersion(st, s.Version)
		services[st.ID] = &o
		if !good || !machine {
			bad++
		}
		// A failure that the block of the service already tells is not told twice.
		if !good && !slices.Contains(y.Shown, st.ID) || good && !machine && !slices.Contains(y.Shown, machinesBlock) {
			unseen = append(unseen, st.Name)
		}
		if s.Demo != nil {
			all, current := s.Demo.Situations(st.ID)
			ds := demoSource{ID: st.ID, Name: st.Name}
			for _, one := range all {
				ds.Situations = append(ds.Situations, choice{one, l.T("demo." + one), one == current})
			}
			p.Demo = append(p.Demo, ds)
		}
	}
	q := r.URL.Query()
	last := len(y.Shown) - 1
	for i, id := range y.Shown {
		b := locate(id, states)
		o := overviewBlock{ID: id, Label: l.label(b), First: i == 0, Last: i == last}
		if q.Get("block") == id {
			o.Focus = focus(q.Get("did"), i, last)
		}
		switch {
		case id == machinesBlock:
			o.Machines = l.machines(states, s.Version, excerptRows)
		case b.isTable():
			o.Table = l.overviewTable(b)
			if b.View != nil {
				linkDevices(&o.Table.Table, b.View, states)
			}
		default:
			o.Service = services[id]
		}
		p.Blocks = append(p.Blocks, o)
	}
	p.Notice = l.notice(q, y, states)
	p.Add, p.Rows = l.missing(y, states), excerptRows
	p.Moved = y.String() != parseLayout("", states).String()
	p.Unseen = strings.Join(unseen, ", ")
	p.Good = bad == 0
	p.Summary = l.T("overview.all", "n", len(states))
	if bad > 0 {
		p.Summary = l.T("overview.some", "n", bad, "total", len(states))
	}
	s.render(w, r, http.StatusOK, "overview", "overview.title", p)
}

type viewPage struct {
	Source, Title string
	Lang          string // of the title, set only when it differs from the page
	Doc           string
	Note          problem
	Health        health
	Tabs          []menuLink
	Facts         bool
	Table         table
	Machine       string // page of the machine that runs this service
	// The rest is only for the page of a machine.
	IsMachine bool
	Agent     *agentVersion
	Services  []menuLink
}

func (p viewPage) title() string            { return p.Title + " – " + p.Source }
func (p viewPage) sheet() (page, pages int) { return p.Table.sheet() }

// find gives the view that the address names, among what the reader may see.
func find(states []collector.State, r *http.Request) (*collector.State, *collector.Document, *contract.View) {
	for i := range states {
		if states[i].ID != r.PathValue("source") {
			continue
		}
		for j := range states[i].Documents {
			d := &states[i].Documents[j]
			if d.ID != r.PathValue("doc") {
				continue
			}
			for k := range d.Views {
				if d.Views[k].ID == r.PathValue("view") {
					return &states[i], d, &d.Views[k]
				}
			}
		}
	}
	return nil, nil, nil
}

func (s *Server) view(w http.ResponseWriter, r *http.Request) {
	states := s.states(r)
	st, d, v := find(states, r)
	if v == nil {
		s.message(w, r, http.StatusNotFound, "notfound")
		return
	}
	l := s.locale(r)
	h := l.health(st, d)
	if h.Kept != "" {
		v = old(v)
	}
	q := r.URL.Query()
	if v.Kind == contract.KindFacts {
		q = nil // one row, that nothing can sort or filter
	}
	p := viewPage{
		Source: st.Name, Health: h, Facts: v.Kind == contract.KindFacts,
		Table: l.table(v, r.URL.Path, q),
	}
	linkDevices(&p.Table, v, states)
	p.Title, p.Lang = l.text(v.Title)
	if p.IsMachine = isMachine(d); p.IsMachine {
		p.Agent, p.Services = l.agentVersion(st, s.Version), l.neighbours(st)
	} else {
		p.Machine = firstPage(st, machineOf(st))
	}
	p.Doc, _ = l.text(d.Title)
	if len(v.Note) > 0 {
		p.Note.Text, p.Note.Lang = l.text(v.Note)
	}
	for i := range d.Views {
		o := &d.Views[i]
		link := menuLink{Link: viewPath(st.ID, d.ID, o.ID), Current: o.ID == v.ID, Count: len(o.Rows)}
		link.Title, link.Lang = l.text(o.Title)
		p.Tabs = append(p.Tabs, link)
	}
	s.render(w, r, http.StatusOK, "view", "", p)
}

func (s *Server) csv(w http.ResponseWriter, r *http.Request) {
	st, d, v := find(s.states(r), r)
	if v == nil {
		s.message(w, r, http.StatusNotFound, "notfound")
		return
	}
	l := s.locale(r)
	rows := v.Rows
	if v.Kind != contract.KindFacts {
		rows, _, _, _ = l.selectRows(v, r.URL.Query())
	}
	// The file leaves Faraman: say who took which table. The filter is left out,
	// it may hold the name of a person's device.
	slog.Info("table exported", "address", address(r), "user", viewer(r).Name, "table", st.ID+"/"+d.ID+"/"+v.ID)
	// Once saved, the file is far from the warnings of the page: its name says
	// when the data was read, and whether the page had something to say about it.
	table, at := st.ID+"-"+d.ID+"-"+v.ID, st.LastSuccess
	if d.Kept {
		at = d.KeptFrom
	}
	if h := l.health(st, d); h.Kept != "" {
		table += "-" + l.T("table.csv.old")
	} else if h.Status != string(contract.StatusOK) {
		table += "-" + l.T("table.csv.partial")
	}
	name := fmt.Sprintf("faraman-%s-%s.csv", table, at.In(s.Zone).Format("20060102-1504"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	// Written as it goes: the file of a large table does not fill the memory.
	_, _ = io.WriteString(w, "\ufeff") // lets spreadsheets recognise UTF-8
	c := csv.NewWriter(w)
	c.UseCRLF = true
	if l.Lang == "fr" {
		c.Comma = ';' // what spreadsheets expect where the comma is decimal
	}
	header := make([]string, len(v.Columns))
	for i := range v.Columns {
		header[i], _ = l.text(v.Columns[i].Title)
		switch v.Columns[i].Type {
		case contract.TypeTime:
			header[i] += " (" + l.ZoneName() + ")"
		case contract.TypeBytes:
			header[i] += " (" + strings.TrimLeft(l.bytes(0), "0\u00a0") + ")"
		case contract.TypeDuration:
			header[i] += " (s)"
		case contract.TypePercent:
			header[i] += " (%)"
		}
	}
	_ = c.Write(header)
	slow, start := http.NewResponseController(w), time.Now()
	for n, row := range rows {
		// A slow network has the usual time for each part, and ten minutes in all.
		if n%1000 == 0 && time.Since(start) < 10*time.Minute {
			_ = slow.SetWriteDeadline(time.Now().Add(30 * time.Second))
		}
		line := make([]string, len(row))
		for i, raw := range row {
			switch v.Columns[i].Type {
			case contract.TypeTime:
				if t, err := time.Parse(time.RFC3339, raw); err == nil {
					raw = t.In(s.Zone).Format("2006-01-02 15:04:05")
				}
			case contract.TypeState:
				raw = l.cell(&v.Columns[i], raw).Text
			}
			line[i] = harmless(raw)
		}
		if c.Write(line) != nil {
			return // nobody reads any more
		}
	}
	c.Flush()
}

// harmless stops a spreadsheet from running a cell as a formula. Device names
// are chosen by the devices themselves, so they cannot be trusted. The list is
// that of OWASP: the wide signs count as the others in some languages.
func harmless(s string) string {
	if first, _ := utf8.DecodeRuneInString(s); s != "" && strings.ContainsRune("=+-@\t\r\n＝＋－＠", first) {
		return "'" + s
	}
	return s
}

func (s *Server) demo(w http.ResponseWriter, r *http.Request) {
	if err := s.Demo.Apply(r.PostFormValue("source"), r.PostFormValue("situation")); err != nil {
		s.message(w, r, http.StatusBadRequest, "notfound")
		return
	}
	s.Collector.ReadAll(r.Context())
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func dict(pairs ...any) map[string]any {
	m := map[string]any{}
	for i := 0; i+1 < len(pairs); i += 2 {
		m[fmt.Sprint(pairs[i])] = pairs[i+1]
	}
	return m
}
