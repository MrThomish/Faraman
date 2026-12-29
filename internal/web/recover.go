package web

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/MrThomish/faraman/internal/auth"
)

// Mailer sends a message. Its errors do not quote the address.
type Mailer interface {
	Send(ctx context.Context, to, subject, text string) error
}

// maxWaiting is how many messages can wait for the mail server. More would
// only happen if it no longer answers.
const maxWaiting = 100

// Start sends in the background the messages that pages ask for, until ctx ends.
func (s *Server) Start(ctx context.Context) {
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case job := <-s.jobs:
				job(ctx)
			}
		}
	}()
}

// later runs a job once the page is sent: the time taken by an answer then says
// nothing about the accounts.
func (s *Server) later(job func(context.Context)) {
	done := make(chan struct{})
	select {
	case s.jobs <- func(ctx context.Context) { defer close(done); job(ctx) }:
	default:
		slog.Error("message dropped: too many are waiting for the mail server")
		return
	}
	if s.Demo != nil { // the next page shows the message
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
}

// mailing tells whether people can get their access back by e-mail.
func (s *Server) mailing() bool { return s.Mail != nil && s.Auth.Obstacle() == auth.Changeable }

// home is the address of Faraman in messages. It comes from the configuration:
// the one in the request is chosen by whoever sends it.
func (s *Server) home(r *http.Request) string {
	if s.Demo != nil {
		return "http://" + r.Host
	}
	return s.MailURL
}

func (s *Server) send(ctx context.Context, l locale, what, name, to, home string, args ...any) {
	args = append(args, "name", name)
	text := l.T("mail."+what+".text", args...) + "\n\n-- \n" + l.T("mail.signature", "url", home)
	if err := s.Mail.Send(ctx, to, l.T("mail."+what+".subject", args...), text); err != nil {
		slog.Error("message not sent", "about", what, "user", name, "error", err)
		return
	}
	slog.Info("message sent", "about", what, "user", name)
}

// notify tells a person that their access changed, in case it was not them.
func (s *Server) notify(r *http.Request, what, name, to string) {
	if s.Mail == nil || to == "" {
		return
	}
	l, from, home := s.locale(r), address(r), s.home(r)
	s.later(func(ctx context.Context) {
		s.send(ctx, l, what, name, to, home, "at", l.dateTime(l.now), "address", from)
	})
}

type forgotPage struct {
	Mailing, Sent bool
	Problem       string
	Name          string
	Lost          auth.Lost
	Support       string
	Messages      []demoMessage
}

func (p forgotPage) failed() bool { return p.Problem != "" }

// demoMessage is a message that the demonstration keeps instead of sending it.
type demoMessage struct {
	To, Subject string
	Lines       []string
}

func (s *Server) forgot(w http.ResponseWriter, r *http.Request) {
	s.showForgot(w, r, http.StatusOK, forgotPage{Sent: r.URL.Query().Has("sent"), Lost: auth.LostPassword})
}

func (s *Server) showForgot(w http.ResponseWriter, r *http.Request, status int, p forgotPage) {
	p.Mailing, p.Support = s.mailing(), s.Support
	if s.Demo != nil {
		for _, m := range s.Demo.Messages() {
			p.Messages = append(p.Messages, demoMessage{m[0], m[1], strings.Split(m[2], "\n")})
		}
	}
	s.render(w, r, status, "forgot", "forgot.title", p)
}

// askRecovery gives the same answer whatever the name: it does not tell which
// accounts exist, nor which ones have an address.
func (s *Server) askRecovery(w http.ResponseWriter, r *http.Request) {
	if !s.mailing() {
		s.message(w, r, http.StatusNotFound, "notfound")
		return
	}
	name := strings.ToLower(strings.TrimSpace(r.PostFormValue("name")))
	lost := auth.LostPassword
	if r.PostFormValue("lost") == string(auth.LostCode) {
		lost = auth.LostCode
	}
	l, from, home := s.locale(r), address(r), s.home(r)
	if !s.Auth.MayAsk(name, from) {
		slog.Warn("too many recovery links asked for", "address", from)
		s.showForgot(w, r, http.StatusTooManyRequests, forgotPage{Problem: "forgot.too-many", Name: name, Lost: lost})
		return
	}
	slog.Info("recovery link asked for", "address", from)
	s.later(func(ctx context.Context) {
		token, to, ok, err := s.Auth.Recover(name, lost)
		if err != nil {
			slog.Error("recovery link not made", "error", err)
		}
		if !ok {
			return
		}
		link := home + "/access?" + url.Values{"key": {token}}.Encode()
		s.send(ctx, l, "recover-"+string(lost), name, to, home, "link", link, "at", l.dateTime(l.now), "address", from)
	})
	http.Redirect(w, r, "/forgot?sent", http.StatusSeeOther)
}
