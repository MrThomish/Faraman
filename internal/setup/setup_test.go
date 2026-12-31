package setup

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/MrThomish/faraman"
	"github.com/MrThomish/faraman/internal/config"
	"github.com/MrThomish/faraman/internal/modules"
	"github.com/MrThomish/faraman/internal/pki"
)

func TestMain(m *testing.M) {
	startDelay = 0
	taken = func(port string) bool { return port == "8444" }
	os.Exit(m.Run())
}

// machine is an empty system, with someone who types the answers.
type machine struct {
	*Setup
	t         *testing.T
	out       *bytes.Buffer
	passwords []string
	commands  []string
	admins    int
	fail      func(command string) error
}

func newMachine(t *testing.T) *machine {
	if runtime.GOOS == "windows" {
		t.Skip("the assistant only runs on Linux")
	}
	m := &machine{t: t, out: &bytes.Buffer{}, fail: func(string) error { return nil }}
	root := t.TempDir()
	m.Setup = &Setup{Out: m.out, Root: root, Authority: filepath.Join(root, "root/faraman-authority"), Program: "/usr/bin/faraman",
		Password: func(string) (string, error) {
			if len(m.passwords) == 0 {
				return "", errors.New("no password expected")
			}
			p := m.passwords[0]
			m.passwords = m.passwords[1:]
			return p, nil
		},
		Admin: func(conf string) error {
			m.admins++
			if _, err := os.Stat(conf); err != nil {
				t.Error("the administrator is created before the configuration")
			}
			return m.fail("admin")
		},
		System: func(name string, args ...string) error {
			c := strings.ReplaceAll(name+" "+strings.Join(args, " "), root, "")
			m.commands = append(m.commands, c)
			return m.fail(c)
		}}
	return m
}

func (m *machine) run(file string, answers ...string) error {
	m.t.Helper()
	m.In = bufio.NewReader(strings.NewReader(strings.Join(answers, "\n") + "\n"))
	err := m.Run(file)
	if rest, _ := m.In.ReadString(0); err == nil && rest != "" {
		m.t.Errorf("answers left: %q\n%s", rest, m.out)
	}
	return err
}

func (m *machine) put(path, content string, mode fs.FileMode) {
	m.t.Helper()
	full := m.at(path)
	if err := errors.Join(os.MkdirAll(filepath.Dir(full), 0o755), os.WriteFile(full, []byte(content), mode)); err != nil {
		m.t.Fatal(err)
	}
}

// units puts the sockets of the package on the machine.
func (m *machine) units(user string) {
	m.t.Helper()
	for _, name := range []string{"faraman-chrony.socket", "faraman-chrony@.service", "faraman-wireguard.socket", "faraman-wireguard@.service", "faraman-aide.socket", "faraman-aide@.service"} {
		b, err := os.ReadFile("../../packaging/" + name)
		if err != nil {
			m.t.Fatal(err)
		}
		m.put("/usr/lib/systemd/system/"+name, strings.Replace(string(b), "\nUser=_chrony\n", "\nUser="+user+"\n", 1), 0o644)
	}
}

func (m *machine) read(path string) string {
	m.t.Helper()
	b, err := os.ReadFile(m.at(path))
	if err != nil {
		m.t.Fatalf("%v\n%s", err, m.out)
	}
	return string(b)
}

// files lists what exists, except the folder of the tests itself.
func (m *machine) files() (list []string) {
	_ = filepath.WalkDir(m.Root, func(path string, d fs.DirEntry, _ error) error {
		if !d.IsDir() {
			list = append(list, strings.TrimPrefix(path, m.Root))
		}
		return nil
	})
	return list
}

// moved gives a configuration whose paths are those of the test.
func (m *machine) moved(path string) string {
	text := m.read(path)
	for _, folder := range []string{"/etc/faraman/", "/var/lib/"} {
		text = strings.ReplaceAll(text, `"`+folder, `"`+m.Root+folder)
	}
	out := filepath.Join(m.t.TempDir(), "moved.json")
	if err := os.WriteFile(out, []byte(text), 0o600); err != nil {
		m.t.Fatal(err)
	}
	return out
}

func (m *machine) web() *config.Interface {
	m.t.Helper()
	c, err := config.LoadInterface(m.moved("/etc/faraman/faraman.json"))
	if err != nil {
		m.t.Fatalf("%v\n%s", err, m.read("/etc/faraman/faraman.json"))
	}
	return c
}

func contains(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Errorf("%q is missing from:\n%s", p, text)
		}
	}
}

// Every module can be chosen in the assistant.
func TestKinds(t *testing.T) {
	for name := range modules.Builtin {
		if kindOf(name) == nil {
			t.Errorf("the assistant does not know the module %s", name)
		}
	}
	for _, k := range kinds {
		if modules.Builtin[k.module] == nil {
			t.Errorf("the module %s does not exist", k.module)
		}
	}
}

// Enter is enough for everything that has a usual answer.
func TestInterfaceAndAgent(t *testing.T) {
	m := newMachine(t)
	if err := os.MkdirAll(m.at("/etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../usr/share/zoneinfo/Europe/Paris", m.at("/etc/localtime")); err != nil {
		t.Fatal(err)
	}
	err := m.run("",
		"",                            // role: interface
		"faraman.example.org", "", "", // address, port, time zone
		"1", "127.0.0.1", "", "y", // Kea
		"2", "vpn.example.org", "Gate & door", "", // OpenVPN
		"", "", "", // options
		"", // write
		"") // start
	if err != nil {
		t.Fatalf("%v\n%s", err, m.out)
	}
	c := m.web()
	if c.Listen != ":8443" || c.Timezone != "Europe/Paris" || c.Mail != nil || c.Privacy != nil || c.Support != "" || m.admins != 1 {
		t.Errorf("unexpected configuration: %+v", c)
	}
	if len(c.Sources) != 2 || c.Sources[0].ID != "dhcp" || c.Sources[0].Name != "DHCP" || c.Sources[0].URL != "https://127.0.0.1:9443" ||
		c.Sources[1].ID != "vpn" || c.Sources[1].Name != "Gate & door" || c.Sources[1].URL != "https://vpn.example.org:9443" {
		t.Errorf("unexpected sources: %+v", c.Sources)
	}
	contains(t, m.read("/etc/faraman/faraman.json"), "Gate & door")
	if got := strings.Join(m.commands, "\n"); got != "systemctl enable --now faraman\nsystemctl is-active --quiet faraman" {
		t.Errorf("unexpected commands: %s", got)
	}
	for path, mode := range map[string]fs.FileMode{
		"/etc/faraman/faraman.json": 0o640, "/etc/faraman/web.key": 0o640, "/etc/faraman/faraman-interface.key": 0o640,
		"/root/faraman-authority/ca.key": 0o600, "/root/faraman-authority/dhcp.faraman": 0o600,
	} {
		if info, err := os.Stat(m.at(path)); err != nil || info.Mode().Perm() != mode {
			t.Errorf("%s: %v %v", path, info, err)
		}
	}
	if info, err := os.Stat(m.Authority); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the folder of the authority is open: %v %v", info, err)
	}
	contains(t, m.out.String(), "127.0.0.1: this is this very machine. Configure its agent, as root:\n     faraman setup "+m.Authority+"/dhcp.faraman\n",
		"scp "+m.Authority+"/vpn.faraman root@vpn.example.org:/root/", "faraman setup /root/vpn.faraman")
	if strings.Contains(m.out.String(), "root@127.0.0.1") {
		t.Error("the file of the agent goes from this machine to itself")
	}

	// The file made for the agent goes to its machine.
	a := newMachine(t)
	a.put("/root/dhcp.faraman", m.read("/root/faraman-authority/dhcp.faraman"), 0o600)
	a.put("/etc/kea/kea-dhcp4.conf", "{}", 0o640)
	a.put("/var/lib/kea/kea-leases4.csv", "", 0o644)
	old := groupOf
	defer func() { groupOf = old }()
	groupOf = func(fs.FileInfo) string { return "_kea" }
	if err := a.run(a.at("/root/dhcp.faraman"), "", "", "", "", ""); err != nil {
		t.Fatalf("%v\n%s", err, a.out)
	}
	got, err := config.LoadAgent(a.moved("/etc/faraman/agent.json"))
	if err != nil {
		t.Fatalf("%v\n%s", err, a.read("/etc/faraman/agent.json"))
	}
	if got.Name != "dhcp" || got.Listen != "127.0.0.1:9443" || len(got.Runners) != 1 || got.Runners[0].Type != "kea-dhcp4" {
		t.Errorf("unexpected agent: %+v", got)
	}
	if strings.Contains(a.out.String(), "9443 of this machine") {
		t.Error("a port that nobody uses from outside must be opened")
	}
	contains(t, a.read(dropIn), "\n[Service]\n", "\nSupplementaryGroups=_kea\n")
	contains(t, strings.Join(a.commands, "\n"), "systemctl daemon-reload\nrunuser -u faraman-agent -g faraman -G _kea -- /usr/bin/faraman agent -config /etc/faraman/agent.json -check\nsystemctl enable --now faraman-agent")
	if _, err := os.Stat(a.at("/root/dhcp.faraman")); err == nil {
		t.Error("the file of the agent is still there")
	}

	// The two sides recognise each other, and nobody else.
	pool, cert, err := pki.Load(got.TLS.CA, got.TLS.Cert, got.TLS.Key)
	if err != nil {
		t.Fatal(err)
	}
	l, err := tls.Listen("tcp", "127.0.0.1:0", pki.AgentTLS(pool, cert, got.ClientName))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte("hello"))
			_ = c.Close()
		}
	}()
	pool, client, err := pki.Load(c.AgentTLS.CA, c.AgentTLS.Cert, c.AgentTLS.Key)
	if err != nil {
		t.Fatal(err)
	}
	hello := func(conf *tls.Config) error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		conn, err := (&tls.Dialer{NetDialer: &net.Dialer{}, Config: conf}).DialContext(ctx, "tcp", l.Addr().String())
		if err != nil {
			return err
		}
		defer conn.Close()
		_, err = conn.Read(make([]byte, 5))
		return err
	}
	if err := hello(pki.ClientTLS(pool, client)); err != nil {
		t.Errorf("the interface cannot read the agent: %v", err)
	}
	if err := hello(pki.ClientTLS(pool, cert)); err == nil {
		t.Error("an agent can read another one")
	}
}

func TestOptions(t *testing.T) {
	m := newMachine(t)
	m.put("/etc/systemd/journald@faraman.conf", "[Journal]\nMaxRetentionSec=90day\n", 0o644)
	m.put("/root/pve.pem", "", 0o644)
	ca, err := pki.NewAuthority(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	m.put("/root/pve.pem", string(ca.Cert), 0o644)
	const token = "faraman@pve!web=00000000-0000-4000-8000-000000000000"
	m.passwords = []string{"not a secret", token, "mail secret"}
	err = m.run("",
		"1", "faraman.example.org,192.0.2.1", "0", "+443", "8444", "9000", "Mars/Olympus", "Europe/Paris",
		"1,3", "3", "192.0.2.30", "/nowhere", m.at("/root/pve.pem"), "web", token, "", "", "",
		"y", "mail.example.org", "none", "tls", "not an address", "faraman@example.org", "faraman", // mail
		"yes", "Example Company", "privacy@example.org",
		"help desk, extension 4242",
		"y", "y")
	if err != nil {
		t.Fatalf("%v\n%s", err, m.out)
	}
	c := m.web()
	if c.Listen != ":9000" || c.Support != "help desk, extension 4242" || c.AgentTLS != (config.TLS{}) {
		t.Errorf("unexpected configuration: %+v", c)
	}
	if c.Mail == nil || c.Mail.Port != 465 || c.Mail.URL != "https://faraman.example.org:9000" || c.Mail.From != "faraman@example.org" {
		t.Errorf("unexpected mail server: %+v", c.Mail)
	}
	if c.Privacy == nil || c.Privacy.Controller != "Example Company" || c.Privacy.LogDays != 90 {
		t.Errorf("unexpected privacy: %+v", c.Privacy)
	}
	if len(c.Sources) != 1 || c.Sources[0].ID != "pve" || len(c.Sources[0].Runners) != 1 {
		t.Errorf("unexpected sources: %+v", c.Sources)
	}
	if m.read("/etc/faraman/pve-token") != token+"\n" || m.read("/etc/faraman/mail-password") != "mail secret\n" || m.read("/etc/faraman/pve-root-ca.pem") != string(ca.Cert) {
		t.Error("a file named by the configuration is wrong")
	}
	block, _ := pem.Decode([]byte(m.read("/etc/faraman/web.crt")))
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil || cert.VerifyHostname("faraman.example.org") != nil || cert.VerifyHostname("192.0.2.1") != nil {
		t.Errorf("the certificate does not fit the addresses: %v", err)
	}
	for _, hidden := range []string{token, "mail secret"} {
		if strings.Contains(m.out.String(), hidden) || strings.Contains(m.read("/etc/faraman/faraman.json"), hidden) {
			t.Errorf("%q is shown", hidden)
		}
	}
	contains(t, m.out.String(), "a machine of its own", "from 1 to 65535", "already uses the port 8444", "written USER@REALM!NAME", "This is not the secret of faraman@pve!web", "accepted for a server on this machine only")
}

// A port below 1024 needs a right, which the service gets before it starts.
func TestLowPort(t *testing.T) {
	for port, low := range map[string]bool{"443": true, "1023": true, "1024": false, "": false} {
		m := newMachine(t)
		m.passwords = []string{"00000000-0000-4000-8000-000000000000"}
		if err := m.run("", "1", "faraman.example.org", port, "UTC", "3", "192.0.2.30", "", "root@pam!other", "", "", "", "", "", "", ""); err != nil {
			t.Fatalf("%v\n%s", err, m.out)
		}
		if c := m.web(); port != "" && c.Listen != ":"+port {
			t.Errorf("port %s: listens on %s", port, c.Listen)
		}
		if got := m.read("/etc/faraman/pve-token"); got != "root@pam!other=00000000-0000-4000-8000-000000000000\n" {
			t.Errorf("unexpected token: %s", got)
		}
		start := "systemctl enable --now faraman\nsystemctl is-active --quiet faraman"
		if !low {
			if _, err := os.Stat(m.at(webDropIn)); err == nil || strings.Join(m.commands, "\n") != start {
				t.Errorf("port %s: the service gets a right for nothing: %v", port, m.commands)
			}
			continue
		}
		contains(t, m.read(webDropIn), "\n[Service]\nAmbientCapabilities=CAP_NET_BIND_SERVICE\nCapabilityBoundingSet=CAP_NET_BIND_SERVICE\n")
		contains(t, m.out.String(), "Linux reserves the ports below 1024", "Open the TCP port "+port)
		if strings.Contains(m.out.String(), "example.org:443") {
			t.Error("the address names the usual port")
		}
		if got := strings.Join(m.commands, "\n"); got != "systemctl daemon-reload\n"+start {
			t.Errorf("port %s: %s", port, got)
		}
	}
}

// Everything that is read on one machine goes to its only agent.
func TestSameMachineTwice(t *testing.T) {
	m := newMachine(t)
	if err := m.run("", "1", "faraman.example.org", "", "UTC", "1", "gate.example.org", "", "y", "2", "Gate.example.org", "y", "1,5", "gate.example.org", "", "", "", "", "", ""); err != nil {
		t.Fatalf("%v\n%s", err, m.out)
	}
	if c := m.web(); len(c.Sources) != 1 || c.Sources[0].ID != "dhcp" {
		t.Errorf("unexpected sources: %+v", c.Sources)
	}
	i, err := readInvitation(m.at("/root/faraman-authority/dhcp.faraman"), time.Now())
	if err != nil || strings.Join(i.Modules, " ") != "kea-dhcp4 openvpn chrony" {
		t.Errorf("unexpected agent: %+v %v", i, err)
	}
	contains(t, m.out.String(), "Gate.example.org was already given")
}

// Both roles on one machine: the agent never sees what only the interface needs.
func TestInterfaceHiddenFromAgent(t *testing.T) {
	unit, err := os.ReadFile("../../packaging/faraman-agent.service")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, string(unit), "\nUser="+agentUser+"\nGroup=faraman\n", "-/etc/faraman/users.key", "-/etc/faraman/web.key", "-/etc/faraman/faraman-interface.key",
		"-/etc/faraman/pve-token", "-"+mailPassword)
	users, err := os.ReadFile("../../packaging/sysusers.conf")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, string(users), "\nu "+agentUser+" -")
	m := newMachine(t)
	m.put("/etc/faraman/pve-token", "x", 0o640)
	m.put("/etc/faraman/pve-2-token", "x", 0o640)
	if err := m.run(invite(t, func(i *invitation) { i.Host = "localhost" }, "linux"), "", "", "", ""); err != nil {
		t.Fatalf("%v\n%s", err, m.out)
	}
	if got := m.read(dropIn); !strings.HasSuffix(got, "\nInaccessiblePaths=-/etc/faraman/pve-2-token\n") || strings.Contains(got, "pve-token") {
		t.Errorf("unexpected rights: %s", got)
	}
	contains(t, m.read("/etc/faraman/agent.json"), `"listen": "127.0.0.1:9443"`)
}

// The folder of the configuration, once deleted, comes back closed.
func TestFolderDeleted(t *testing.T) {
	m := newMachine(t)
	if err := m.run(invite(t, func(*invitation) {}, "linux"), "", "", "", ""); err != nil {
		t.Fatalf("%v\n%s", err, m.out)
	}
	if info, err := os.Stat(m.at("/etc/faraman")); err != nil || info.Mode().Perm() != 0o750 {
		t.Errorf("%v %v", info, err)
	}
}

// A command that fails says which ones are left: the assistant refuses to start
// again on this machine.
func TestCommandsLeft(t *testing.T) {
	m := newMachine(t)
	m.units("_chrony")
	m.put("/usr/bin/wg", "", 0o755)
	m.fail = func(c string) error {
		if strings.Contains(c, "faraman-wireguard.socket") {
			return errors.New("refused")
		}
		return nil
	}
	if err := m.run(invite(t, func(*invitation) {}, "wireguard"), ""); err == nil || err.Error() != "refused" {
		t.Errorf("unexpected error: %v", err)
	}
	contains(t, m.out.String(), "then run, as root:\n  systemctl enable --now faraman-wireguard.socket\n  systemctl enable --now faraman-agent\n")
}

// Giving up, or stopping in the middle, leaves nothing behind.
func TestNothingWritten(t *testing.T) {
	answers := []string{"1", "faraman.example.org", "", "UTC", "1", "192.0.2.10", "", "", "", "", "", "n"}
	for n := range len(answers) + 1 {
		m := newMachine(t)
		if err := m.run("", answers[:n]...); err == nil {
			t.Errorf("no error after %d answers", n)
		}
		if left := m.files(); len(left) > 0 || len(m.commands) > 0 || m.admins > 0 {
			t.Errorf("after %d answers: %v %v", n, left, m.commands)
		}
	}
}

func TestNeverReplaces(t *testing.T) {
	yes := []string{"1", "faraman.example.org", "", "UTC", "1", "192.0.2.10", "", "", "", "", "", "y", "y"}
	for _, path := range []string{"/etc/faraman/faraman.json", "/etc/faraman/web.key", "/etc/faraman/ca.crt", "/root/faraman-authority/dhcp.faraman"} {
		for _, content := range []string{"mine", ""} {
			m := newMachine(t)
			m.put(path, content, 0o600)
			if err := m.run("", yes...); err == nil || !strings.Contains(err.Error(), path) {
				t.Errorf("%s: %v", path, err)
			}
			if left := m.files(); len(left) != 1 || m.read(path) != content {
				t.Errorf("%s: %v", path, left)
			}
		}
	}
	// What was typed must not be lost: the question comes after the check.
	m := newMachine(t)
	m.put("/etc/faraman/pve-token", "mine", 0o600)
	if err := m.run("", "1", "faraman.example.org", "", "UTC", "3"); err == nil || !strings.Contains(err.Error(), "pve-token already exists") {
		t.Errorf("unexpected error: %v", err)
	}
	m = newMachine(t)
	m.put("/etc/faraman/both.key", "mine", 0o600)
	if err := m.run(invite(t, func(*invitation) {}, "openvpn")); err == nil || !strings.Contains(err.Error(), "both.key already exists") {
		t.Errorf("unexpected error: %v", err)
	}
}

// A disk that fills up, or a folder that cannot be made, leaves nothing half
// written: the assistant can be started again.
func TestAllTheFilesOrNone(t *testing.T) {
	m := newMachine(t)
	at := func(path string) file { return file{path: filepath.Join(m.Root, path), data: []byte("x"), mode: 0o600} }
	// Nothing is wrong when the files are compared with what is there.
	if err := m.write([]file{at("etc/a"), at("etc/b"), at("etc/a/c")}); err == nil {
		t.Fatal("a file is made inside another one")
	}
	if left := m.files(); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// A second configuration can use an authority that already exists.
func TestExistingAuthority(t *testing.T) {
	m := newMachine(t)
	ca, err := pki.NewAuthority(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	m.put("/root/faraman-authority/ca.crt", string(ca.Cert), 0o600)
	m.put("/root/faraman-authority/ca.key", string(ca.Key), 0o600)
	if err := m.run("", "1", "faraman.example.org", "", "UTC", "2", "192.0.2.20", "", "", "", "", "", "", ""); err != nil {
		t.Fatalf("%v\n%s", err, m.out)
	}
	if m.read("/etc/faraman/ca.crt") != string(ca.Cert) || m.read("/root/faraman-authority/ca.key") != string(ca.Key) {
		t.Error("the authority changed")
	}
}

func TestFailures(t *testing.T) {
	answers := []string{"1", "faraman.example.org", "", "UTC", "1", "192.0.2.10", "", "", "", "", "", ""}
	m := newMachine(t)
	tries := 0
	m.fail = func(c string) error {
		if c == "admin" {
			if tries++; tries < 3 {
				return errors.New("wrong code")
			}
		}
		if strings.Contains(c, "is-active") {
			return errors.New("inactive")
		}
		return nil
	}
	if err := m.run("", append(answers, "", "y", "")...); err == nil || !strings.Contains(err.Error(), "stopped at once") || tries != 3 {
		t.Errorf("%d tries, %v", tries, err)
	}
	m = newMachine(t)
	m.fail = func(string) error { return errors.New("wrong code") }
	if err := m.run("", append(answers, "n")...); err == nil || !strings.Contains(err.Error(), "faraman user init") {
		t.Errorf("no way to go on: %v", err)
	}
}

func invite(t *testing.T, change func(*invitation), kinds ...string) string {
	t.Helper()
	ca, err := pki.NewAuthority(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	p, err := pki.NewServer(ca, "both", []string{"192.0.2.10"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	i := &invitation{Version: invitationVersion, Name: "both", Host: "192.0.2.10", Port: 9443, Modules: kinds, CA: string(ca.Cert), Cert: string(p.Cert), Key: string(p.Key)}
	change(i)
	raw, err := encode(i, "")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "both.faraman")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// One agent for Kea and two OpenVPN servers, with files that nobody can open.
func TestAgentWithSeveralServices(t *testing.T) {
	m := newMachine(t)
	old := groupOf
	defer func() { groupOf = old }()
	groupOf = func(fs.FileInfo) string { return "" } // that of root
	m.put("/etc/kea/kea-dhcp4.conf", "{}", 0o640)
	m.put("/run/openvpn-server/status-tcp.log", "", 0o600)
	m.put("/run/openvpn-server/status-udp.log", "", 0o600)
	file := invite(t, func(*invitation) {}, "kea-dhcp4", "openvpn")
	err := m.run(file, "", "", "n", "relative", "/var/lib/kea/leases.csv", "y", "", "y", "n", "n")
	if err != nil {
		t.Fatalf("%v\n%s", err, m.out)
	}
	got, err := config.LoadAgent(m.moved("/etc/faraman/agent.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range got.Runners {
		ids = append(ids, r.ID)
	}
	if strings.Join(ids, " ") != "dhcp vpn vpn-2" || got.Listen != ":9443" {
		t.Errorf("unexpected agent: %v %+v", ids, got)
	}
	contains(t, m.read(tmpfilesRule), "d /run/openvpn-server 0710 root faraman -\nf /run/openvpn-server/status-tcp.log 0640 root faraman -\nf /run/openvpn-server/status-udp.log 0640 root faraman -\n")
	contains(t, m.out.String(), "Only root can open /etc/kea/kea-dhcp4.conf", "To start it later")
	if _, err := os.Stat(m.at(dropIn)); err == nil {
		t.Error("the agent joins a group for nothing")
	}
	contains(t, strings.Join(m.commands, "\n"), "systemd-tmpfiles --create "+tmpfilesRule)
	if _, err := os.Stat(file); err != nil {
		t.Error("the file of the agent was deleted without asking")
	}
}

// The state of Linux, alone and beside Kea.
func TestLinux(t *testing.T) {
	w := newMachine(t)
	err := w.run("", "1", "faraman.example.org", "", "UTC",
		"1,4", "192.0.2.10", "", "y", // Kea and Linux on the same machine
		"4", "files.example.org", "", "y", // the name of the machine is proposed
		"4", "192.0.2.30", "", "", // but not its address
		"", "", "", "", "")
	if err != nil {
		t.Fatalf("%v\n%s", err, w.out)
	}
	var names []string
	for _, source := range w.web().Sources {
		names = append(names, source.ID+": "+source.Name)
	}
	if got := strings.Join(names, "; "); got != "dhcp-linux: DHCP, Linux; linux: files; linux-2: Linux" {
		t.Errorf("unexpected sources: %s", got)
	}

	m := newMachine(t)
	if err := m.run(invite(t, func(*invitation) {}, "linux"), "example.org", "/etc/ssl/site.pem, 127.0.0.1:443", "", "", ""); err != nil {
		t.Fatalf("%v\n%s", err, m.out)
	}
	contains(t, m.read("/etc/faraman/agent.json"), `"/etc/ssl/site.pem"`, `"127.0.0.1:443"`)
	contains(t, m.out.String(), "neither a file", "This answer does not fit", linuxDropIn)
	if m.read(linuxDropIn) != string(faraman.AgentLinux) || !strings.Contains(m.read(linuxDropIn), "\n[Service]\n") {
		t.Errorf("unexpected rights: %s", m.read(linuxDropIn))
	}
	if _, err := os.Stat(m.at(dropIn)); err == nil {
		t.Error("the agent joins a group for nothing")
	}
	if got, err := config.LoadAgent(m.moved("/etc/faraman/agent.json")); err != nil || len(got.Runners) != 1 || got.Runners[0].Type != "linux" {
		t.Errorf("unexpected agent: %+v %v", got, err)
	}

	m = newMachine(t)
	if err := m.run(invite(t, func(*invitation) {}, "linux"), "-", "", "", ""); err != nil {
		t.Fatalf("%v\n%s", err, m.out)
	}
	contains(t, m.read("/etc/faraman/agent.json"), `"certificates": []`)
	if _, err := config.LoadAgent(m.moved("/etc/faraman/agent.json")); err != nil {
		t.Error(err)
	}
}

// The result of AIDE is only proposed where it runs each day, and only shown to
// those who want it.
func TestAIDE(t *testing.T) {
	for answer, shown := range map[string]bool{"": false, "y": true} {
		m := newMachine(t)
		m.put(dailyAIDE, "", 0o755)
		if answer == "y" {
			if err := m.run(invite(t, func(*invitation) {}, "linux"), "", "y"); err == nil || !strings.Contains(err.Error(), "does not have faraman-aide.socket") {
				t.Errorf("a socket that systemd does not have: %v", err)
			}
		}
		m.units("_chrony")
		m.out.Reset()
		if err := m.run(invite(t, func(*invitation) {}, "linux"), "", answer, "", "", ""); err != nil {
			t.Fatalf("%v\n%s", err, m.out)
		}
		if got, err := config.LoadAgent(m.moved("/etc/faraman/agent.json")); err != nil || len(got.Runners) != 1 {
			t.Errorf("unexpected agent: %+v %v", got, err)
		}
		commands := strings.Join(m.commands, "\n")
		if !shown {
			if strings.Contains(m.read("/etc/faraman/agent.json")+commands, "aide") {
				t.Error("AIDE is read without being asked for")
			}
			continue
		}
		contains(t, m.read("/etc/faraman/agent.json"), `"aide_socket": "`+aideSocket+`"`)
		contains(t, m.read("/usr/lib/systemd/system/faraman-aide.socket"), "\nListenStream="+aideSocket+"\n", "\nSocketGroup=faraman\n", "\nSocketMode=0660\n")
		contains(t, commands, "systemctl enable --now faraman-aide.socket\nrunuser ")
		contains(t, m.out.String(), aideSocket)
	}
}

// The clients of chrony are only shown to those who want it, and its socket is
// only opened if they do, or if there is no other way.
func TestChrony(t *testing.T) {
	m := newMachine(t)
	if err := m.run(invite(t, func(*invitation) {}, "chrony"), "", "", "", ""); err != nil {
		t.Fatalf("%v\n%s", err, m.out)
	}
	if got, err := config.LoadAgent(m.moved("/etc/faraman/agent.json")); err != nil || len(got.Runners) != 1 || got.Runners[0].Type != "chrony" || got.Runners[0].ID != "time" {
		t.Errorf("unexpected agent: %+v %v", got, err)
	}
	if list := strings.Join(m.files(), " "); strings.Contains(list, "chrony") || strings.Contains(m.read("/etc/faraman/agent.json"), "sock") {
		t.Errorf("the list of clients is read without being asked for: %s", list)
	}

	for _, user := range []string{"_chrony", "chrony"} {
		m = newMachine(t)
		m.put("/etc/passwd", "root:x:0:0:root:/root:/bin/bash\n"+user+":x:101:103:Chrony daemon,,,:/var/lib/chrony:/usr/sbin/nologin\n", 0o644)
		if err := m.run(invite(t, func(*invitation) {}, "chrony"), "y"); err == nil || !strings.Contains(err.Error(), "does not have faraman-chrony.socket") {
			t.Errorf("a socket that systemd does not have: %v", err)
		}
		m.units("someone")
		if err := m.run(invite(t, func(*invitation) {}, "chrony"), "y"); err == nil || !strings.Contains(err.Error(), "as the user "+user+" here") {
			t.Errorf("a service with another user than chrony: %v", err)
		}
		m.units(user)
		m.out.Reset()
		if err := m.run(invite(t, func(*invitation) {}, "chrony"), "y", "", "", ""); err != nil {
			t.Fatalf("%v\n%s", err, m.out)
		}
		service := m.read("/usr/lib/systemd/system/faraman-chrony@.service")
		contains(t, service, "chronyc -c -n -m clients activity; ")
		if strings.Count(service, "\nUser=") != 1 || m.read(socketDropIn) != string(faraman.AgentSocket) {
			t.Errorf("unexpected service: %s", service)
		}
		contains(t, m.read("/usr/lib/systemd/system/faraman-chrony.socket"), "\nListenStream="+chronySocket+"\n", "\nSocketGroup=faraman\n", "\nSocketMode=0660\n")
		contains(t, m.read("/etc/faraman/agent.json"), `"clients": true`, `"socket": "`+chronySocket+`"`)
		contains(t, m.out.String(), chronySocket)
		if strings.Contains(m.out.String(), "cmdport") {
			t.Error("the local port is open here")
		}
		contains(t, strings.Join(m.commands, "\n"), "systemctl daemon-reload\nsystemctl enable --now faraman-chrony.socket\nrunuser ")
	}

	m = newMachine(t)
	m.ChronyClosed = func() bool { return true }
	m.units("_chrony")
	m.put("/etc/passwd", "_chrony:x:101:103::/var/lib/chrony:/usr/sbin/nologin\n", 0o644)
	if err := m.run(invite(t, func(*invitation) {}, "chrony"), "", "", "", ""); err != nil {
		t.Fatalf("%v\n%s", err, m.out)
	}
	contains(t, m.read("/etc/faraman/agent.json"), `"socket": "`+chronySocket+`"`)
	contains(t, m.out.String(), "cmdport 0", chronySocket)
	contains(t, strings.Join(m.commands, "\n"), "systemctl enable --now faraman-chrony.socket")
	if strings.Contains(m.read("/etc/faraman/agent.json"), "clients") {
		t.Error("the clients are shown without being asked for")
	}
	if got, err := config.LoadAgent(m.moved("/etc/faraman/agent.json")); err != nil || len(got.Runners) != 1 {
		t.Errorf("unexpected agent: %+v %v", got, err)
	}

	m = newMachine(t)
	m.units("_chrony")
	m.put("/etc/passwd", "root:x:0:0:root:/root:/bin/bash\n", 0o644)
	if err := m.run(invite(t, func(*invitation) {}, "chrony"), "y", "", "", ""); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Errorf("the clients of an absent chrony are accepted: %v", err)
	}
	if len(m.commands) != 0 {
		t.Errorf("commands were run: %v", m.commands)
	}
}

func TestWireGuard(t *testing.T) {
	m := newMachine(t)
	m.units("_chrony")
	file := invite(t, func(*invitation) {}, "chrony", "wireguard")
	m.put("/etc/passwd", "_chrony:x:101:103::/var/lib/chrony:/usr/sbin/nologin\n", 0o644)
	if err := m.run(file, "y", "", "", ""); err == nil || !strings.Contains(err.Error(), "wireguard-tools") || len(m.commands) != 0 {
		t.Errorf("WireGuard is accepted without its program: %v %v", err, m.commands)
	}
	m.put("/usr/bin/wg", "", 0o755)
	if err := m.run(file, "y", "", "", ""); err != nil {
		t.Fatalf("%v\n%s", err, m.out)
	}
	got, err := config.LoadAgent(m.moved("/etc/faraman/agent.json"))
	if err != nil || len(got.Runners) != 2 || got.Runners[1].Type != "wireguard" || got.Runners[1].ID != "wireguard" {
		t.Errorf("unexpected agent: %+v %v", got, err)
	}
	contains(t, m.read("/usr/lib/systemd/system/faraman-wireguard.socket"), "\nListenStream="+wgPeers+"\n", "\nSocketGroup=faraman\n", "\nSocketMode=0660\n")
	if m.read(socketDropIn) != string(faraman.AgentSocket) {
		t.Error("the files of WireGuard are not those of the package")
	}
	contains(t, m.out.String(), wgPeers)
	contains(t, strings.Join(m.commands, "\n"), "systemctl enable --now faraman-chrony.socket\nsystemctl enable --now faraman-wireguard.socket\nrunuser ")
}

func TestWrongInvitation(t *testing.T) {
	for name, change := range map[string]func(*invitation){
		"made by another version": func(i *invitation) { i.Version = 2 },
		"was not made by":         func(i *invitation) { i.Version = 0 },
		"is damaged":              func(i *invitation) { i.Name = "../x" },
		"asks for the module":     func(i *invitation) { i.Modules = []string{"proxmox"} },
		"tls":                     func(i *invitation) { i.Key = i.Cert },
		"no certificate":          func(i *invitation) { i.CA = "" },
	} {
		m := newMachine(t)
		if err := m.run(invite(t, change, "openvpn")); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
		if left := m.files(); len(left) > 0 {
			t.Errorf("%s: %v", name, left)
		}
	}
	// Another authority than that of the file.
	other := invite(t, func(*invitation) {}, "openvpn")
	i, err := readInvitation(other, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readInvitation(other, time.Now().Add(-48*time.Hour)); err == nil || !strings.Contains(err.Error(), "clock") {
		t.Errorf("a certificate of the future is accepted: %v", err)
	}
	if _, err := readInvitation(invite(t, func(n *invitation) { n.CA = i.CA }, "openvpn"), time.Now()); err == nil {
		t.Error("the certificate of another authority is accepted")
	}
}

func TestHosts(t *testing.T) {
	for _, good := range []string{"faraman", "faraman.example.org", "192.0.2.1", "2001:db8::1", "a-b.example"} {
		if err := isHost(good); err != nil {
			t.Error(err)
		}
	}
	for _, bad := range []string{"", "https://faraman", "faraman:8443", "192.0.2", "192.0.2.300", "a b", "-a", "a..b", "a/b"} {
		if isHost(bad) == nil {
			t.Errorf("%q is accepted", bad)
		}
	}
}

// In its image, the assistant only writes files, for the interface.
func TestContainer(t *testing.T) {
	m := newMachine(t)
	m.Container = true
	m.Authority = m.at("/authority")
	folders := []string{m.at("/etc/faraman"), m.at("/var/lib/faraman"), m.Authority}

	if err := m.run(""); err == nil || !strings.Contains(err.Error(), "compose.yaml") {
		t.Errorf("a missing folder must be named: %v", err)
	}
	for _, f := range folders {
		if err := os.MkdirAll(f, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if os.Geteuid() != 0 { // root writes everywhere
		if err := os.Chmod(m.Authority, 0o500); err != nil { // #nosec G302 -- a folder
			t.Fatal(err)
		}
		if err := m.run(""); err == nil || !strings.Contains(err.Error(), "chown") {
			t.Errorf("a folder that cannot be written must be named: %v", err)
		}
		if err := os.Chmod(m.Authority, 0o700); err != nil { // #nosec G302 -- a folder
			t.Fatal(err)
		}
	}
	if err := m.run("/authority/dhcp.faraman"); err == nil || !strings.Contains(err.Error(), "package") {
		t.Errorf("an agent was accepted: %v", err)
	}
	if got := m.files(); len(got) != 0 {
		t.Fatalf("files were left: %v", got)
	}

	m.out.Reset()
	ca, err := pki.NewAuthority(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	m.put("/authority/pve-root-ca.pem", string(ca.Cert), 0o644)
	m.passwords = []string{"faraman@pve!web=00000000-0000-4000-8000-000000000000"}
	err = m.run("",
		"faraman.example.org", "0", "443", "Europe/Paris",
		"1", "localhost", "127.0.0.2", "::1", "192.0.2.10", "", "y", // Kea
		"3", "192.0.2.30", "missing.pem", "pve-root-ca.pem", "", "", "", // Proxmox VE
		"", "", "", // options
		"") // write
	if err != nil {
		t.Fatalf("%v\n%s", err, m.out)
	}
	if len(m.commands) != 0 || m.admins != 1 {
		t.Errorf("unexpected commands: %v, %d administrators", m.commands, m.admins)
	}
	if c := m.web(); c.Listen != ":8443" || c.Sources[0].URL != "https://192.0.2.10:9443" {
		t.Errorf("unexpected configuration: %+v", c)
	}
	if m.read("/etc/faraman/pve-root-ca.pem") != string(ca.Cert) {
		t.Error("the authority of Proxmox VE was not copied")
	}
	contains(t, m.out.String(), "https://faraman.example.org and sign in", `replace "8443:8443" with "443:8443"`, "docker compose up -d",
		"  config/faraman.json\n", "scp authority/dhcp.faraman root@192.0.2.10:/root/", "only import config/ca.crt", "copy of config and data")
	if _, end, _ := strings.Cut(m.out.String(), "== Summary"); strings.Contains(m.out.String(), "systemctl") || strings.Contains(end, m.Root) {
		t.Errorf("this only makes sense outside a container:\n%s", m.out)
	}

	if err := m.run(""); err == nil || !strings.Contains(err.Error(), "docker compose run --rm console user init") {
		t.Errorf("a configured container must be refused: %v", err)
	}
}
