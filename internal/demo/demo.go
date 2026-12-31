// Package demo runs the interface, four real agents and an imitation of the
// Proxmox VE API on this machine, with made-up services and machines. Nothing is
// read outside the temporary folder it creates.
package demo

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MrThomish/faraman/internal/agent"
	"github.com/MrThomish/faraman/internal/auth"
	"github.com/MrThomish/faraman/internal/collector"
	"github.com/MrThomish/faraman/internal/config"
	"github.com/MrThomish/faraman/internal/module"
	"github.com/MrThomish/faraman/internal/pki"
	"github.com/MrThomish/faraman/internal/webcert"
)

const (
	user     = "demo"
	guest    = "guest"
	password = "faraman-demo"
)

// Situations that can be simulated.
const (
	ok      = "ok"
	down    = "down"
	stopped = "stopped"
	unknown = "unknown"
	refused = "refused"
	writer  = "writer"
	// The agent runs another version, or one that does not say which.
	otherAgent = "other-agent"
	oldAgent   = "old-agent"
)

// Demo is a running demonstration. It implements web.Demo.
type Demo struct {
	Users     *auth.Users
	Collector *collector.Collector
	// Certificate is that of the pages, although the demonstration serves them
	// without HTTPS.
	Certificate *webcert.Store

	hash     string // of the password written on the sign-in page
	messages [][3]string
	dir      string
	sources  []*source
	mu       sync.Mutex // protects the files and the situations
	world    *world
}

type source struct {
	id        string
	all       []string
	situation string
	address   string
	tls       *tls.Config
	handler   http.Handler
	server    *http.Server
}

// Start creates the files, the certificates, the account and the agents, which
// say that they run this version.
func Start(ctx context.Context, version string, leases int) (*Demo, error) {
	dir, err := os.MkdirTemp("", "faraman-demo-")
	if err != nil {
		return nil, err
	}
	d := &Demo{dir: dir, world: newWorld(leases, time.Now())}
	if err := d.start(ctx, version); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

func (d *Demo) start(ctx context.Context, version string) error {
	if err := d.accounts(); err != nil {
		return err
	}
	if err := d.write("kea-dhcp4.conf", d.world.config()); err != nil {
		return err
	}
	if err := d.write("kea-leases4.csv", d.world.leaseFile()); err != nil {
		return err
	}
	if err := d.write("status.log", d.world.status(time.Now())); err != nil {
		return err
	}

	now := time.Now()
	ca, err := pki.NewAuthority(now)
	if err != nil {
		return err
	}
	pool, err := pki.Pool(ca.Cert)
	if err != nil {
		return err
	}
	if err := d.certificate(ca, now); err != nil {
		return err
	}
	start := func(id string, all []string, runners []*module.Runner) error {
		pair, err := pki.NewServer(ca, id, []string{"127.0.0.1"}, now)
		if err != nil {
			return err
		}
		cert, err := tls.X509KeyPair(pair.Cert, pair.Key)
		if err != nil {
			return err
		}
		s := &source{id: id, all: all, situation: ok, address: "127.0.0.1:0", tls: pki.AgentTLS(pool, cert, "faraman-interface")}
		s.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			said := version
			switch _, now := d.Situations(id); now {
			case otherAgent:
				said = "0.0.1"
			case oldAgent:
				said = ""
			}
			agent.Handler(id, said, runners).ServeHTTP(w, r)
		})
		for _, r := range runners {
			r.MinInterval = 0
		}
		d.sources = append(d.sources, s)
		return s.listen()
	}
	// reader starts an agent whose module reads the made-up files.
	reader := func(id string, all []string, kind string, settings map[string]string, others ...*module.Runner) error {
		raw, err := json.Marshal(settings)
		if err != nil {
			return err
		}
		runners, err := config.BuildModules([]config.AgentModule{{ID: id, Type: kind, Settings: raw}})
		if err != nil {
			return err
		}
		return start(id, all, append(runners, others...))
	}
	machines := map[string]*module.Runner{}
	for id := range hosts {
		if machines[id], err = d.linux(ca, now, id); err != nil {
			return err
		}
	}
	if err := reader("dhcp", []string{ok, down, unknown, otherAgent, oldAgent}, "kea-dhcp4", map[string]string{
		"config_file": filepath.Join(d.dir, "kea-dhcp4.conf"), "lease_file": filepath.Join(d.dir, "kea-leases4.csv"),
	}, machines["dhcp"]); err != nil {
		return err
	}
	tunnels, err := d.wireguard()
	if err != nil {
		return err
	}
	if err := reader("vpn", []string{ok, down, stopped, unknown}, "openvpn", map[string]string{
		"status_file": filepath.Join(d.dir, "status.log"),
	}, tunnels, machines["vpn"]); err != nil {
		return err
	}

	pve, err := d.startProxmox(ca, now)
	if err != nil {
		return err
	}

	clock, err := d.chrony()
	if err != nil {
		return err
	}
	if err := start("ntp", []string{ok, down}, []*module.Runner{clock, machines["ntp"]}); err != nil {
		return err
	}
	if err := start("linux", []string{ok, down}, []*module.Runner{machines["linux"]}); err != nil {
		return err
	}

	pair, err := pki.NewClient(ca, "faraman-interface", now)
	if err != nil {
		return err
	}
	cert, err := tls.X509KeyPair(pair.Cert, pair.Key)
	if err != nil {
		return err
	}
	d.Collector = collector.New([]collector.Source{
		{ID: "dhcp", Name: "DHCP-DEMO", URL: "https://" + d.sources[0].address},
		{ID: "vpn", Name: "VPN-DEMO", URL: "https://" + d.sources[1].address},
		{ID: "pve", Name: "PVE-DEMO", Runners: pve},
		{ID: "ntp", Name: "NTP-DEMO", URL: "https://" + d.sources[3].address},
		{ID: "linux", Name: "LINUX-DEMO", URL: "https://" + d.sources[4].address},
	}, pki.ClientTLS(pool, cert), 10*time.Second)
	d.Collector.Start(ctx)
	go d.live(ctx)
	return nil
}

func (s *source) listen() error {
	l, err := net.Listen("tcp", s.address)
	if err != nil {
		return err
	}
	s.address = l.Addr().String() // the same port is used again after a cut
	s.server = agent.Server(s.handler)
	s.server.TLSConfig = s.tls
	// The connections that a client gives up, which are usual, would look like
	// failures to someone who tries Faraman.
	s.server.ErrorLog = log.New(io.Discard, "", 0)
	go func(server *http.Server) { _ = server.ServeTLS(l, "", "") }(s.server)
	return nil
}

// Close stops the agents and removes the files.
func (d *Demo) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, s := range d.sources {
		if s.server != nil {
			_ = s.server.Close()
		}
	}
	_ = os.RemoveAll(d.dir)
}

func (d *Demo) write(name, content string) error {
	return os.WriteFile(filepath.Join(d.dir, name), []byte(content), 0o600)
}

// live makes the made-up services move, as real ones do.
func (d *Demo) live(ctx context.Context) {
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		d.mu.Lock()
		now := time.Now()
		if d.sources[0].situation == ok {
			if f, err := os.OpenFile(filepath.Join(d.dir, "kea-leases4.csv"), os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
				_, _ = f.WriteString(d.world.renew(now))
				_ = f.Close()
			}
		}
		d.world.transfer()
		if d.sources[1].situation == ok {
			_ = d.write("status.log", d.world.status(now))
		}
		d.mu.Unlock()
	}
}

// accounts makes the built-in administrator, and a guest who sees the VPN only.
func (d *Demo) accounts() error {
	keyFile := filepath.Join(d.dir, "users.key")
	if err := auth.CreateKey(keyFile); err != nil {
		return err
	}
	key, err := auth.ReadKey(keyFile)
	if err != nil {
		return err
	}
	d.Users = auth.UsersAt(filepath.Join(d.dir, "users.json"), key)
	d.hash = auth.HashPassword(password)
	if err := d.Users.Install(user, d.hash, auth.NewSecret()); err != nil {
		return err
	}
	return d.Users.Change(func(a *auth.Accounts) error {
		a.Groups = []auth.Group{{ID: "remote", Name: "Remote access", Sources: []string{"vpn"}}}
		a.BuiltIn().Email = user + "@example.org"
		a.Users = append(a.Users, auth.User{Name: guest, Role: auth.RoleUser, Groups: []string{"remote"}, Email: guest + "@example.org",
			Password: d.hash, TOTP: auth.NewSecret()})
		return nil
	})
}

// Accounts implements web.Demo.
func (d *Demo) Accounts() [][3]string {
	all, err := d.Users.Read()
	if err != nil {
		return nil
	}
	var out [][3]string
	for i := range all.Users {
		u := &all.Users[i]
		if !u.Ready() || all.IsBlocked(u) {
			continue
		}
		one := [3]string{u.Name}
		if u.Password == d.hash {
			one[1] = password
		}
		one[2], _ = auth.Code(u.TOTP, time.Now())
		out = append(out, one)
	}
	return out
}

// Send implements web.Mailer. Nothing leaves this machine.
func (d *Demo) Send(_ context.Context, to, subject, text string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.messages = slices.Insert(d.messages, 0, [3]string{to, subject, text})
	d.messages = d.messages[:min(len(d.messages), 3)]
	return nil
}

// Messages implements web.Demo.
func (d *Demo) Messages() [][3]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.messages)
}

// Situations implements web.Demo.
func (d *Demo) Situations(id string) ([]string, string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, s := range d.sources {
		if s.id == id {
			return s.all, s.situation
		}
	}
	return nil, ""
}

// Apply implements web.Demo.
func (d *Demo) Apply(id, situation string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	i := slices.IndexFunc(d.sources, func(s *source) bool { return s.id == id && slices.Contains(s.all, situation) })
	if i < 0 {
		return errors.New("unknown situation")
	}
	s := d.sources[i]
	if s.situation == situation {
		return nil
	}
	if situation == down {
		s.situation = situation
		return s.server.Close()
	}
	if s.situation == down {
		if err := s.listen(); err != nil {
			return err
		}
	}
	s.situation = situation
	if id != "dhcp" && id != "vpn" {
		return nil // they look at the situation by themselves, or have no other
	}
	now := time.Now()
	if id == "dhcp" {
		content := d.world.leaseFile()
		if situation == unknown {
			content = strings.Replace(content, "address,hwaddr", "ip,hardware", 1)
		}
		return d.write("kea-leases4.csv", content)
	}
	switch situation {
	case unknown:
		return d.write("status.log", "OPENVPN STATUS 9\n")
	case stopped:
		return d.write("status.log", d.world.status(now.Add(-12*time.Minute)))
	}
	return d.write("status.log", d.world.status(now))
}

// --- made-up services --------------------------------------------------------

type device struct {
	ip, mac, name string
	subnet        int
	life          int64
	expire        int64
	state         int
}

type vpnClient struct {
	name, real, virtual string
	since               int64
	received, sent      uint64
}

type world struct {
	random  *rand.Rand
	devices []device
	clients []vpnClient
	booted  int64
	night   int64 // when the backups of last night started
}

func newWorld(leases int, now time.Time) *world {
	w := &world{random: rand.New(rand.NewPCG(1748, 1881))} // #nosec G404 -- made-up data
	add := func(subnet, host int, name string, life int64) *device {
		n := len(w.devices)
		w.devices = append(w.devices, device{
			ip: fmt.Sprintf("198.18.%d.%d", subnet, host), name: name, subnet: subnet, life: life,
			mac:    fmt.Sprintf("02:00:5e:%02x:%02x:%02x", n>>16&255, n>>8&255, n&255),
			expire: now.Unix() + life/2 + w.random.Int64N(life/2),
		})
		return &w.devices[n]
	}
	for i, name := range []string{"laptop-alice", "laptop-bob", "phone-alice", "phone-bob", "tablet-kitchen",
		"tv-living-room", "console", "speaker-bedroom", "e-reader", "watch-alice", "", "desktop-office"} {
		add(10, 100+i, name, 86400)
	}
	add(10, 20, "printer", 86400)
	add(10, 21, "nas", 86400)
	for i, name := range []string{"thermostat", "camera-door", "plug-01", "plug-02", "bulb-hall", "bulb-office", "vacuum", "weather-station"} {
		add(30, 50+i, name, 43200)
	}
	w.devices[7].expire = now.Unix() - 5400                                      // expired
	add(30, 58, "", 86400).state = 1                                             // address conflict
	w.devices[len(w.devices)-1].mac = ""                                         //
	w.devices[1].name, w.devices[2].life = "laptop-bob.home.example", 0xffffffff // never expires
	w.devices[2].expire = now.Unix() - 3600 + 0xffffffff
	for i := 0; len(w.devices) < leases; i++ {
		// Guests fill a /22, so that large tables can be tried out.
		d := add(40+i/250, 2+i%250, fmt.Sprintf("guest-%03d", i+1), 3600)
		d.subnet = 40
	}
	h := now.Unix()
	w.booted, w.night = h-1_987_000, h-10*3600
	w.clients = []vpnClient{
		{"laptop-alice", "203.0.113.24:51820", "198.18.200.2", h - 7260, 48_300_211, 512_003_120},
		{"phone-bob", "198.51.100.77:40112", "198.18.200.3", h - 540, 1_204_551, 9_882_004},
		{"tablet-kitchen", "203.0.113.180:61022", "198.18.200.4", h - 266_400, 890_114_332, 3_812_774_905},
		{"UNDEF", "198.51.100.9:33711", "", h - 6, 3_120, 2_870},
	}
	return w
}

func (d *device) line() string {
	return fmt.Sprintf("%s,%s,,%d,%d,%d,0,0,%s,%d,,0\n", d.ip, d.mac, d.life, d.expire, d.subnet, d.name, d.state)
}

func (w *world) leaseFile() string {
	var b strings.Builder
	b.WriteString("address,hwaddr,client_id,valid_lifetime,expire,subnet_id,fqdn_fwd,fqdn_rev,hostname,state,user_context,pool_id\n")
	for i := range w.devices {
		b.WriteString(w.devices[i].line())
	}
	return b.String()
}

func (w *world) renew(now time.Time) string {
	for range 100 {
		d := &w.devices[w.random.IntN(len(w.devices))]
		if d.state == 0 && d.life != 0xffffffff && d.expire > now.Unix() {
			d.expire = now.Unix() + d.life
			return d.line()
		}
	}
	return ""
}

func (w *world) transfer() {
	for i := range w.clients {
		if c := &w.clients[i]; c.virtual != "" {
			c.received += uint64(w.random.Int64N(200_000)) // #nosec G115 -- not negative
			c.sent += uint64(w.random.Int64N(2_000_000))   // #nosec G115 -- not negative
		}
	}
}

func (w *world) status(written time.Time) string {
	const layout = "2006-01-02 15:04:05"
	var b strings.Builder
	b.WriteString("TITLE,OpenVPN 2.6.14 x86_64-pc-linux-gnu [SSL (OpenSSL)] [LZO] [LZ4] [EPOLL] [PKCS11] [MH/PKTINFO] [AEAD] [DCO]\n")
	fmt.Fprintf(&b, "TIME,%s,%d\n", written.Format(layout), written.Unix())
	b.WriteString("HEADER,CLIENT_LIST,Common Name,Real Address,Virtual Address,Virtual IPv6 Address,Bytes Received,Bytes Sent,Connected Since,Connected Since (time_t),Username,Client ID,Peer ID,Data Channel Cipher\n")
	for i, c := range w.clients {
		if c.name == "UNDEF" {
			c.since = written.Unix() - 6
		}
		if c.since > written.Unix() {
			continue // it came after the file was last written
		}
		fmt.Fprintf(&b, "CLIENT_LIST,%s,%s,%s,,%d,%d,%s,%d,UNDEF,%d,%d,AES-256-GCM\n",
			c.name, c.real, c.virtual, c.received, c.sent, time.Unix(c.since, 0).Format(layout), c.since, i, i)
	}
	b.WriteString("HEADER,ROUTING_TABLE,Virtual Address,Common Name,Real Address,Last Ref,Last Ref (time_t)\nGLOBAL_STATS,Max bcast/mcast queue length,0\nGLOBAL_STATS,dco_enabled,0\nEND\n")
	return b.String()
}

func (w *world) config() string {
	return `{
  // Made-up network of the Faraman demonstration.
  "Dhcp4": {
    "lease-database": { "type": "memfile", "name": "kea-leases4.csv" },
    "valid-lifetime": 86400,
    "option-data": [
      { "name": "domain-name-servers", "data": "198.18.10.53" },
      { "name": "ntp-servers", "data": "198.18.10.123" },
      { "name": "domain-name", "data": "home.example" }
    ],
    "subnet4": [
      {
        "id": 10, "subnet": "198.18.10.0/24",
        "pools": [ { "pool": "198.18.10.100 - 198.18.10.199" } ],
        "option-data": [ { "name": "routers", "data": "198.18.10.1" } ],
        "reservations": [
          { "hw-address": "02:00:5e:00:00:0c", "ip-address": "198.18.10.20", "hostname": "printer" },
          { "hw-address": "02:00:5e:00:00:0d", "ip-address": "198.18.10.21", "hostname": "nas" },
          { "hw-address": "02:00:5e:00:ff:01", "ip-address": "198.18.10.22", "hostname": "scanner" }
        ]
      },
      {
        "id": 30, "subnet": "198.18.30.0/24", "valid-lifetime": 43200,
        "pools": [ { "pool": "198.18.30.50 - 198.18.30.59" } ],
        "option-data": [ { "name": "routers", "data": "198.18.30.1" } ]
      },
      {
        "id": 40, "subnet": "198.18.40.0/22", "valid-lifetime": 3600,
        "pools": [ { "pool": "198.18.40.2 - 198.18.43.254" } ],
        "option-data": [
          { "name": "routers", "data": "198.18.40.1" },
          { "name": "domain-name-servers", "data": "198.18.40.1" }
        ]
      }
    ]
  }
}
`
}
