package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/MrThomish/faraman/internal/config"
	"github.com/MrThomish/faraman/internal/mail"
	"github.com/MrThomish/faraman/internal/module/proxmox"
	"github.com/MrThomish/faraman/internal/pki"
)

// webFile is faraman.json, in the order in which people read it.
type webFile struct {
	Listen    string       `json:"listen"`
	Cert      string       `json:"cert"`
	Key       string       `json:"key"`
	UsersFile string       `json:"users_file"`
	UsersKey  string       `json:"users_key"`
	Timezone  string       `json:"timezone"`
	AgentTLS  *config.TLS  `json:"agent_tls,omitempty"`
	Sources   []webSource  `json:"sources"`
	Support   string       `json:"support,omitempty"`
	Mail      *webMail     `json:"mail,omitempty"`
	Privacy   *webPrivacy  `json:"privacy,omitempty"`
	agents    []invitation // to give to other machines
	files     []file       // that the configuration names
	low       bool         // the port needs a right that the service lacks
}

type webSource struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	URL      string          `json:"url,omitempty"`
	Module   string          `json:"module,omitempty"`
	Settings json.RawMessage `json:"settings,omitempty"`
}

type webMail struct {
	Host         string `json:"host"`
	Security     string `json:"security"`
	From         string `json:"from"`
	User         string `json:"user,omitempty"`
	PasswordFile string `json:"password_file,omitempty"`
	URL          string `json:"url"`
}

type webPrivacy struct {
	Controller string `json:"controller"`
	Contact    string `json:"contact"`
	LogDays    int    `json:"log_days,omitempty"`
}

const (
	examples     = "/usr/share/faraman/faraman.json"
	webPort      = "8443"
	webDropIn    = "/etc/systemd/system/faraman.service.d/setup.conf"
	mailPassword = "/etc/faraman/mail-password" // #nosec G101 -- the name of a file
	// lowPort is what the service lacks to open a port below 1024.
	lowPort = "[Service]\nAmbientCapabilities=CAP_NET_BIND_SERVICE\nCapabilityBoundingSet=CAP_NET_BIND_SERVICE\n"
)

// web configures the machine of the interface.
func (s *Setup) web() error {
	path := s.at("/etc/faraman/faraman.json")
	if err := s.untouched(path, "To create or restore the first administrator: "+s.command("user init -config "+path)+". To start: "+s.starting()); err != nil {
		return err
	}
	ca, isNew, err := s.authority()
	if err != nil {
		return err
	}
	for _, name := range []string{"faraman-interface.crt", "faraman-interface.key", "web.crt", "web.key"} {
		if err := absent(s.at("/etc/faraman/" + name)); err != nil {
			return err
		}
	}

	c := &webFile{Cert: "/etc/faraman/web.crt", Key: "/etc/faraman/web.key",
		UsersFile: "/var/lib/faraman/users.json", UsersKey: "/etc/faraman/users.key"}
	s.title("Address of Faraman")
	proposed, _ := os.Hostname()
	if s.Container || isHost(proposed) != nil { // a container has a made-up name
		proposed = ""
	}
	hosts, err := s.ask("Name or IP address that people will type, or several separated by commas", proposed, areHosts)
	if err != nil {
		return err
	}
	port, err := s.ask("Port (with 443, people do not have to type it)", webPort, func(a string) error {
		n, err := strconv.Atoi(a)
		if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != a {
			return errors.New("type a number from 1 to 65535")
		}
		c.low = n < 1024 && !s.Container
		if !s.Container && taken(a) { // a container does not see the ports of the machine
			return fmt.Errorf("another program of this machine already uses the port %s", a)
		}
		return nil
	})
	if err != nil {
		return err
	}
	c.Listen = ":" + port
	if s.Container { // Docker gives any port of the machine to that of the image
		c.Listen = ":" + webPort
	}
	address := strings.TrimSuffix("https://"+net.JoinHostPort(split(hosts)[0], port), ":443")
	if c.Timezone, err = s.ask("Time zone of the pages", s.timezone(), isTimezone); err != nil {
		return err
	}
	if err := s.services(c); err != nil {
		return err
	}
	if err := s.options(c, address); err != nil {
		return err
	}

	s.title("Summary")
	s.say("Faraman will answer on %s, in the time zone %s.", address, c.Timezone)
	if c.low {
		s.say("Linux reserves the ports below 1024: its service gets the right to open them, and no other, in %s.", webDropIn)
	}
	for _, source := range c.Sources {
		where := source.URL
		if where == "" {
			where = "read directly"
		}
		s.say("  %s: %s", source.Name, where)
	}
	s.say("Lost access by e-mail: %s. Page \"Your data\" completed: %s.", onOff(c.Mail != nil), onOff(c.Privacy != nil))
	if isNew {
		s.say("A private authority will be created in %s. It lets the interface and the agents recognise each other.", s.outside(s.Authority))
	} else {
		s.say("The private authority of %s will be used.", s.outside(s.Authority))
	}
	if err := s.confirm(); err != nil {
		return err
	}
	files, err := s.webFiles(c, ca, isNew, split(hosts))
	if err != nil {
		return err
	}
	if err := s.write(files); err != nil {
		return err
	}
	if c.low {
		if err := s.System("systemctl", "daemon-reload"); err != nil {
			return err
		}
	}

	s.title("First administrator")
	for {
		err := s.Admin(path)
		if err == nil {
			break
		}
		s.say("\nThe account was not created: %v.", err)
		again, err := s.yes("Try again?", true)
		if err != nil {
			return err
		}
		if !again {
			return errors.New("the configuration is written, but nobody can sign in. To go on: " + s.command("user init -config "+path) + ", then: " + s.starting())
		}
	}
	s.tryServices(path)
	if !s.Container {
		if err := s.start("faraman"); err != nil {
			return err
		}
	}
	s.webNext(c, address, port)
	return nil
}

func onOff(on bool) string {
	if on {
		return "yes"
	}
	return "no"
}

// authority reads the private authority, or creates one that is not saved yet.
func (s *Setup) authority() (ca pki.Pair, isNew bool, err error) {
	ca.Cert, err = os.ReadFile(filepath.Join(s.Authority, "ca.crt"))
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Stat(s.at("/etc/faraman/ca.crt")); err == nil {
			return ca, false, fmt.Errorf("%s exists, but not its authority: put the folder that holds ca.key in %s, or name it with -authority", s.outside(s.at("/etc/faraman/ca.crt")), s.outside(s.Authority))
		}
		ca, err = pki.NewAuthority(time.Now())
		return ca, true, err
	}
	if err == nil {
		ca.Key, err = os.ReadFile(filepath.Join(s.Authority, "ca.key"))
	}
	return ca, false, err
}

// taken tells whether a program already listens on a port. Tests replace it.
var taken = func(port string) bool {
	l, err := net.Listen("tcp", ":"+port) // #nosec G102 -- as the interface will, and closed at once
	if err != nil {
		return errors.Is(err, syscall.EADDRINUSE)
	}
	_ = l.Close()
	return false
}

func isTimezone(a string) error {
	if _, err := time.LoadLocation(a); err != nil || a == "" {
		return errors.New("type a name such as Europe/Paris or UTC")
	}
	return nil
}

// timezone is that of the machine.
func (s *Setup) timezone() string {
	target, err := os.Readlink(s.at("/etc/localtime"))
	if _, name, found := strings.Cut(target, "zoneinfo/"); err == nil && found && isTimezone(name) == nil {
		return name
	}
	return "UTC"
}

// services asks what to read, one machine after the other.
func (s *Setup) services(c *webFile) error {
	s.title("Services to read")
	s.say("Kea, OpenVPN, WireGuard, chrony and the state of Linux are read by an agent, on the machine itself. Proxmox VE needs none.")
	var labels []string
	for _, k := range kinds {
		labels = append(labels, k.label)
	}
	for n := 1; ; n++ {
		s.say("\nMachine %d. What should be read on it?", n)
		chosen, err := s.choose(labels, "", true)
		if err != nil {
			return err
		}
		var here []kind
		direct := false
		for _, i := range chosen {
			here = append(here, kinds[i])
			direct = direct || !kinds[i].agent
		}
		switch {
		case direct && len(here) > 1:
			s.say("  %s is read without an agent: give it as a machine of its own.", "Proxmox VE")
			n--
			continue
		case direct:
			err = s.proxmox(c, here[0])
		default:
			err = s.agentSource(c, here)
		}
		if err != nil {
			return err
		}
		if more, err := s.yes("Another machine?", false); err != nil || !more {
			return err
		}
	}
}

// free gives an identifier that no other source has.
func (c *webFile) free(id string) string {
	used := map[string]bool{}
	for _, source := range c.Sources {
		used[source.ID] = true
	}
	for n, base := 2, id; used[id]; n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}

func (s *Setup) agentSource(c *webFile, here []kind) error {
	var ids, names, modules []string
	for _, k := range here {
		ids, names, modules = append(ids, k.id), append(names, k.name), append(modules, k.module)
	}
	id := c.free(strings.Join(ids, "-"))
	host, err := s.ask("Name or IP address of this machine, as the interface reaches it", "", s.isReachable)
	if err != nil {
		return err
	}
	// A machine has a single agent, whatever it reads.
	for i := range c.agents {
		if a := &c.agents[i]; strings.EqualFold(a.Host, host) {
			for _, m := range modules {
				if !slices.Contains(a.Modules, m) {
					a.Modules = append(a.Modules, m)
				}
			}
			s.say("  %s was already given: its agent will read this too, under the same name in Faraman.", host)
			return nil
		}
	}
	name := strings.Join(names, ", ")
	if len(here) == 1 && here[0].module == "linux" && net.ParseIP(host) == nil {
		name, _, _ = strings.Cut(host, ".") // there are often several of them
	}
	name, err = s.ask("Its name in Faraman", name, needed)
	if err != nil {
		return err
	}
	c.Sources = append(c.Sources, webSource{ID: id, Name: name, URL: "https://" + net.JoinHostPort(host, strconv.Itoa(agentPort))})
	c.agents = append(c.agents, invitation{Version: invitationVersion, Name: id, Host: host, Port: agentPort, Modules: modules})
	return nil
}

func (s *Setup) proxmox(c *webFile, k kind) error {
	id := c.free(k.id)
	for _, name := range []string{"-token", "-root-ca.pem"} {
		if err := absent(s.at("/etc/faraman/" + id + name)); err != nil {
			return err
		}
	}
	s.say("  First create its token, which can only read, and copy the certificate of its authority to this machine: see \"Proxmox VE\" in the installation guide.")
	host, err := s.ask("Name or IP address of one of its servers, as in its certificate", "", s.isReachable)
	if err != nil {
		return err
	}
	settings := map[string]string{"url": "https://" + net.JoinHostPort(host, "8006"), "token_file": "/etc/faraman/" + id + "-token"}
	var authority []byte
	question := "Copy on this machine of its file /etc/pve/pve-root-ca.pem (empty if this system trusts its certificate)"
	if s.Container {
		question = "Name of a copy of its file /etc/pve/pve-root-ca.pem, put in the folder authority (empty if a public authority made its certificate)"
	}
	_, err = s.ask(question, "", func(a string) (err error) {
		authority = nil
		if a == "" {
			return nil
		}
		if s.Container { // which sees nothing else of the machine
			a = filepath.Join(s.Authority, filepath.Base(a))
		}
		if authority, err = os.ReadFile(a); err == nil { // #nosec G304 -- path given by the administrator
			_, err = pki.Pool(authority)
		}
		return err
	})
	if err != nil {
		return err
	}
	if authority != nil {
		settings["ca_file"] = "/etc/faraman/" + id + "-root-ca.pem"
		c.files = append(c.files, shared(s.at(settings["ca_file"]), authority))
	}
	// Proxmox VE shows the two parts apart, and its button copies the second.
	const secretLike = "00000000-0000-4000-8000-000000000000"
	tokenID, err := s.ask("Token ID, as Proxmox VE shows it", "faraman@pve!web", func(a string) error {
		if !proxmox.ValidToken(a + "=" + secretLike) {
			return errors.New("it is written USER@REALM!NAME; the secret comes next")
		}
		return nil
	})
	if err != nil {
		return err
	}
	token := ""
	for {
		secret, err := s.Password("Secret of this token (not shown): ")
		if err != nil {
			return err
		}
		// Both parts together, as in the file of a former installation, also do.
		token = tokenID + "=" + strings.TrimPrefix(strings.TrimSpace(secret), tokenID+"=")
		if proxmox.ValidToken(token) {
			break
		}
		s.say("  This is not the secret of %s. It looks like %s.", tokenID, secretLike)
	}
	c.files = append(c.files, shared(s.at(settings["token_file"]), []byte(token+"\n")))
	name, err := s.ask("Its name in Faraman", k.name, needed)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(settings)
	c.Sources = append(c.Sources, webSource{ID: id, Name: name, Module: k.module, Settings: raw})
	return err
}

// options are off unless someone asks for them.
func (s *Setup) options(c *webFile, address string) error {
	s.title("Options")
	s.say("All are off. Press Enter to leave them so: they can be added later in %s.", s.outside(s.at("/etc/faraman/faraman.json")))
	on, err := s.yes("Let people replace a lost password or second factor by e-mail? This needs a mail server.", false)
	if err != nil {
		return err
	}
	if on {
		if err := s.mail(c, address); err != nil {
			return err
		}
	}
	on, err = s.yes("Say who is responsible on the page \"Your data\"? This is needed, except for private use at home.", false)
	if err != nil {
		return err
	}
	if on {
		c.Privacy = &webPrivacy{LogDays: s.logDays()}
		if c.Privacy.Controller, err = s.ask("Name and address of the person or organisation responsible", "", needed); err != nil {
			return err
		}
		if c.Privacy.Contact, err = s.ask("Where people write to use their rights", "", needed); err != nil {
			return err
		}
	}
	c.Support, err = s.ask("Whom to contact when signing in is impossible, shown to everyone (empty: nobody)", "", anything)
	return err
}

func (s *Setup) mail(c *webFile, address string) error {
	m := &webMail{URL: address}
	if err := absent(s.at(mailPassword)); err != nil {
		return err
	}
	isAddress := func(a string) error { _, err := mail.Address(a); return err }
	var err error
	if m.Host, err = s.ask("Mail server", "", s.isReachable); err != nil {
		return err
	}
	question := "Encryption: starttls, tls, or none for a server on this machine"
	if s.Container {
		question = "Encryption: starttls or tls"
	}
	m.Security, err = s.ask(question, "starttls", func(a string) error {
		return (&mail.Server{Host: m.Host, Security: a, From: "faraman@example.org"}).Check()
	})
	if err != nil {
		return err
	}
	if m.From, err = s.ask("Address of the sender", "", isAddress); err != nil {
		return err
	}
	if m.User, err = s.ask("Account on this server (empty if it asks for none)", "", anything); err != nil {
		return err
	}
	if m.User != "" {
		password, err := s.Password("Its password (not shown): ")
		if err != nil {
			return err
		}
		m.PasswordFile = mailPassword
		c.files = append(c.files, shared(s.at(m.PasswordFile), []byte(password+"\n")))
	}
	c.Mail = m
	return nil
}

var retention = regexp.MustCompile(`(?m)^MaxRetentionSec=(\d+)day\s*$`)

// logDays is the time after which the log is really deleted, or 0.
func (s *Setup) logDays() int {
	raw, err := os.ReadFile(s.at("/etc/systemd/journald@faraman.conf"))
	if m := retention.FindSubmatch(raw); err == nil && m != nil {
		n, _ := strconv.Atoi(string(m[1]))
		return n
	}
	return 0
}

// webFiles prepares everything in memory, so that a mistake writes nothing.
func (s *Setup) webFiles(c *webFile, ca pki.Pair, isNew bool, hosts []string) ([]file, error) {
	now := time.Now()
	var files []file
	if isNew {
		files = append(files, secret(filepath.Join(s.Authority, "ca.key"), ca.Key), secret(filepath.Join(s.Authority, "ca.crt"), ca.Cert))
	}
	files = append(files, shared(s.at("/etc/faraman/ca.crt"), ca.Cert))
	pair := func(name string, p pki.Pair, err error) error {
		files = append(files, shared(s.at("/etc/faraman/"+name+".crt"), p.Cert), shared(s.at("/etc/faraman/"+name+".key"), p.Key))
		return err
	}
	web, err := pki.NewServer(ca, "web", hosts, now)
	if err := pair("web", web, err); err != nil {
		return nil, err
	}
	if len(c.agents) > 0 {
		client, err := pki.NewClient(ca, "faraman-interface", now)
		if err := pair("faraman-interface", client, err); err != nil {
			return nil, err
		}
		c.AgentTLS = &config.TLS{CA: "/etc/faraman/ca.crt", Cert: "/etc/faraman/faraman-interface.crt", Key: "/etc/faraman/faraman-interface.key"}
	}
	for i := range c.agents {
		a := &c.agents[i]
		p, err := pki.NewServer(ca, a.Name, []string{a.Host}, now)
		if err != nil {
			return nil, err
		}
		a.CA, a.Cert, a.Key = string(ca.Cert), string(p.Cert), string(p.Key)
		raw, err := encode(a, "")
		if err != nil {
			return nil, err
		}
		files = append(files, secret(filepath.Join(s.Authority, a.Name+invitationSuffix), raw))
	}
	explained := examples
	if s.Container {
		explained = "packaging/faraman.json, among the sources of Faraman."
	}
	conf, err := encode(c, "// Configuration of the interface, written by \"faraman setup\".\n// All the settings are explained in "+explained+"\n")
	if err != nil {
		return nil, err
	}
	if c.low {
		files = append(files, public(s.at(webDropIn), []byte("# Written by \"faraman setup\": lets the interface open a port below 1024.\n"+lowPort)))
	}
	// The configuration comes last: with it, the machine counts as configured.
	files = append(files, c.files...)
	return append(files, shared(s.at("/etc/faraman/faraman.json"), conf)), nil
}

// encode gives a file that people can read and change.
func encode(content any, head string) ([]byte, error) {
	b := bytes.NewBufferString(head)
	e := json.NewEncoder(b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	err := e.Encode(content)
	return b.Bytes(), err
}

// tryServices reads at once what the interface reads by itself, and signs in
// to the mail server. Nothing is sent. Agents come later.
func (s *Setup) tryServices(path string) {
	c, err := config.LoadInterface(path)
	if err != nil {
		if s.Root == "" {
			s.say("The configuration cannot be read: %v.", err)
		}
		return
	}
	for _, source := range c.Sources {
		for _, r := range source.Runners {
			d := r.Document(context.Background())
			s.say("%s: %s", source.Name, d.Status)
			for _, m := range d.Messages {
				s.say("  %s", m["en"])
			}
		}
	}
	if c.Mail != nil {
		if err := c.Mail.Test(context.Background()); err != nil {
			s.say("Mail server: %v. Correct the section \"mail\" of %s, then: %s", err, s.outside(path), s.applying())
		} else {
			s.say("Mail server: ok (nothing was sent)")
		}
	}
}

func (s *Setup) webNext(c *webFile, address, port string) {
	s.title("What remains to do")
	n := 0
	step := func(format string, args ...any) {
		n++
		s.say("%d. "+format, append([]any{n}, args...)...)
	}
	if s.Container {
		s.say("The folders config, data and authority are next to compose.yaml.")
		if port != webPort {
			step("In compose.yaml, replace \"%s:%s\" with \"%s:%s\".", webPort, webPort, port, webPort)
		}
		step("Start Faraman: %s", s.starting())
	}
	step("Open the TCP port %s of this machine to the people who use Faraman.", port)
	step("Go to %s and sign in. Your browser warns you, because it does not know the authority of Faraman: see \"To finish\" in the installation guide.", address)
	for _, a := range c.agents {
		s.agentStep(step, a, s.outside(filepath.Join(s.Authority, a.Name+invitationSuffix)))
	}
	step("Move the folder %s to a safe place, away from this machine. Whoever has its file ca.key can read every agent, and imitate any site for a browser that knows this authority: only import %s in a browser once this is done. You need this folder to add an agent, and to renew the certificates before %s.",
		s.outside(s.Authority), s.outside(s.at("/etc/faraman/ca.crt")), time.Now().Add(pki.LeafLifetime-24*time.Hour).Format("January 2006"))
	step("Keep a copy of %s and %s, each in a different place: the first one holds the key that reads the accounts of the second.",
		s.outside(s.at("/etc/faraman")), s.outside(s.at("/var/lib/faraman")))
}

func (s *Setup) agentStep(step func(string, ...any), a invitation, from string) {
	host := a.Host
	if !s.Container && (own(host) || loopback(host)) { // that of a container is another one
		step("%s: this is this very machine. Configure its agent, as root:\n     faraman setup %s", host, from)
		return
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	step("%s: install the package of this version on this machine, then copy the file made for its agent, which holds a secret:\n     scp %s root@%s:/root/\n   If the two machines do not reach each other, go through a third one. Then run on that of the agent, as root:\n     faraman setup /root/%s\n   If this service runs on this very machine: faraman setup %s",
		a.Host, from, host, filepath.Base(from), from)
}
