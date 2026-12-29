package setup

import (
	"bytes"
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
	openvpnFolder = "/run/openvpn-server"
	tmpfilesRule  = "/etc/tmpfiles.d/10-faraman-openvpn.conf"
	dropIn        = "/etc/systemd/system/faraman-agent.service.d/setup.conf"
	linuxDropIn   = "/etc/systemd/system/faraman-agent.service.d/linux.conf"
	chronyDropIn  = "/etc/systemd/system/faraman-agent.service.d/chrony.conf"
	chronySocket  = "/etc/systemd/system/faraman-chrony.socket"
	chronyService = "/etc/systemd/system/faraman-chrony@.service"
	chronyClients = "/run/faraman-chrony.sock" // as in packaging/faraman-chrony.socket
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
	// chrony is the user of chrony, when its clients are read.
	chrony string
}

// agent configures a machine whose services are read by an agent.
func (s *Setup) agent(from string) error {
	path := s.at("/etc/faraman/agent.json")
	if err := s.untouched(path, "To check it: faraman agent -config "+path+" -check. To start: systemctl enable --now faraman-agent"); err != nil {
		return err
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
		if list, ok := m.Settings["certificates"].([]string); ok {
			s.say("  reads the updates, services and disks of this machine, and the certificates %s", cmp.Or(strings.Join(list, ", "), "of nothing"))
		}
	}
	if slices.ContainsFunc(r.modules, func(m agentModule) bool { return m.Type == "chrony" }) {
		s.say("  asks chrony for the state of its clock and its sources")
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
	if r.chrony != "" {
		s.say("So that it can read the clients of chrony, and only them, systemd opens %s to the group faraman. chrony is neither changed nor restarted.", chronyClients)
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
	if len(r.status) > 0 {
		if err := s.System("systemd-tmpfiles", "--create", s.at(tmpfilesRule)); err != nil {
			return err
		}
	}

	if err := s.System("systemctl", "daemon-reload"); err != nil {
		return err
	}
	if r.chrony != "" {
		if err := s.System("systemctl", "enable", "--now", filepath.Base(chronySocket)); err != nil {
			return err
		}
	}

	s.title("Check, with the rights of the agent")
	check := []string{"-u", "faraman", "-g", "faraman"}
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
	s.say("1. Open the TCP port %d of this machine to the interface only.", i.Port)
	s.say("2. Look at Faraman: this machine appears there within a minute.")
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
	r.linux = true
	r.modules = append(r.modules, agentModule{r.freeModule("linux"), "linux", map[string]any{"certificates": list}})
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
		if r.chrony, err = s.chronyUser(); err != nil {
			return err
		}
		settings["clients_socket"] = chronyClients
	}
	r.modules = append(r.modules, agentModule{r.freeModule("time"), "chrony", settings})
	return nil
}

// chronyUser finds the user of chrony, whose name depends on the distribution.
func (s *Setup) chronyUser() (string, error) {
	users, err := os.ReadFile(s.at("/etc/passwd"))
	if err != nil {
		return "", err
	}
	for line := range strings.Lines(string(users)) {
		if name, _, _ := strings.Cut(line, ":"); name == "_chrony" || name == "chrony" {
			return name, nil
		}
	}
	return "", errors.New("chrony is not installed on this machine: install it first, then start the assistant again")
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
	if ip := net.ParseIP(i.Host); ip != nil {
		own, _ := net.InterfaceAddrs()
		for _, a := range own {
			if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
				return net.JoinHostPort(i.Host, port)
			}
		}
	}
	return ":" + port
}

func (s *Setup) agentFiles(i *invitation, r *reading) ([]file, error) {
	cert, key := "/etc/faraman/"+i.Name+".crt", "/etc/faraman/"+i.Name+".key"
	conf, err := encode(&agentFile{Name: i.Name, Listen: listen(i), Modules: r.modules,
		TLS: map[string]string{"ca": "/etc/faraman/ca.crt", "cert": cert, "key": key}},
		"// Configuration of the agent, written by \"faraman setup\".\n")
	if err != nil {
		return nil, err
	}
	files := []file{shared(s.at("/etc/faraman/ca.crt"), []byte(i.CA)), shared(s.at(cert), []byte(i.Cert)), shared(s.at(key), []byte(i.Key))}
	if len(r.groups) > 0 {
		files = append(files, public(s.at(dropIn), []byte("# Written by \"faraman setup\": lets the agent read the files of the service.\n[Service]\nSupplementaryGroups="+strings.Join(r.groups, " ")+"\n")))
	}
	if r.linux {
		files = append(files, public(s.at(linuxDropIn), faraman.AgentLinux))
	}
	if r.chrony != "" {
		service := bytes.Replace(faraman.ChronyService, []byte("\nUser=_chrony\n"), []byte("\nUser="+r.chrony+"\n"), 1)
		files = append(files, public(s.at(chronyDropIn), faraman.AgentChrony), public(s.at(chronySocket), faraman.ChronySocket), public(s.at(chronyService), service))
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
