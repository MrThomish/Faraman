package setup

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MrThomish/faraman"
	"github.com/MrThomish/faraman/internal/module/linux"
)

// agentFile is agent.json, in the order in which people read it.
type agentFile struct {
	Name    string            `json:"name"`
	Listen  string            `json:"listen"`
	TLS     map[string]string `json:"tls"`
	Modules []agentModule     `json:"modules"`
}

type agentModule struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Settings map[string]any `json:"settings"`
}

const (
	agentUser     = "faraman-agent" // as in packaging/faraman-agent.service
	openvpnFolder = "/run/openvpn-server"
	tmpfilesRule  = "/etc/tmpfiles.d/10-faraman-openvpn.conf"
	dropIn        = "/etc/systemd/system/faraman-agent.service.d/setup.conf"
	linuxDropIn   = "/etc/systemd/system/faraman-agent.service.d/linux.conf"
	socketDropIn  = "/etc/systemd/system/faraman-agent.service.d/socket.conf"
	chronySocket  = "/run/faraman-chrony.sock"    // as in packaging/faraman-chrony.socket
	wgPeers       = "/run/faraman-wireguard.sock" // as in packaging/faraman-wireguard.socket
	aideSocket    = "/run/faraman-aide.sock"      // as in packaging/faraman-aide.socket
	dailyAIDE     = "/usr/share/aide/bin/dailyaidecheck"
)

// reading is what the agent of this machine reads, and what it needs for it.
type reading struct {
	modules []agentModule
	// status are the files of OpenVPN that systemd must prepare.
	status []string
	// groups give access to files, closed are those that no group can open.
	groups, closed []string
	// linux tells that the state of the machine is read too.
	linux bool
	// sockets answer for the agent when it must not have the right to ask.
	sockets []string
}

// unit finds a socket of the package, or of a manual installation, and gives
// the service that answers on it.
func (s *Setup) unit(name string) (string, error) {
	for _, folder := range []string{"/etc/systemd/system/", "/usr/lib/systemd/system/"} {
		if _, err := os.Stat(s.at(folder + name + ".socket")); err == nil {
			service, err := os.ReadFile(s.at(folder + name + "@.service"))
			return string(service), err
		}
	}
	return "", fmt.Errorf("systemd does not have %s.socket: copy it from the folder packaging of this version, see \"Without a package\" in the installation guide", name)
}

// agent configures a machine whose services are read by an agent.
func (s *Setup) agent(from string) error {
	path := s.at("/etc/faraman/agent.json")
	if err := s.untouched(path, "To check it: faraman agent -config "+path+" -check. To start: systemctl enable --now faraman-agent"); err != nil {
		return err
	}
	if s.Root == "" {
		if _, err := user.Lookup(agentUser); err != nil {
			return fmt.Errorf("the user %s does not exist: install this version first, see the installation guide", agentUser)
		}
	}
	var i *invitation
	var err error
	if from != "" {
		i, err = readInvitation(from, time.Now())
	} else {
		s.title("File of this agent")
		s.say("\"faraman setup\" made it on the machine of the interface. Run it there first.")
		_, err = s.ask("Where is it on this machine, for example /root/dhcp"+invitationSuffix, "", func(a string) (err error) {
			from = a
			i, err = readInvitation(a, time.Now())
			return err
		})
	}
	if err != nil {
		return err
	}

	for _, f := range i.files(s) {
		if err := conflict(f); err != nil {
			return err
		}
	}

	r := &reading{}
	for _, m := range i.Modules {
		s.title(kindOf(m).label)
		switch m {
		case "kea-dhcp4":
			err = s.kea(r)
		case "openvpn":
			err = s.openvpn(r)
		case "linux":
			err = s.linux(r)
		case "chrony":
			err = s.chrony(r)
		case "wireguard":
			err = s.wireguard(r)
		}
		if err != nil {
			return err
		}
	}
	files, err := s.agentFiles(i, r)
	if err != nil {
		return err
	}

	s.title("Summary")
	s.say("Agent %s, which listens on %s and answers only to the interface.", i.Name, listen(i))
	for _, m := range r.modules {
		for _, name := range []string{"config_file", "lease_file", "status_file"} {
			if m.Settings[name] != nil {
				s.say("  reads %s", m.Settings[name])
			}
		}
		if m.Type == "chrony" {
			s.say("  asks chrony for the state of its clock and its sources")
		}
		if list, ok := m.Settings["certificates"].([]string); ok {
			s.say("  reads the updates, services and disks of this machine, and the certificates %s", cmp.Or(strings.Join(list, ", "), "of nothing"))
		}
	}
	if len(r.groups) > 0 {
		s.say("To read them, its service joins the group %s. It cannot write to them.", strings.Join(r.groups, ", "))
	}
	if len(r.status) > 0 {
		s.say("So that it can read the sessions, %s is opened to the group faraman, now and at each start of the machine. OpenVPN is neither changed nor restarted.", openvpnFolder)
	}
	if r.linux {
		s.say("So that it can ask systemd and apt or dnf, its service gets three more rights, in %s. Its user still has no right to change anything.", linuxDropIn)
	}
	for _, name := range r.sockets {
		switch name {
		case "faraman-chrony":
			s.say("So that it can read the state of chrony, but never change its clock, systemd opens %s to the group faraman. chrony is neither changed nor restarted.", chronySocket)
		case "faraman-wireguard":
			s.say("So that it can read the peers of WireGuard, but no private key, systemd opens %s to the group faraman. WireGuard is neither changed nor restarted.", wgPeers)
		case "faraman-aide":
			s.say("So that it can read the result of AIDE, but no name of a file, systemd opens %s to the group faraman. AIDE is neither changed nor started.", aideSocket)
		}
	}
	for _, c := range r.closed {
		s.say("Only root can open %s: the agent will not see it until you give the group faraman the right to read it.", c)
	}
	if err := s.confirm(); err != nil {
		return err
	}
	if err := s.write(files); err != nil {
		return err
	}
	commands := [][]string{{"systemctl", "daemon-reload"}}
	if len(r.status) > 0 {
		commands = append(commands, []string{"systemd-tmpfiles", "--create", s.at(tmpfilesRule)})
	}
	for _, name := range r.sockets {
		commands = append(commands, []string{"systemctl", "enable", "--now", name + ".socket"})
	}
	for n, c := range commands {
		if err := s.System(c[0], c[1:]...); err != nil {
			// The configuration is there: this assistant will not start again.
			s.say("\nThe configuration is written, but a command failed. Correct the cause, then run, as root:")
			for _, left := range append(commands[n:], []string{"systemctl", "enable", "--now", "faraman-agent"}) {
				s.say("  %s", strings.Join(left, " "))
			}
			return err
		}
	}

	s.title("Check, with the rights of the agent")
	check := []string{"-u", agentUser, "-g", "faraman"}
	for _, g := range r.groups {
		check = append(check, "-G", g)
	}
	if err := s.System("runuser", append(check, "--", s.Program, "agent", "-config", path, "-check")...); err != nil {
		s.say("The agent cannot read everything yet, and the interface will say the same.")
		if len(r.status) > 0 {
			s.say("If the file of OpenVPN is only empty, wait: a server fills it one minute after its start.")
		}
	}
	if err := s.start("faraman-agent"); err != nil {
		return err
	}
	s.title("What remains to do")
	if loopback(i.Host) {
		s.say("Look at Faraman: this machine appears there within a minute.")
	} else {
		s.say("1. Open the TCP port %d of this machine to the interface only.", i.Port)
		s.say("2. Look at Faraman: this machine appears there within a minute.")
	}
	return s.forget(from)
}

// forget proposes to delete the file, which has served and holds a key.
func (s *Setup) forget(from string) error {
	ok, err := s.yes(fmt.Sprintf("\nDelete %s? It is no longer needed, and holds the key of this agent.", from), true)
	if err != nil || !ok {
		return err
	}
	return os.Remove(from)
}

// freeModule gives the identifier of a module of this agent.
func (r *reading) freeModule(id string) string {
	n := 1
	for _, m := range r.modules {
		if m.ID == id || strings.HasPrefix(m.ID, id+"-") {
			n++
		}
	}
	if n == 1 {
		return id
	}
	return fmt.Sprintf("%s-%d", id, n)
}

func (s *Setup) kea(r *reading) error {
	conf, err := s.existing("Configuration of Kea", "/etc/kea/kea-dhcp4.conf")
	if err != nil {
		return err
	}
	leases, err := s.existing("Its leases", "/var/lib/kea/kea-leases4.csv")
	if err != nil {
		return err
	}
	r.modules = append(r.modules, agentModule{r.freeModule("dhcp"), "kea-dhcp4", map[string]any{"config_file": conf, "lease_file": leases}})
	return s.access(r, conf, leases)
}

func (s *Setup) openvpn(r *reading) error {
	found, err := filepath.Glob(s.at(openvpnFolder + "/status-*.log"))
	if err != nil {
		return err
	}
	var chosen []string
	switch len(found) {
	case 0:
		s.say("No status file in %s. OpenVPN creates it when it starts.", openvpnFolder)
		one, err := s.existing("Status file of OpenVPN", openvpnFolder+"/status-server.log")
		if err != nil {
			return err
		}
		chosen = []string{one}
	case 1:
		one, err := s.existing("Status file of OpenVPN", s.system(found[0]))
		if err != nil {
			return err
		}
		chosen = []string{one}
	default:
		s.say("This machine has several servers. Which ones should Faraman read?")
		var all []string
		for i := range found {
			found[i] = s.system(found[i])
			all = append(all, strconv.Itoa(i+1))
		}
		numbers, err := s.choose(found, strings.Join(all, ","), true)
		if err != nil {
			return err
		}
		for _, n := range numbers {
			chosen = append(chosen, found[n])
		}
	}
	for _, path := range chosen {
		r.modules = append(r.modules, agentModule{r.freeModule("vpn"), "openvpn", map[string]any{"status_file": path}})
		if filepath.Dir(path) == openvpnFolder {
			r.status = append(r.status, path)
		} else if err := s.access(r, path); err != nil {
			return err
		}
	}
	return nil
}

func (s *Setup) linux(r *reading) error {
	s.say("Which certificates should Faraman watch? Give files, patterns, or addresses of services on this machine, such as 127.0.0.1:443.")
	var list []string
	_, err := s.ask("Certificates, separated by commas, or - for none", "/etc/faraman/*.crt", func(a string) error {
		list = []string{}
		if a == "-" {
			return nil
		}
		for _, one := range split(a) {
			if err := linux.ValidCertificate(one); err != nil {
				return err
			}
			list = append(list, one)
		}
		return needed(a)
	})
	if err != nil {
		return err
	}
	settings := map[string]any{"certificates": list}
	// Only the packages of Debian and Ubuntu run AIDE each day by themselves.
	if _, err := os.Stat(s.at(dailyAIDE)); err == nil {
		s.say("AIDE checks the files of this machine each day. Faraman can show its result: numbers and dates, never the name of a file.")
		show, err := s.yes("Show the result of AIDE?", false)
		if err != nil {
			return err
		}
		if show {
			if _, err := s.unit("faraman-aide"); err != nil {
				return err
			}
			r.sockets = append(r.sockets, "faraman-aide")
			settings["aide_socket"] = aideSocket
		}
	}
	r.linux = true
	r.modules = append(r.modules, agentModule{r.freeModule("linux"), "linux", settings})
	// No group is joined for them: it would often open private keys as well.
	return nil
}

func (s *Setup) chrony(r *reading) error {
	s.say("Faraman shows whether the clock is right, and the sources that chrony follows.")
	clients, err := s.yes("Also show the machines that ask chrony for the time, with their addresses?", false)
	if err != nil {
		return err
	}
	settings := map[string]any{}
	if clients {
		settings["clients"] = true
	}
	closed := s.ChronyClosed != nil && s.ChronyClosed()
	if closed {
		s.say("chrony does not answer on its local port here, for example because of its setting \"cmdport 0\". systemd will ask it for the agent.")
	}
	if clients || closed {
		if err := s.chronyUser(); err != nil {
			return err
		}
		r.sockets = append(r.sockets, "faraman-chrony")
		settings["socket"] = chronySocket
	}
	r.modules = append(r.modules, agentModule{r.freeModule("time"), "chrony", settings})
	return nil
}

// chronyUser checks that the service has the user of chrony, whose name depends
// on the distribution.
func (s *Setup) chronyUser() error {
	service, err := s.unit("faraman-chrony")
	if err != nil {
		return err
	}
	users, err := os.ReadFile(s.at("/etc/passwd"))
	if err != nil {
		return err
	}
	for line := range strings.Lines(string(users)) {
		name, _, _ := strings.Cut(line, ":")
		if name != "_chrony" && name != "chrony" {
			continue
		}
		if !strings.Contains(service, "\nUser="+name+"\n") {
			return fmt.Errorf("chrony runs as the user %s here: write this name in faraman-chrony@.service, after \"User=\", then start the assistant again", name)
		}
		return nil
	}
	return errors.New("chrony is not installed on this machine: install it first, then start the assistant again")
}

func (s *Setup) wireguard(r *reading) error {
	if _, err := os.Stat(s.at("/usr/bin/wg")); err != nil {
		return errors.New("the program wg is missing: install the package wireguard-tools first, then start the assistant again")
	}
	s.say("Faraman shows which peers have a session, and what was exchanged. It never asks for a private key.")
	s.say("WireGuard only knows them by their public key: to give them names, see \"WireGuard\" in the installation guide.")
	if _, err := s.unit("faraman-wireguard"); err != nil {
		return err
	}
	r.sockets = append(r.sockets, "faraman-wireguard")
	r.modules = append(r.modules, agentModule{r.freeModule("wireguard"), "wireguard", map[string]any{}})
	return nil
}

// system is the contrary of at.
func (s *Setup) system(path string) string {
	return "/" + strings.TrimPrefix(strings.TrimPrefix(path, s.Root), "/")
}

// existing asks for a file. It can be missing if the service never ran.
func (s *Setup) existing(question, proposed string) (string, error) {
	for {
		path, err := s.ask(question, proposed, func(a string) error {
			if !filepath.IsAbs(a) || strings.ContainsAny(a, " \t\"\\%") {
				return errors.New("type the whole path, which starts with / and has no space")
			}
			if info, err := os.Stat(s.at(a)); err == nil && info.IsDir() {
				return errors.New("this is a folder")
			}
			return nil
		})
		if err != nil {
			return "", err
		}
		path = filepath.Clean(path)
		if _, err := os.Stat(s.at(path)); err == nil {
			return path, nil
		}
		ok, err := s.yes("  This file does not exist. Use it anyway?", false)
		if err != nil {
			return "", err
		}
		if ok {
			return path, nil
		}
	}
}

// access finds the groups that let the agent open files. The group of root is
// never one of them: it would open far more than these files.
func (s *Setup) access(r *reading, paths ...string) error {
	for _, path := range paths {
		steps := []string{path}
		for dir := filepath.Dir(path); dir != "/"; dir = filepath.Dir(dir) {
			steps = append(steps, dir)
		}
		for n, step := range steps {
			info, err := os.Stat(s.at(step))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			need := fs.FileMode(0o1) // enter a folder
			if n == 0 {
				need = 0o4 // read the file
			}
			if info.Mode()&need != 0 {
				continue
			}
			group := groupOf(info)
			if info.Mode()&(need<<3) == 0 || group == "" {
				if !slices.Contains(r.closed, step) {
					r.closed = append(r.closed, step)
				}
				continue
			}
			if group != "faraman" && !slices.Contains(r.groups, group) {
				r.groups = append(r.groups, group)
			}
		}
	}
	return nil
}

// groupOf names the group of a file, or nothing if it is that of root. Tests
// replace it.
var groupOf = func(info fs.FileInfo) string {
	gid, ok := gidOf(info)
	if !ok || gid == 0 {
		return ""
	}
	g, err := user.LookupGroupId(strconv.Itoa(gid))
	if err != nil {
		return ""
	}
	return g.Name
}

// listen keeps to the address that the interface uses, when this machine has
// it. Otherwise, for example behind a translation of addresses, the agent
// listens on all of them.
func listen(i *invitation) string {
	port := strconv.Itoa(i.Port)
	if i.Host == "localhost" {
		return "127.0.0.1:" + port
	}
	if own(i.Host) {
		return net.JoinHostPort(i.Host, port)
	}
	return ":" + port
}

// own tells whether an address is one of this machine.
func own(host string) bool {
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	all, _ := net.InterfaceAddrs()
	return slices.ContainsFunc(all, func(a net.Addr) bool {
		n, ok := a.(*net.IPNet)
		return ok && n.IP.Equal(ip)
	})
}

// loopback tells whether an address never leaves the machine.
func loopback(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

// rights opens the files of the service to the agent, and closes to it what the
// interface needs on this machine. The unit of the agent already names the
// usual files, but there can be several tokens.
func (s *Setup) rights(r *reading) string {
	text := ""
	if len(r.groups) > 0 {
		text = "# Lets the agent read the files of the service.\nSupplementaryGroups=" + strings.Join(r.groups, " ") + "\n"
	}
	tokens, _ := filepath.Glob(s.at("/etc/faraman/*-token"))
	for _, path := range tokens {
		if path = s.system(path); path != "/etc/faraman/pve-token" {
			text += "# Only the interface needs it.\nInaccessiblePaths=-" + path + "\n"
		}
	}
	return text
}

// files are those that the invitation holds.
func (i *invitation) files(s *Setup) []file {
	name := s.at("/etc/faraman/" + i.Name)
	return []file{shared(s.at("/etc/faraman/ca.crt"), []byte(i.CA)), shared(name+".crt", []byte(i.Cert)), shared(name+".key", []byte(i.Key))}
}

func (s *Setup) agentFiles(i *invitation, r *reading) ([]file, error) {
	cert, key := "/etc/faraman/"+i.Name+".crt", "/etc/faraman/"+i.Name+".key"
	conf, err := encode(&agentFile{Name: i.Name, Listen: listen(i), Modules: r.modules,
		TLS: map[string]string{"ca": "/etc/faraman/ca.crt", "cert": cert, "key": key}},
		"// Configuration of the agent, written by \"faraman setup\".\n")
	if err != nil {
		return nil, err
	}
	files := i.files(s)
	if rights := s.rights(r); rights != "" {
		files = append(files, public(s.at(dropIn), []byte("# Written by \"faraman setup\".\n[Service]\n"+rights)))
	}
	if r.linux {
		files = append(files, public(s.at(linuxDropIn), faraman.AgentLinux))
	}
	if len(r.sockets) > 0 {
		files = append(files, public(s.at(socketDropIn), faraman.AgentSocket))
	}
	if len(r.status) > 0 {
		rule := "# Written by \"faraman setup\": lets the agent read the sessions of OpenVPN.\n# Keep the 10- in the name of this file: the first rule for a folder wins.\nd " + openvpnFolder + " 0710 root faraman -\n"
		for _, path := range r.status {
			rule += "f " + path + " 0640 root faraman -\n"
		}
		files = append(files, public(s.at(tmpfilesRule), []byte(rule)))
	}
	// The configuration comes last: with it, the machine counts as configured.
	return append(files, shared(s.at("/etc/faraman/agent.json"), conf)), nil
}
