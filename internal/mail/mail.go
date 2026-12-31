// Package mail sends short messages through the mail server that the
// administrator chose (RFC 5321). It is optional, and never tries another one.
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Server is the mail server and what it needs, as written in the configuration.
type Server struct {
	Host string `json:"host"`
	// Port is 465 with "tls", 587 with "starttls" and 25 with "none" when it is
	// left out.
	Port int `json:"port"`
	// Security is "tls" from the first byte, "starttls", or "none", which is
	// accepted for this machine only.
	Security string `json:"security"`
	// CAFile replaces the authorities of the system, for a private one.
	CAFile string `json:"ca_file"`
	From   string `json:"from"`
	// User and PasswordFile go together. They are left out for a server that
	// asks for no account.
	User         string `json:"user"`
	PasswordFile string `json:"password_file"`

	roots *x509.CertPool
}

// timeout covers a whole message: nobody waits for it.
const timeout = 30 * time.Second

// Check completes the settings and refuses those that make no sense.
func (s *Server) Check() error {
	if s.Host == "" {
		return errors.New("host is required")
	}
	if _, err := Address(s.From); err != nil {
		return errors.New("from must be an e-mail address")
	}
	switch s.Security {
	case "tls":
		s.Port = defaultPort(s.Port, 465)
	case "", "starttls":
		s.Security = "starttls"
		s.Port = defaultPort(s.Port, 587)
	case "none":
		if ip := net.ParseIP(s.Host); s.Host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return errors.New(`security "none" is accepted for a server on this machine only`)
		}
		s.Port = defaultPort(s.Port, 25)
	default:
		return errors.New(`security must be "tls", "starttls" or "none"`)
	}
	if s.Port < 1 || s.Port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	if (s.User == "") != (s.PasswordFile == "") {
		return errors.New("user and password_file go together")
	}
	if s.CAFile != "" {
		pem, err := os.ReadFile(s.CAFile)
		if err != nil {
			return err
		}
		s.roots = x509.NewCertPool()
		if !s.roots.AppendCertsFromPEM(pem) {
			return fmt.Errorf("%s holds no certificate", s.CAFile)
		}
	}
	return nil
}

func defaultPort(port, usual int) int {
	if port == 0 {
		return usual
	}
	return port
}

// Address accepts a bare address, without a name.
func Address(text string) (string, error) {
	a, err := mail.ParseAddress(text)
	if err != nil || a.Address != text {
		return "", errors.New("not an e-mail address")
	}
	return text, nil
}

// connect opens a session, encrypted and signed in.
func (s *Server) connect(ctx context.Context) (*smtp.Client, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conf := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: s.Host, RootCAs: s.roots}
	where := net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
	var conn net.Conn
	var err error
	if s.Security == "tls" {
		conn, err = (&tls.Dialer{Config: conf}).DialContext(ctx, "tcp", where)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", where)
	}
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	err = c.Hello(literal(conn.LocalAddr()))
	if err == nil {
		err = s.open(c, conf)
	}
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	return c, nil
}

// literal names this machine by its address: it may have no public name, and
// servers often refuse "localhost" (RFC 5321, section 4.1.3).
func literal(a net.Addr) string {
	host, _, _ := net.SplitHostPort(a.String())
	host, _, _ = strings.Cut(host, "%")
	if strings.Contains(host, ":") {
		return "[IPv6:" + host + "]"
	}
	return "[" + host + "]"
}

func (s *Server) open(c *smtp.Client, conf *tls.Config) error {
	if s.Security == "starttls" {
		// Without this check, a middleman could remove the encryption.
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New(`the server does not offer STARTTLS: use "security": "tls" with its port, usually 465`)
		}
		if err := c.StartTLS(conf); err != nil {
			return err
		}
	}
	if s.User == "" {
		return nil
	}
	password, err := s.password()
	if err != nil {
		return err
	}
	ok, methods := c.Extension("AUTH")
	if !ok || !strings.Contains(" "+methods+" ", " PLAIN ") {
		return errors.New("the server does not offer the sign-in method PLAIN, the only one that Faraman knows")
	}
	return c.Auth(smtp.PlainAuth("", s.User, password, s.Host))
}

func (s *Server) password() (string, error) {
	info, err := os.Stat(s.PasswordFile)
	if err != nil {
		return "", err
	}
	if info.Mode().Perm()&0o007 != 0 && os.PathSeparator == '/' {
		return "", fmt.Errorf("%s holds a password and must not be accessible to everyone (chmod 640)", s.PasswordFile)
	}
	b, err := os.ReadFile(s.PasswordFile)
	if err != nil {
		return "", err
	}
	password := strings.TrimRight(string(b), "\r\n")
	if password == "" {
		return "", fmt.Errorf("%s is empty", s.PasswordFile)
	}
	return password, nil
}

// Test signs in and leaves, without sending anything.
func (s *Server) Test(ctx context.Context) error {
	c, err := s.connect(ctx)
	if err != nil {
		return err
	}
	return c.Quit()
}

// Send sends a plain text message. Errors never quote the address, so that
// they can be written in a log.
func (s *Server) Send(ctx context.Context, to, subject, text string) error {
	if err := s.send(ctx, to, subject, text); err != nil {
		return errors.New(hide(err.Error(), to))
	}
	return nil
}

// anyAddress is what looks like an e-mail address in the answer of a server,
// which can write it in its own way: without its capitals, or another one to
// which it leads.
var anyAddress = regexp.MustCompile(`[^\s<>()\[\]"',;:=]*@[^\s<>()\[\]"',;:=]*`)

// hide takes the addresses out of an error, and the name of the mailbox alone.
func hide(text, to string) string {
	text = anyAddress.ReplaceAllString(text, "[address]")
	if box, _, found := strings.Cut(to, "@"); found && box != "" {
		alone := regexp.MustCompile(`(?i)(^|[^\pL\pN])` + regexp.QuoteMeta(box) + `($|[^\pL\pN])`)
		text = alone.ReplaceAllString(text, "${1}[address]$2")
	}
	return text
}

func (s *Server) send(ctx context.Context, to, subject, text string) error {
	if _, err := Address(to); err != nil {
		return err
	}
	c, err := s.connect(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := begin(c, s.From, to); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(message(s.From, to, subject, text, time.Now())); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	_ = c.Quit() // the message is accepted already
	return nil
}

// begin starts a message. Client.Mail would ask for SMTPUTF8 as soon as the
// server knows it, and another server on the way could then refuse the message.
// It is of no use to plain addresses (RFC 6531, section 3.4).
func begin(c *smtp.Client, sender, to string) error {
	if strings.ContainsFunc(sender+to, func(r rune) bool { return r > unicode.MaxASCII }) {
		return c.Mail(sender)
	}
	id, err := c.Text.Cmd("MAIL FROM:<%s>", sender)
	if err != nil {
		return err
	}
	c.Text.StartResponse(id)
	defer c.Text.EndResponse(id)
	_, _, err = c.Text.ReadResponse(250)
	return err
}

func message(from, to, subject, text string, now time.Time) []byte {
	_, domain, _ := strings.Cut(from, "@")
	var b bytes.Buffer
	for _, h := range [][2]string{
		{"From", (&mail.Address{Name: "Faraman", Address: from}).String()},
		{"To", (&mail.Address{Address: to}).String()},
		{"Subject", mime.QEncoding.Encode("utf-8", subject)},
		{"Date", now.Format(time.RFC1123Z)},
		{"Message-ID", "<" + rand.Text() + "@" + domain + ">"},
		{"Auto-Submitted", "auto-generated"}, // RFC 3834: no absence message in return
		{"MIME-Version", "1.0"},
		{"Content-Type", "text/plain; charset=utf-8"},
		{"Content-Transfer-Encoding", "quoted-printable"},
	} {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	b.WriteString("\r\n")
	q := quotedprintable.NewWriter(&b)
	_, _ = q.Write([]byte(strings.ReplaceAll(text, "\n", "\r\n")))
	_ = q.Close()
	b.WriteString("\r\n")
	return b.Bytes()
}
