package web

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MrThomish/faraman/internal/auth"
	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/webcert"
)

const certificatePage = "/admin/certificate"

// importLimit is the size of a request that brings a certificate. The other
// ones are far smaller.
const importLimit = 2 * webcert.MaxFile

// certificatePages adds the pages about the certificate of Faraman itself.
func (s *Server) certificatePages(mux *http.ServeMux) {
	if s.Certificate == nil {
		return
	}
	mux.HandleFunc("GET "+certificatePage, s.adminOnly(s.certificate))
	mux.HandleFunc("GET "+certificatePage+"/faraman.csr", s.adminOnly(s.certificateRequest))
	for path, page := range map[string]http.HandlerFunc{
		"/new-request": s.askCertificate,
		"/import":      s.importCertificate,
		"/original":    s.originalCertificate,
	} {
		mux.HandleFunc("GET "+certificatePage+path, s.adminOnly(page))
		mux.HandleFunc("POST "+certificatePage+path, s.adminOnly(page))
	}
	mux.HandleFunc("POST "+certificatePage+"/keep", s.adminOnly(s.keepCertificate))
	mux.HandleFunc("POST "+certificatePage+"/stop", s.adminOnly(s.stopCertificate))
}

// insist tells whether the browser can be told to accept no other certificate
// than a good one from now on (RFC 6797): the person can then no longer go on
// when it finds the certificate wrong (section 12.1). It would be too early
// during a trial, and wrong on a connection that was given a certificate which
// no longer serves. That one is closed, except during a trial: the other people
// need not take part in it.
func (s *Server) insist(w http.ResponseWriter, r *http.Request) bool {
	if s.Insecure || s.Certificate == nil {
		return !s.Insecure
	}
	now := s.Certificate.State()
	if !now.Until.IsZero() {
		return false
	}
	if !now.Serves(webcert.Given(r.Context())) {
		reconnect(w)
		return false
	}
	return true
}

// fresh tells whether this request came through the certificate that serves
// now. Browsers keep connections open, and an older one would prove nothing.
func (s *Server) fresh(r *http.Request, now webcert.State) bool {
	return s.Insecure || now.Serves(webcert.Given(r.Context()))
}

// reconnect makes the browser open a new connection for what comes next, with
// the certificate that serves by then.
func reconnect(w http.ResponseWriter) { w.Header().Set("Connection", "close") }

func recordCertificate(r *http.Request, action string) {
	slog.Info("certificate of the pages", "action", action, "by", viewer(r).Name, "address", address(r))
}

type certificateBody struct {
	Tabs     []menuLink
	Done     string
	Problem  string
	Warnings []string
	ReadOnly bool

	// Until is the end of the trial, or nothing. Only the trial can be
	// decided on while it lasts.
	Until string
	Fresh bool
	Facts []fact
	// Fingerprint is in pairs of digits, so that a line ends between two.
	Fingerprint []string
	Notes       []string

	Waiting *certificateRequest
	// Original is set when the page can go back to the original certificate.
	Original bool
}

type certificateRequest struct {
	Text, Names, Made string
}

func (p certificateBody) failed() bool { return p.Problem != "" }

// tryAgain leads to the page through the certificate on trial.
const tryAgain = certificatePage + "?again="

func (s *Server) certificate(w http.ResponseWriter, r *http.Request) {
	// A browser usually keeps up to six connections, that were given the
	// certificate of before. Each answer closes the one that it used, until a
	// new one is needed.
	if n, _ := strconv.Atoi(r.URL.Query().Get("again")); n > 0 && n < 8 {
		if now := s.Certificate.State(); !now.Until.IsZero() && !s.fresh(r, now) {
			reconnect(w)
			http.Redirect(w, r, tryAgain+strconv.Itoa(n+1), http.StatusSeeOther)
			return
		}
	}
	s.showCertificate(w, r, http.StatusOK, "")
}

func (s *Server) showCertificate(w http.ResponseWriter, r *http.Request, status int, problem string) {
	l := s.locale(r)
	now := s.Certificate.State()
	leaf := now.Certificate.Leaf
	p := certificateBody{Tabs: s.adminTabs(l, "certificate"), Problem: problem, ReadOnly: s.Auth.Obstacle() == auth.ReadOnly,
		Facts: l.certificateFacts(now), Fingerprint: strings.Split(webcert.Fingerprint(leaf), ":"), Original: now.Own && now.Until.IsZero()}
	if done := r.URL.Query().Get("done"); done != "" && catalogs["en"]["done."+done] != "" {
		p.Done = l.T("done." + done)
	}
	if now.Broken {
		p.Warnings = append(p.Warnings, l.T("certificate.broken"))
	}
	if now.Lapsed {
		p.Done = ""
		p.Warnings = append(p.Warnings, l.T("certificate.lapsed"))
	}
	if !now.Until.IsZero() {
		p.Until, p.Fresh = l.clock(now.Until), s.fresh(r, now)
		if !p.Fresh {
			reconnect(w)
		}
		if len(now.Missing) > 0 {
			p.Warnings = append(p.Warnings, l.T("certificate.missing", "list", strings.Join(now.Missing, ", ")))
		}
	}
	if webcert.RefusedByApple(leaf) {
		p.Notes = append(p.Notes, l.T("certificate.apple"))
	}
	if host := host(r); leaf.VerifyHostname(host) != nil {
		p.Notes = append(p.Notes, l.T("certificate.other-name", "host", host))
	}
	request, err := s.Certificate.Request()
	if err != nil {
		slog.Error("the request of a certificate cannot be read", "error", err)
		p.Warnings = append(p.Warnings, l.T("certificate.request.broken"))
	}
	if request != nil && now.Until.IsZero() { // one thing at a time
		p.Waiting = &certificateRequest{Text: string(request.PEM), Names: strings.Join(request.Names, ", "), Made: l.dateTime(request.Made)}
	}
	s.render(w, r, status, "certificate", "certificate.title", p)
}

func host(r *http.Request) string {
	if h, _, err := net.SplitHostPort(r.Host); err == nil {
		return h
	}
	return strings.Trim(r.Host, "[]")
}

// certificateFacts is what a person compares with what their browser shows.
func (l locale) certificateFacts(now webcert.State) []fact {
	c := now.Certificate.Leaf
	origin := "certificate.origin.request"
	if now.Original {
		origin = "certificate.origin.files"
	}
	tone, state := contract.ToneGood, "valid"
	left := c.NotAfter.Sub(l.now)
	switch {
	case left <= 0:
		tone, state = contract.ToneBad, "expired"
	case l.now.Before(c.NotBefore):
		tone, state = contract.ToneBad, "early"
	case left < min(30*24*time.Hour, c.NotAfter.Sub(c.NotBefore)/4): // as for the certificates of Linux machines
		tone, state = contract.ToneWarning, "soon"
	}
	none := func(v []string) string {
		if len(v) == 0 {
			return l.T("none")
		}
		return strings.Join(v, ", ")
	}
	facts := []fact{
		{l.T("certificate.state"), l.T("certificate.state." + state), tone},
		{l.T("certificate.until"), l.dateTime(c.NotAfter) + " (" + l.relative(c.NotAfter) + ")", ""},
		{l.T("certificate.issuer"), webcert.Signer(c), ""},
		{l.T("certificate.names"), none(webcert.NamesOf(c)), ""},
		{l.T("certificate.origin"), l.T(origin), ""},
	}
	var between []string
	for _, der := range now.Certificate.Certificate[1:] {
		if one, err := x509.ParseCertificate(der); err == nil {
			between = append(between, one.Subject.CommonName)
		}
	}
	if len(between) > 0 {
		facts = append(facts, fact{l.T("certificate.between"), strings.Join(between, ", "), ""})
	}
	return facts
}

// certificateRequest gives the signing request as a file.
func (s *Server) certificateRequest(w http.ResponseWriter, r *http.Request) {
	request, err := s.Certificate.Request()
	if err != nil || request == nil {
		s.message(w, r, http.StatusNotFound, "notfound")
		return
	}
	w.Header().Set("Content-Type", "application/pkcs10")
	w.Header().Set("Content-Disposition", `attachment; filename="faraman.csr"`)
	_, _ = w.Write(request.PEM)
}

// certificateRefusal says why, in words.
func (l locale) certificateRefusal(err error) string {
	var refused webcert.Refusal
	if errors.As(err, &refused) {
		return l.T("certificate.refused." + string(refused))
	}
	slog.Error("the certificate of the pages cannot be changed", "error", err)
	return l.T("refused.error")
}

// changeCertificate runs a change once the person is confirmed.
func (s *Server) changeCertificate(w http.ResponseWriter, r *http.Request, change func() error) (problem string) {
	if problem = s.confirm(w, r); problem != "" {
		return problem
	}
	if err := change(); err != nil {
		return s.locale(r).certificateRefusal(err)
	}
	return ""
}

func (s *Server) askCertificate(w http.ResponseWriter, r *http.Request) {
	l := s.locale(r)
	p := formPage{Name: "certificate-request", Heading: l.T("certificate.ask"), Text: l.T("certificate.ask.text"),
		Button: l.T("certificate.ask.button"), Cancel: certificatePage}
	waiting, _ := s.Certificate.Request() // one that is damaged is replaced
	if waiting != nil {
		p.Warning = l.T("certificate.ask.again", "at", l.dateTime(waiting.Made))
	}
	if r.Method == http.MethodPost {
		p.Names = r.PostFormValue("names")
		p.Problem = s.changeCertificate(w, r, func() error {
			names, err := webcert.Names(p.Names)
			if err != nil {
				return err
			}
			return s.Certificate.Ask(names)
		})
		if p.Problem == "" {
			recordCertificate(r, "request")
			http.Redirect(w, r, certificatePage+"?done=certificate-request", http.StatusSeeOther)
			return
		}
	} else {
		// What serves now, and the address that this person has just used.
		names := webcert.NamesOf(s.Certificate.State().Certificate.Leaf)
		if waiting != nil {
			names = waiting.Names
		}
		if h := host(r); !slices.Contains(names, h) {
			names = append(names, h)
		}
		p.Names = strings.Join(names, ", ")
	}
	s.form(w, r, p)
}

func (s *Server) importCertificate(w http.ResponseWriter, r *http.Request) {
	l := s.locale(r)
	minutes := int(webcert.TrialTime / time.Minute)
	p := formPage{Name: "certificate-import", Upload: true, Heading: l.T("certificate.import"), Text: l.T("certificate.import.text"),
		Warning: l.T("certificate.trial.before", "n", minutes), Button: l.T("certificate.import.button", "n", minutes), Cancel: certificatePage}
	waiting, err := s.Certificate.Request()
	if err != nil || waiting == nil {
		http.Redirect(w, r, certificatePage, http.StatusSeeOther)
		return
	}
	if s.Demo != nil {
		p.Signed = s.Demo.Sign(waiting.PEM)
	}
	if r.Method == http.MethodPost {
		signed, err := uploaded(r)
		if err != nil {
			p.Problem = l.T("certificate.refused.too-large")
			s.form(w, r, p)
			return
		}
		p.Pasted = readable(signed) // a browser does not send the same file twice by itself
		p.Problem = s.changeCertificate(w, r, func() error { return s.Certificate.Try(signed) })
		if p.Problem == "" {
			recordCertificate(r, "trial")
			reconnect(w)
			http.Redirect(w, r, tryAgain+"1", http.StatusSeeOther)
			return
		}
	}
	s.form(w, r, p)
}

// uploaded returns the file that was chosen, or else the text that was pasted.
func uploaded(r *http.Request) ([]byte, error) {
	if err := r.ParseForm(); err != nil { // the next call would hide it
		return nil, err
	}
	if err := r.ParseMultipartForm(importLimit); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		return nil, err
	}
	if f, _, err := r.FormFile("file"); err == nil {
		defer f.Close()
		b, err := io.ReadAll(f)
		if err != nil || len(b) > 0 {
			return b, err
		}
	}
	return []byte(r.PostFormValue("pasted")), nil
}

// readable is what the form shows again after a refusal. A private key that
// was sent by mistake is not repeated.
func readable(b []byte) string {
	if bytes.Contains(b, []byte("PRIVATE KEY")) {
		return ""
	}
	if bytes.Contains(b, []byte("-----BEGIN ")) {
		return strings.ToValidUTF8(string(b), "\uFFFD")
	}
	if c, err := x509.ParseCertificate(b); err == nil {
		return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw}))
	}
	return ""
}

func (s *Server) originalCertificate(w http.ResponseWriter, r *http.Request) {
	l := s.locale(r)
	if now := s.Certificate.State(); !now.Own || !now.Until.IsZero() {
		http.Redirect(w, r, certificatePage, http.StatusSeeOther)
		return
	}
	minutes := int(webcert.TrialTime / time.Minute)
	p := formPage{Name: "certificate-original", Heading: l.T("certificate.original"), Text: l.T("certificate.original.text"),
		Warning: l.T("certificate.trial.before", "n", minutes), Button: l.T("certificate.original.button", "n", minutes), Danger: true, Cancel: certificatePage}
	if r.Method == http.MethodPost {
		p.Problem = s.changeCertificate(w, r, func() error { s.Certificate.TryOriginal(); return nil })
		if p.Problem == "" {
			recordCertificate(r, "trial of the original")
			reconnect(w)
			http.Redirect(w, r, tryAgain+"1", http.StatusSeeOther)
			return
		}
	}
	s.form(w, r, p)
}

// keepCertificate ends a trial well. The password is not asked again: the change
// was confirmed when it began, and time is short.
func (s *Server) keepCertificate(w http.ResponseWriter, r *http.Request) {
	l := s.locale(r)
	if now := s.Certificate.State(); !now.Until.IsZero() && !s.fresh(r, now) {
		reconnect(w)
		s.showCertificate(w, r, http.StatusConflict, l.T("certificate.refused.connection"))
		return
	}
	if err := s.Certificate.Keep(); err != nil {
		s.showCertificate(w, r, http.StatusConflict, l.certificateRefusal(err))
		return
	}
	recordCertificate(r, "keep")
	http.Redirect(w, r, certificatePage+"?done=certificate-keep", http.StatusSeeOther)
}

func (s *Server) stopCertificate(w http.ResponseWriter, r *http.Request) {
	if s.Certificate.Stop() {
		recordCertificate(r, "stop")
	}
	reconnect(w)
	http.Redirect(w, r, certificatePage+"?done=certificate-stop", http.StatusSeeOther)
}
