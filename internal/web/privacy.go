package web

import (
	"net/http"
	"net/mail"
	"net/url"
)

// Privacy says who is responsible for the data in this installation. Only the
// person who installs Faraman knows it: when it is nil, the page says so.
type Privacy struct {
	Controller string
	Contact    string // e-mail address, web address or plain text
	DPO        string
	LegalBasis string // key under "privacy.basis.", or empty
	LogDays    int    // 0 when it was not given
	Authority  string
	NoticeURL  string
}

// cookie describes what the browser keeps. A test checks that every cookie is
// listed here.
type cookie struct {
	Names []string
	Text  string // key of its purpose and duration
}

func (s *Server) cookies() []cookie {
	return []cookie{
		{[]string{s.cookieName()}, "privacy.cookie.session"},
		{[]string{"faraman-lang", "faraman-palette", "faraman-theme", "faraman-size", "faraman-spacing"}, "privacy.cookie.display"},
		{[]string{"faraman-menu"}, "privacy.cookie.menu"},
		{[]string{"faraman-overview"}, "privacy.cookie.overview"},
	}
}

type privacyPage struct {
	*Privacy
	Mailing     bool
	ContactLink string
	Cookies     []cookie
}

func (s *Server) privacy(w http.ResponseWriter, r *http.Request) {
	p := privacyPage{Privacy: s.Privacy, Mailing: s.mailing(), Cookies: s.cookies()}
	if s.Privacy != nil {
		p.ContactLink = contactLink(s.Privacy.Contact)
	}
	s.render(w, r, http.StatusOK, "privacy", "privacy.title", p)
}

// contactLink makes a link of an e-mail or web address, and nothing of a
// telephone number or a postal address.
func contactLink(contact string) string {
	if a, err := mail.ParseAddress(contact); err == nil && a.Address == contact {
		return "mailto:" + contact
	}
	if u, err := url.Parse(contact); err == nil && u.Scheme == "https" && u.Host != "" {
		return contact
	}
	return ""
}
