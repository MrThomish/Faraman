package proxmox

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/MrThomish/faraman/internal/collector"
	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/module"
)

const token = "faraman@pve!test=01234567-89ab-4cde-8f01-23456789abcd"

// everywhere is what a token with the role PVEAuditor on / holds: Proxmox VE
// also lists its main paths, with the rights that they get from there.
const everywhere = `{"/":{"VM.Audit":1,"Sys.Audit":1,"Datastore.Audit":1,"Pool.Audit":1,"VM.GuestAgent.Audit":1},
	"/access":{"Sys.Audit":1},"/nodes":{"Sys.Audit":1},"/storage":{"Datastore.Audit":"1"},"/vms":{"VM.Audit":1,"VM.GuestAgent.Audit":1}}`

// server answers like the API, from a list of paths. A number instead of a
// text is an error.
type server struct {
	*testing.T
	*httptest.Server
	mu      sync.Mutex
	answers map[string]any
	valid   string // the token that is accepted
	seen    []string
	dir     string
}

type (
	silence struct{} // no answer, as when a host is off
	cut     struct{} // the connection is closed instead of an answer
)

func start(t *testing.T) *server {
	t.Helper()
	resources, err := os.ReadFile("testdata/resources-9.json")
	if err != nil {
		t.Fatal(err)
	}
	s := &server{T: t, dir: t.TempDir(), valid: token, answers: map[string]any{
		"/version":            `{"data":{"version":"9.2.2","release":"9.2","repoid":"0123456789abcdef"}}`,
		"/access/permissions": `{"data":` + everywhere + `}`,
		"/cluster/resources":  string(resources),
		"/nodes/node-a/qemu/100/config": `{"data":{"onboot":1,"name":"web","cipassword":"**********","description":"private note",
			"net1":"bridge=vmbr1,link_down=on,e1000=02:00:5E:10:00:02,trunks=10;20-30","net0":"virtio=02:00:5E:10:00:01,bridge=vmbr0,firewall=1,tag=20","digest":"x"}}`,
		"/nodes/node-a/lxc/1000/config": `{"data":{"onboot":"0","hostname":"wiki","net0":"name=eth0,bridge=vmbr0,hwaddr=02:00:5E:10:00:03,ip=192.0.2.30/24,ip6=auto,type=veth"}}`,
		"/nodes/node-b/qemu/101/config": `{"data":{"template":1,"net0":"virtio=02:00:5E:10:00:04,bridge=vmbr0"}}`,
		"/nodes/node-b/qemu/102/config": 595,
		"/nodes/node-a/tasks":           `{"data":[]}`,
		"/nodes/node-b/tasks":           `{"data":[]}`,
	}}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.seen = append(s.seen, r.Method+" "+r.URL.RequestURI())
		answer, valid := s.answers[strings.TrimPrefix(r.URL.Path, "/api2/json")], s.valid
		s.mu.Unlock()
		if r.Header.Get("Authorization") != "PVEAPIToken="+valid {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch a := answer.(type) {
		case string:
			_, _ = w.Write([]byte(a))
		case int:
			w.WriteHeader(a)
		case silence:
			<-r.Context().Done()
			panic(http.ErrAbortHandler) // returning would send an empty answer
		case cut:
			panic(http.ErrAbortHandler)
		default:
			w.WriteHeader(http.StatusNotImplemented)
		}
	}))
	s.Config.ErrorLog = nil
	t.Cleanup(s.Close)
	s.write("ca.crt", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw})))
	s.write("token", token+"\n")
	return s
}

func (s *server) write(name, content string) {
	s.Helper()
	if err := os.WriteFile(filepath.Join(s.dir, name), []byte(content), 0o600); err != nil {
		s.Fatal(err)
	}
}

func (s *server) read() contract.Document {
	s.Helper()
	return s.readAt(s.URL)
}

func (s *server) module(url string) module.Module {
	s.Helper()
	raw, _ := json.Marshal(settings{URL: url, CAFile: filepath.Join(s.dir, "ca.crt"), TokenFile: filepath.Join(s.dir, "token")})
	m, err := New(raw)
	if err != nil {
		s.Fatal(err)
	}
	return m
}

func (s *server) readAt(url string) contract.Document {
	s.Helper()
	d := s.module(url).Read(s.Context())
	d.Contract, d.ID = contract.Version, "pve"
	if err := d.Validate(); err != nil {
		s.Fatalf("invalid document: %v", err)
	}
	if out, _ := json.Marshal(d); strings.Contains(string(out), "01234567") || strings.Contains(string(out), "private note") {
		s.Error("the document holds something that is not displayed")
	}
	return d
}

func (s *server) expect(d contract.Document, status contract.Status, words string) {
	s.Helper()
	all := fmt.Sprint(d.Messages)
	if d.Status != status || !strings.Contains(all, words) {
		s.Errorf("%s %s, want %s with %q", d.Status, all, status, words)
	}
	for _, m := range d.Messages {
		if m["fr"] == "" {
			s.Errorf("not translated: %s", m["en"])
		}
	}
}

// table returns the rows of a view as "column=cell" lists without empty cells.
func table(t *testing.T, d contract.Document, id string) []string {
	t.Helper()
	i := slices.IndexFunc(d.Views, func(v contract.View) bool { return v.ID == id })
	if i < 0 {
		t.Fatalf("no view %s", id)
	}
	var out []string
	for _, row := range d.Views[i].Rows {
		var cells []string
		for j, c := range row {
			if c != "" {
				cells = append(cells, d.Views[i].Columns[j].ID+"="+c)
			}
		}
		out = append(out, strings.Join(cells, " "))
	}
	return out
}

func same(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestViews(t *testing.T) {
	s := start(t)
	d := s.read()
	s.expect(d, contract.StatusPartial, "network cards are missing: db.")
	if d.Service.Version != "9.2.2" {
		t.Errorf("version %q", d.Service.Version)
	}
	same(t, table(t, d, "guests"), []string{
		"name=web vmid=100 state=running node=node-a cpu=25 cpus=4 memory=100 memory-size=4294967296 disk-size=34359738368 uptime=86400 on-boot=yes kind=qemu task=backup tags=prod, web",
		"name=base vmid=101 state=template node=node-b cpus=2 memory-size=2147483648 disk-size=10737418240 kind=qemu task=none",
		"name=db vmid=102 state=error node=node-b cpu=0 cpus=2 memory=50 memory-size=2147483648 uptime=60 kind=qemu task=other",
		"name=wiki vmid=1000 state=stopped node=node-a cpus=1 memory-size=536870912 disk-size=8589934592 on-boot=no kind=lxc task=none",
	})
	same(t, table(t, d, "nodes"), []string{
		"name=node-a state=online cpu=13 cpus=8 memory=50 memory-size=34359738368 disk=20 disk-size=107374182400 uptime=1000000",
		"name=node-b state=online cpu=50 cpus=8 memory=25 memory-size=34359738368 disk=10 disk-size=107374182400 uptime=500000",
	})
	same(t, table(t, d, "storage"), []string{
		"name=backup state=unknown node=node-a type=nfs shared=yes content=backup",
		"name=local state=available node=node-a type=dir used=20 used-size=21474836480 size=107374182400 shared=no content=iso, vztmpl",
	})
	same(t, table(t, d, "network"), []string{
		"machine=web card=net0 mac=02:00:5e:10:00:01 bridge=vmbr0 vlan=20 link=up firewall=yes",
		"machine=web card=net1 mac=02:00:5e:10:00:02 bridge=vmbr1 vlan=none trunks=10, 20-30 link=down firewall=no",
		"machine=base card=net0 mac=02:00:5e:10:00:04 bridge=vmbr0 vlan=none link=up firewall=no",
		"machine=wiki card=net0 mac=02:00:5e:10:00:03 ip=192.0.2.30 bridge=vmbr0 vlan=none link=up firewall=no",
	})
	// The cards tie each machine to its lease, also in the table of the backups,
	// which leaves the template out.
	cards := func(id string) (out []string) {
		for _, v := range d.Views {
			for i := range v.Rows {
				if v.ID == id {
					out = append(out, v.Rows[i][0]+" "+strings.Join(v.Device.MACs[i], " "))
				}
			}
		}
		return out
	}
	same(t, cards("guests"), []string{"web 02:00:5e:10:00:01 02:00:5e:10:00:02", "base 02:00:5e:10:00:04", "db ", "wiki 02:00:5e:10:00:03"})
	same(t, cards("backups"), []string{"web 02:00:5e:10:00:01 02:00:5e:10:00:02", "db ", "wiki 02:00:5e:10:00:03"})
	s.answers["/nodes/node-b/qemu/102/config"] = `{"data":{}}`
	if d := s.read(); d.Status != contract.StatusOK || len(d.Messages) > 0 {
		t.Errorf("%s %v", d.Status, d.Messages)
	}
}

// Containers, as Proxmox VE describes them in "vmstatus" of PVE::LXC and in the
// network format of PVE::LXC::Config. Here on a single host.
func TestContainers(t *testing.T) {
	s := start(t)
	s.answers["/cluster/resources"] = `{"data":[
		{"id":"lxc/200","type":"lxc","vmid":200,"node":"node-a","name":"proxy","status":"running","template":0,"uptime":3600,"cpu":0.05,"maxcpu":2,
			"mem":134217728,"memhost":0,"maxmem":536870912,"disk":1073741824,"maxdisk":8589934592,"lock":"snapshot"},
		{"id":"lxc/201","type":"lxc","vmid":201,"node":"node-a","name":"files","status":"running","template":0,"uptime":60,"cpu":0,"maxcpu":1,
			"mem":0,"memhost":0,"maxmem":536870912,"disk":0,"maxdisk":4294967296,"hastate":"started"},
		{"id":"lxc/202","type":"lxc","vmid":202,"node":"node-a","name":"CT202","status":"stopped","template":0,"uptime":0,"cpu":0,"maxcpu":1,
			"mem":0,"memhost":0,"maxmem":536870912,"disk":0,"maxdisk":4294967296,"hastate":"ignored"},
		{"id":"lxc/203","type":"lxc","vmid":203,"node":"node-a","name":"model","status":"stopped","template":1,"uptime":0,"cpu":0,"maxcpu":1,
			"mem":0,"memhost":0,"maxmem":536870912,"disk":0,"maxdisk":4294967296},
		{"id":"node/node-a","type":"node","node":"node-a","status":"online","level":"","uptime":9000,"cpu":0.1,"maxcpu":4,"mem":1,"maxmem":2,"disk":1,"maxdisk":4}]}`
	for id, config := range map[string]string{
		"200": `{"hostname":"proxy","onboot":1,"unprivileged":1,"features":"nesting=1","rootfs":"local-lvm:vm-200-disk-0,size=8G","lxc":[["lxc.cap.drop",""]],
			"net0":"name=eth0,bridge=vmbr0,firewall=1,gw=192.0.2.1,hwaddr=02:00:5E:10:01:00,ip=192.0.2.40/24,ip6=2001:db8::40/64,tag=30,type=veth",
			"net1":"name=eth1,bridge=vmbr1,hwaddr=02:00:5E:10:01:01,ip=dhcp,ip6=dhcp,link_down=1,type=veth"}`,
		"201": `{"hostname":"files","net0":"name=eth0,bridge=vmbr0,host-managed=1,hwaddr=02:00:5E:10:01:02,ip=manual,ip6=2001:db8::41/64,trunks=10;20,type=veth"}`,
		"202": `{"arch":"amd64"}`, // no network card
		"203": `{"hostname":"model","template":1,"onboot":0,"net0":"name=eth0,bridge=vmbr0,hwaddr=02:00:5E:10:01:03,type=veth"}`,
	} {
		s.answers["/nodes/node-a/lxc/"+id+"/config"] = `{"data":` + config + `}`
	}
	d := s.read()
	s.expect(d, contract.StatusOK, "")
	same(t, table(t, d, "guests"), []string{
		"name=proxy vmid=200 state=running cpu=5 cpus=2 memory=25 memory-size=536870912 disk-size=8589934592 uptime=3600 on-boot=yes kind=lxc task=snapshot",
		"name=files vmid=201 state=running cpu=0 cpus=1 memory=0 memory-size=536870912 disk-size=4294967296 uptime=60 on-boot=ha kind=lxc task=none",
		"name=CT202 vmid=202 state=stopped cpus=1 memory-size=536870912 disk-size=4294967296 on-boot=no kind=lxc task=none",
		"name=model vmid=203 state=template cpus=1 memory-size=536870912 disk-size=4294967296 kind=lxc task=none",
	})
	same(t, table(t, d, "network"), []string{
		"machine=proxy card=net0 mac=02:00:5e:10:01:00 ip=192.0.2.40 bridge=vmbr0 vlan=30 link=up firewall=yes",
		"machine=proxy card=net1 mac=02:00:5e:10:01:01 bridge=vmbr1 vlan=none link=down firewall=no",
		"machine=files card=net0 mac=02:00:5e:10:01:02 bridge=vmbr0 vlan=none trunks=10, 20 link=up firewall=no",
		"machine=model card=net0 mac=02:00:5e:10:01:03 bridge=vmbr0 vlan=none link=up firewall=no",
	})
}

// When a host of a cluster goes down, Proxmox VE says so at once, but repeats
// the last measures of its machines and storage for 5 minutes. It also waits
// for this host when asked for the settings of its machines.
func TestHostOfAClusterOffline(t *testing.T) {
	s := start(t)
	resources := s.answers["/cluster/resources"].(string)
	resources = strings.Replace(resources, `"node":"node-b","status":"online"`, `"node":"node-b","status":"offline"`, 1)
	more := `{"type":"storage","storage":"local","node":"node-b","plugintype":"dir","status":"available","shared":0,"content":"iso","disk":1073741824,"maxdisk":2147483648},`
	// Enough machines, asked for first, to keep every connection waiting.
	for id := 1; id <= 2*parallel; id++ {
		more += fmt.Sprintf(`{"type":"qemu","vmid":%d,"node":"node-b","name":"m%d","status":"running","cpu":0.5,"maxcpu":1,"mem":1,"maxmem":2,"uptime":10},`, id, id)
		s.answers[fmt.Sprintf("/nodes/node-b/qemu/%d/config", id)] = silence{}
	}
	s.answers["/nodes/node-b/qemu/101/config"] = silence{}
	s.answers["/nodes/node-b/qemu/102/config"] = silence{}
	s.answers["/cluster/resources"] = strings.Replace(resources, "[", "["+more, 1)

	d := s.read()
	s.expect(d, contract.StatusPartial, "these hosts as offline: node-b.")
	if len(d.Messages) != 1 {
		t.Errorf("messages %v", d.Messages)
	}
	for _, r := range s.seen {
		if strings.Contains(r, "node-b") {
			t.Errorf("asked an offline host: %s", r)
		}
	}
	guests := table(t, d, "guests")
	same(t, guests[2*parallel-1:], []string{
		"name=m8 vmid=8 state=unknown node=node-b cpus=1 memory-size=2 kind=qemu task=none",
		"name=web vmid=100 state=running node=node-a cpu=25 cpus=4 memory=100 memory-size=4294967296 disk-size=34359738368 uptime=86400 on-boot=yes kind=qemu task=backup tags=prod, web",
		"name=base vmid=101 state=unknown node=node-b cpus=2 memory-size=2147483648 disk-size=10737418240 kind=qemu task=none",
		"name=db vmid=102 state=unknown node=node-b cpus=2 memory-size=2147483648 kind=qemu task=other",
		"name=wiki vmid=1000 state=stopped node=node-a cpus=1 memory-size=536870912 disk-size=8589934592 on-boot=no kind=lxc task=none",
	})
	if nodes := table(t, d, "nodes"); !strings.HasPrefix(nodes[1], "name=node-b state=offline cpus=8 ") || strings.Contains(nodes[1], "uptime") {
		t.Errorf("nodes %v", nodes)
	}
	same(t, table(t, d, "storage"), []string{
		"name=backup state=unknown node=node-a type=nfs shared=yes content=backup",
		"name=local state=available node=node-a type=dir used=20 used-size=21474836480 size=107374182400 shared=no content=iso, vztmpl",
		"name=local state=unknown node=node-b type=dir size=2147483648 shared=no content=iso",
	})
	// The cards of the other host are all there.
	if cards := table(t, d, "network"); len(cards) != 3 || !strings.HasPrefix(cards[2], "machine=wiki") {
		t.Errorf("cards %v", cards)
	}
}

// What changed in the answers between the minor versions, from the history of
// PVE/API2/Cluster.pm. The tables must not depend on it.
func TestMinorVersions(t *testing.T) {
	s := start(t)
	base, _ := json.Marshal(s.read().Views)
	resources := s.answers["/cluster/resources"].(string)
	zone := `{"id":"network/node-a/zone/localnetwork","type":"network","network-type":"zone","network":"localnetwork","node":"node-a","status":"ok"}`
	if !strings.Contains(resources, zone) {
		t.Fatal("the answer holds no network zone")
	}
	fabric := zone + `,{"id":"network/node-a/fabric/f1","type":"network","network-type":"fabric","network":"f1","protocol":"openfabric","node":"node-a","status":"ok"}`
	identity := strings.NewReplacer(zone, fabric, `"type":"qemu",`, `"type":"qemu","uid":"0123456789abcdef","rtime":1700000000,`,
		`"type":"node",`, `"type":"node","host-arch":"aarch64",`)
	for version, answer := range map[string]string{
		"9.0.3":  strings.Replace(resources, zone, `{"id":"sdn/node-a/localnetwork","sdn":"localnetwork","node":"node-a","type":"sdn","status":"ok"}`, 1),
		"9.1.9":  strings.Replace(resources, zone, fabric, 1),
		"9.2.41": identity.Replace(resources),
		"9.3.1":  identity.Replace(resources),
	} {
		s.answers["/version"] = `{"data":{"version":"` + version + `","release":"9","repoid":"0123456789abcdef"}}`
		s.answers["/cluster/resources"] = answer
		d := s.read()
		s.expect(d, contract.StatusPartial, "network cards are missing: db.")
		if got, _ := json.Marshal(d.Views); string(got) != string(base) || d.Service.Version != version {
			t.Errorf("%s: version %q, other tables:\n%s", version, d.Service.Version, got)
		}
	}
}

// Whatever happens, the module never sends anything but these requests.
func TestOnlyReads(t *testing.T) {
	s := start(t)
	s.read()
	for _, r := range s.seen {
		path, ok := strings.CutPrefix(r, "GET /api2/json")
		if !ok || path != "/version" && path != "/access/permissions" && path != "/cluster/resources" && !strings.HasSuffix(path, "/config?current=1") &&
			!strings.HasSuffix(path, "/tasks?typefilter=vzdump&limit=2000") {
			t.Errorf("unexpected request: %s", r)
		}
	}
	if len(s.seen) != 9 {
		t.Errorf("%d requests", len(s.seen))
	}
}

func TestRights(t *testing.T) {
	s := start(t)
	for rights, want := range map[string]struct {
		status contract.Status
		words  string
	}{
		`{"/":{"VM.Audit":1,"VM.PowerMgmt":1,"Sys.Audit":1,"Datastore.Audit":1}}`: {contract.StatusUnavailable, "refuses to use it"},
		`{"/":{"VM.Audit":1,"Sys.Audit":1},"/vms/100":{"VM.Config.Disk":0}}`:      {contract.StatusUnavailable, "refuses to use it"},
		`{}`:                      {contract.StatusUnavailable, "has no right"},
		everywhere:                {contract.StatusPartial, "db"}, // one guest cannot be read, see start
		`{"/vms":{"VM.Audit":1}}`: {contract.StatusPartial, "Missing: Datastore.Audit (/storage), Sys.Audit (/nodes)."},
		// Proxmox VE then leaves out the other guests without saying so.
		`{"/nodes":{"Sys.Audit":1},"/storage":{"Datastore.Audit":1},"/vms/100":{"VM.Audit":1}}`: {contract.StatusPartial, "Missing: VM.Audit (/vms)."},
		// A role given lower replaces the one that comes from above.
		`{"/":{"VM.Audit":1},"/nodes":{"Sys.Audit":1},"/storage":{"Datastore.Audit":1},"/storage/backup":{},"/vms":{"VM.Audit":1},"/vms/100":{"VM.Audit":0},"/vms/101":{"VM.GuestAgent.Audit":1}}`: {
			contract.StatusPartial, "Missing: Datastore.Audit (/storage/backup), VM.Audit (/vms/101)."},
		// A right that stops at its path does not cover what is below.
		`{"/":{"VM.Audit":0},"/nodes":{"Sys.Audit":1},"/storage":{"Datastore.Audit":1},"/vms":{"VM.Audit":0}}`: {contract.StatusPartial, "Missing: VM.Audit (/vms)."},
	} {
		s.answers["/access/permissions"] = `{"data":` + rights + `}`
		s.seen = nil
		d := s.read()
		s.expect(d, want.status, want.words)
		if words := d.Messages[0]["en"]; rights == everywhere && strings.Contains(words, "token") {
			t.Errorf("a token that sees everything: %s", words)
		}
		if want.status == contract.StatusUnavailable && len(s.seen) != 2 {
			t.Errorf("%s: went on after the refusal: %v", rights, s.seen)
		}
	}
}

func TestFailuresAreExplained(t *testing.T) {
	for path, cases := range map[string]map[string]struct {
		answer any
		status contract.Status
		words  string
	}{
		"/version": {
			"older version": {`{"data":{"version":"8.4.1"}}`, contract.StatusUnsupported, "knows version 9"},
			"newer version": {`{"data":{"version":"10.0.1"}}`, contract.StatusUnsupported, "knows version 9"},
			"no version":    {`{"data":{}}`, contract.StatusUnsupported, "knows version 9"},
			"other service": {`<html>`, contract.StatusUnsupported, "does not recognise"},
			"null":          {`{"data":null}`, contract.StatusUnsupported, "does not recognise"},
			"broken server": {500, contract.StatusUnavailable, "error 500"},
			"redirection":   {302, contract.StatusUnavailable, "error 302"},
			"too large":     {`{"data":{"version":"9.2.2"}}` + strings.Repeat(" ", small), contract.StatusUnsupported, "too large"},
		},
		"/access/permissions": {"other layout": {`{"data":["VM.Audit"]}`, contract.StatusUnsupported, "does not recognise"}},
		"/cluster/resources": {
			"cut":          {`{"data":[{"type":"node"`, contract.StatusUnsupported, "does not recognise"},
			"other layout": {`{"data":{"nodes":[]}}`, contract.StatusUnsupported, "does not recognise"},
			"incomplete":   {`{"data":[{"type":"qemu"},{"type":"storage"},{"type":"node"}]}`, contract.StatusPartial, "3 unreadable"},
			"one missing":  {`{"data":[{"type":"qemu"}]}`, contract.StatusPartial, "One unreadable item was"},
			"no measure":   {`{"data":[{"type":"node","node":"a","status":"unknown"}]}`, contract.StatusPartial, "pvestatd"},
			"too large":    {`{"data":[]}` + strings.Repeat(" ", maxAnswer), contract.StatusUnsupported, "too large"},
			"too many":     {`{"data":[` + strings.Repeat("{},", maxObjects) + `{}]}`, contract.StatusUnsupported, "too large"},
			"empty lists":  {`{"data":[` + strings.Repeat("[],", maxValues) + `[]]}`, contract.StatusUnsupported, "too large"},
			"forbidden":    {403, contract.StatusUnavailable, "not allowed"},
			"revoked":      {401, contract.StatusUnavailable, "refuses the token"},
			"cut short":    {cut{}, contract.StatusUnavailable, "cannot be reached"},
		},
		// Only the table of network cards depends on it.
		"/nodes/node-a/qemu/100/config": {
			"revoked":      {401, contract.StatusPartial, "missing: db, web."},
			"too large":    {`{"data":{}}` + strings.Repeat(" ", small), contract.StatusPartial, "missing: db, web."},
			"moved away":   {500, contract.StatusPartial, "missing: db, web."},
			"other layout": {`{"data":[]}`, contract.StatusPartial, "missing: db, web."},
			"cut short":    {cut{}, contract.StatusPartial, "missing: db, web."},
		},
	} {
		for name, c := range cases {
			t.Run(path[1:]+" "+name, func(t *testing.T) {
				s := start(t)
				s.answers[path] = c.answer
				s.expect(s.read(), c.status, c.words)
			})
		}
	}
}

// Thousands of answers, each of an allowed size, cannot fill the memory together.
func TestAllTheAnswersOfAReading(t *testing.T) {
	s := start(t)
	v, err := s.module(s.URL).(*reader).client.open()
	if err != nil {
		t.Fatal(err)
	}
	var into any
	if err := v.get(t.Context(), "/version", small, &into); err != nil {
		t.Fatal(err)
	}
	v.read.Store(maxReading)
	if err := v.get(t.Context(), "/version", small, &into); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("after %d MiB: %v", maxReading>>20, err)
	}
}

func TestLinkAndToken(t *testing.T) {
	s := start(t)
	s.expect(s.readAt("https://127.0.0.1:1"), contract.StatusUnavailable, "pveproxy")
	// The certificate of the test server is valid for example.com and 127.0.0.1.
	s.expect(s.readAt(strings.Replace(s.URL, "127.0.0.1", "localhost", 1)), contract.StatusUnavailable, "not valid for the address")

	s.write("token", "faraman@pve!test=aaaaaaaa-89ab-4cde-8f01-23456789abcd")
	s.expect(s.read(), contract.StatusUnavailable, "refuses the token")
	s.write("token", "root@pam:password")
	s.expect(s.read(), contract.StatusUnavailable, "USER@REALM!NAME=SECRET")
	s.write("token", token)

	other, err := os.ReadFile("testdata/other-ca.crt")
	if err != nil {
		t.Fatal(err)
	}
	right, _ := os.ReadFile(filepath.Join(s.dir, "ca.crt"))
	s.write("ca.crt", string(other))
	s.seen = nil
	s.expect(s.read(), contract.StatusUnavailable, "not trusted")
	if len(s.seen) > 0 {
		t.Error("the token was sent to a server that is not trusted")
	}
	s.write("ca.crt", "nothing")
	s.expect(s.read(), contract.StatusUnavailable, "holds no certificate")
	s.write("ca.crt", string(right))

	if runtime.GOOS != "windows" {
		if err := os.Chmod(filepath.Join(s.dir, "token"), 0o644); err != nil { // #nosec G302 -- what is tested
			t.Fatal(err)
		}
		s.expect(s.read(), contract.StatusUnavailable, "chmod 640")
	}
	if err := os.Remove(filepath.Join(s.dir, "token")); err != nil {
		t.Fatal(err)
	}
	s.expect(s.read(), contract.StatusUnavailable, "does not exist")
}

// A server that stops answering gives its own message within the time that the
// runner allows.
func TestSlowServer(t *testing.T) {
	s := start(t)
	release := make(chan struct{})
	slow := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	slow.TLS = s.TLS.Clone()
	slow.StartTLS()
	defer slow.Close()
	defer close(release)
	begin := time.Now()
	s.expect(s.readAt(slow.URL), contract.StatusUnavailable, "in time")
	if d := time.Since(begin); d > longest+time.Second/2 {
		t.Errorf("took %s", d)
	}
}

// The interface reads for months with the same module. Its last tables stay,
// marked as old, and everything comes back by itself after the repair.
func TestFailuresWhileRunning(t *testing.T) {
	s := start(t)
	s.answers["/nodes/node-b/qemu/102/config"] = `{"data":{}}`
	c := collector.New([]collector.Source{{ID: "pve", Runners: []*module.Runner{
		{ID: "pve", Type: "proxmox", Module: s.module(s.URL), Timeout: longest + time.Second},
	}}}, nil, time.Hour)
	read := func() collector.Document {
		c.ReadAll(t.Context())
		return c.States()[0].Documents[0]
	}
	healthy := func(when string) {
		t.Helper()
		if d := read(); d.Status != contract.StatusOK || d.Kept || len(d.Views) != 5 {
			t.Fatalf("%s: %s %v, kept %t", when, d.Status, d.Messages, d.Kept)
		}
	}
	old := func(words string) {
		t.Helper()
		d := read()
		s.expect(d.Document, contract.StatusUnavailable, words)
		if !d.Kept || len(d.Views) != 5 || len(table(t, d.Document, "guests")) != 4 {
			t.Errorf("%s: the last tables are not kept", words)
		}
	}
	change := func(f func()) {
		s.mu.Lock()
		defer s.mu.Unlock()
		f()
	}
	healthy("start")

	// Wrong, expired and deleted tokens get the same answer from Proxmox VE:
	// see verify_token in PVE::AccessControl.
	change(func() { s.valid = "faraman@pve!test=aaaaaaaa-89ab-4cde-8f01-23456789abcd" })
	old("refuses the token")
	old("refuses the token")
	s.write("token", s.valid+"\n")
	healthy("another token in the file")

	version := s.answers["/version"]
	change(func() { s.answers["/version"] = cut{} })
	old("cannot be reached")
	change(func() { s.answers["/version"] = silence{} })
	old("in time")
	change(func() { s.answers["/version"] = version })
	healthy("the host is back")
}

// Failures of the network that a test cannot cause for real.
func TestNetworkFailuresAreExplained(t *testing.T) {
	dial := func(err error) error { return &net.OpError{Op: "dial", Net: "tcp", Err: err} }
	for name, c := range map[string]struct {
		err   error
		words string
	}{
		"no route":       {dial(syscall.EHOSTUNREACH), "cannot be reached"},
		"no network":     {dial(syscall.ENETUNREACH), "cannot be reached"},
		"unknown name":   {dial(&net.DNSError{Err: "no such host", Name: "pve.example.org", IsNotFound: true}), "cannot be reached"},
		"silent name":    {dial(&net.DNSError{Err: "timeout", Name: "pve.example.org", IsTimeout: true}), "in time"},
		"silent machine": {dial(context.DeadlineExceeded), "in time"},
		"refused":        {dial(errors.New("connection refused")), "pveproxy"},
	} {
		if text := explain(fmt.Errorf("Get: %w", c.err)).Error(); !strings.Contains(text, c.words) {
			t.Errorf("%s: %s", name, text)
		}
	}
}

func TestSettings(t *testing.T) {
	for raw, want := range map[string]string{
		`{"url":"https://192.0.2.1:8006","token_file":"t"}`:                 "",
		`{"url":"https://192.0.2.1:8006/","token_file":"t","ca_file":"c"}`:  "",
		`{"url":"http://192.0.2.1:8006","token_file":"t"}`:                  "url",
		`{"url":"https://192.0.2.1:8006/api2","token_file":"t"}`:            "url",
		`{"url":"https://a:b@192.0.2.1:8006","token_file":"t"}`:             "url",
		`{"url":"https://192.0.2.1:8006"}`:                                  "token_file",
		`{"url":"https://192.0.2.1:8006","token_file":"t","insecure":true}`: "unknown field",
		`{}`: "url",
	} {
		_, err := New(json.RawMessage(raw))
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

const day = int64(24 * 3600)

// task writes a line of the list of tasks, as node_tasks of PVE::API2::Tasks.
// It started some days before now.
func task(n int, vmid string, days int64, status string) string {
	at := time.Now().Unix() - days*day
	return fmt.Sprintf(`{"upid":%q,"node":"node-a","pid":1,"pstart":1,"type":"vzdump","id":%q,"user":"root@pam","starttime":%d,"endtime":%d,"status":%q}`,
		upid(n, vmid), vmid, at, at+60, status)
}

func upid(n int, vmid string) string {
	return fmt.Sprintf("UPID:node-a:%08X:00000001:6A000000:vzdump:%s:root@pam:", n, vmid)
}

func (s *server) tasks(node string, list ...string) {
	s.answers["/nodes/"+node+"/tasks"] = `{"data":[` + strings.Join(list, ",") + `]}`
}

func (s *server) logOf(n int, lines ...string) {
	var out []map[string]any
	for i, l := range lines {
		out = append(out, map[string]any{"n": i + 1, "t": l})
	}
	raw, _ := json.Marshal(map[string]any{"data": out, "total": len(lines)})
	s.answers["/nodes/node-a/tasks/"+upid(n, "")+"/log"] = string(raw)
}

// backupsOf returns "name=state", with the age in days of the last success.
func backupsOf(t *testing.T, d contract.Document) string {
	t.Helper()
	i := slices.IndexFunc(d.Views, func(v contract.View) bool { return v.ID == "backups" })
	if i < 0 {
		return "no table"
	}
	var out []string
	for _, row := range d.Views[i].Rows {
		one := row[0] + "=" + row[2]
		if row[3] != "" {
			at, err := time.Parse(time.RFC3339, row[3])
			if err != nil {
				t.Fatal(err)
			}
			one += fmt.Sprintf(":%d", int(time.Since(at).Hours()+1)/24)
		}
		out = append(out, one)
	}
	return strings.Join(out, " ")
}

func TestBackups(t *testing.T) {
	// The words of exec_backup and exec_backup_task in PVE::VZDump.
	const start, good, bad = "INFO: Starting Backup of VM %d (qemu)", "INFO: Finished Backup of VM %d (00:01:02)", "ERROR: Backup of VM %d failed - no space left"
	line := func(format string, vmid int) string { return fmt.Sprintf(format, vmid) }
	for name, c := range map[string]struct {
		prepare func(s *server)
		want    string
	}{
		"none": {func(*server) {}, "web=none db=none wiki=none"},
		"one task for each guest": {func(s *server) {
			s.tasks("node-a", task(1, "100", 1, "OK"), task(2, "1000", 9, "OK"))
			s.tasks("node-b", task(3, "102", 2, "WARNINGS: 1"))
		}, "web=ok:1 db=ok:2 wiki=old:9"},
		"the last one failed": {func(s *server) {
			s.tasks("node-a", task(1, "100", 1, "job errors"), task(2, "100", 3, "OK"), task(3, "1000", 1, "interrupted by signal"), task(4, "102", 1, "unexpected status"))
		}, "web=failed:3 db=failed wiki=failed"},
		"repaired since": {func(s *server) {
			s.tasks("node-a", task(1, "100", 3, "job errors"), task(2, "100", 1, "OK"))
		}, "web=ok:1 db=none wiki=none"},
		"another guest had this number": {func(s *server) {
			s.answers["/nodes/node-a/qemu/100/config"] = fmt.Sprintf(`{"data":{"meta":"creation-qemu=10.1.2,ctime=%d"}}`, time.Now().Unix()-2*day)
			s.tasks("node-a", task(1, "100", 3, "OK"), task(2, "1000", 3, "OK"))
		}, "web=none db=none wiki=ok:3"},
		"a task for several guests": {func(s *server) {
			s.tasks("node-a", task(1, "", 1, "job errors"), task(2, "", 8, "OK"))
			s.logOf(1, "INFO: starting new backup job: vzdump 100 102 1000", line(start, 100), line(good, 100),
				line(start, 102), line(bad, 102), "ERROR: Backup of VM 1000 failed - unable to find VM '1000'", "INFO: Backup job finished with errors", "TASK ERROR: job errors")
			s.logOf(2, line(good, 100), line(good, 102), "INFO: VM Name: Finished Backup of VM 1000 (", "INFO: about Backup of VM 1000 ")
		}, "web=ok:1 db=failed:8 wiki=failed"},
		"stopped in the middle": {func(s *server) {
			s.tasks("node-a", task(1, "", 1, "interrupted by signal"))
			s.logOf(1, line(start, 100), line(good, 100), line(start, 102), "INFO:  12% (1.2 GiB of 10.0 GiB) in 3s")
		}, "web=ok:1 db=failed wiki=none"},
		// What is not known is not called missing, nor old.
		"a log that cannot be read": {func(s *server) {
			s.tasks("node-a", task(1, "", 1, "OK"), task(2, "100", 2, "OK"), task(3, "102", 12, "OK"))
			s.answers["/nodes/node-a/tasks/"+upid(1, "")+"/log"] = 500
		}, "web=ok:2 db=unknown:12 wiki=unknown"},
		"a task without a date": {func(s *server) {
			s.tasks("node-a", `{"upid":"x","id":"100","status":"OK"}`)
		}, "web=unknown db=unknown wiki=unknown"},
		"no right to see the tasks of others": {func(s *server) {
			s.answers["/access/permissions"] = `{"data":{"/storage":{"Datastore.Audit":1},"/vms":{"VM.Audit":1}}}`
			s.tasks("node-a", task(1, "100", 1, "OK"))
		}, "no table"},
	} {
		t.Run(name, func(t *testing.T) {
			s := start9(t)
			c.prepare(s)
			d := s.read()
			if got := backupsOf(t, d); got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
			if out, _ := json.Marshal(d); strings.Contains(string(out), "no space left") || strings.Contains(string(out), "root@pam") {
				t.Error("the document holds a part of a log or of a task")
			}
		})
	}
}

// start9 is a server where every guest can be read.
func start9(t *testing.T) *server {
	s := start(t)
	s.answers["/nodes/node-b/qemu/102/config"] = `{"data":{}}`
	return s
}

func TestTasksOfAHostNotRead(t *testing.T) {
	s := start9(t)
	s.tasks("node-a", task(1, "100", 1, "OK"))
	s.answers["/nodes/node-b/tasks"] = 595
	d := s.read()
	s.expect(d, contract.StatusPartial, "tasks of these hosts could not be read, so that some backups are not known: node-b.")
	if got := backupsOf(t, d); got != "web=ok:1 db=unknown wiki=unknown" {
		t.Error(got)
	}
}

// Logs are read once, a few at a time, from the most recent.
func TestLogsAreReadOnce(t *testing.T) {
	s := start9(t)
	var list []string
	for n := 1; n <= logsAtOnce+2; n++ {
		list = append(list, task(n, "", int64(n), "OK"))
		s.logOf(n, "INFO: Finished Backup of VM 100 (00:00:01)")
	}
	s.logOf(logsAtOnce+1, "INFO: Finished Backup of VM 102 (00:00:01)")
	s.tasks("node-a", list...)
	m := s.module(s.URL)
	read := func() (string, int) {
		s.seen = nil
		d := m.Read(t.Context())
		asked := 0
		for _, r := range s.seen {
			if strings.Contains(r, "/log?") {
				asked++
			}
		}
		return backupsOf(t, d), asked
	}
	for i, want := range []struct {
		state string
		asked int
	}{
		{"web=ok:1 db=unknown wiki=unknown", logsAtOnce},
		{fmt.Sprintf("web=ok:1 db=old:%d wiki=none", logsAtOnce+1), 2},
		{fmt.Sprintf("web=ok:1 db=old:%d wiki=none", logsAtOnce+1), 0},
	} {
		if state, asked := read(); state != want.state || asked != want.asked {
			t.Errorf("reading %d: %s with %d logs, want %s with %d", i+1, state, asked, want.state, want.asked)
		}
	}
	// A log that is refused does not keep the others waiting at each reading.
	s.answers["/nodes/node-a/tasks/"+upid(99, "")+"/log"] = 500
	s.tasks("node-a", append(list, task(99, "", 0, "OK"))...)
	if state, asked := read(); !strings.Contains(state, "wiki=unknown") || asked != 1 {
		t.Errorf("%s with %d logs", state, asked)
	}
	if _, asked := read(); asked != 0 {
		t.Errorf("asked %d logs again", asked)
	}
	m.(*reader).now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if _, asked := read(); asked != 1 {
		t.Errorf("asked %d logs after two hours", asked)
	}
}

// A long log is read page by page, up to a limit.
func TestLongLogs(t *testing.T) {
	s := start9(t)
	page := `{"data":[` + strings.Repeat(`{"n":1,"t":"INFO: 1%"},`, logLines-1) + `{"n":1,"t":"INFO: Finished Backup of VM 100 (00:00:01)"}]}`
	s.answers["/nodes/node-a/tasks/"+upid(1, "")+"/log"] = page
	s.tasks("node-a", task(1, "", 1, "OK"))
	if got := backupsOf(t, s.read()); got != "web=ok:1 db=unknown wiki=unknown" {
		t.Error(got)
	}
	if last := s.seen[len(s.seen)-1]; !strings.HasSuffix(last, fmt.Sprintf("/log?start=%d&limit=%d", (logPages-1)*logLines, logLines)) {
		t.Errorf("last request %s", last)
	}
}

// Whatever Proxmox VE answers, the document respects the contract.
func FuzzResources(f *testing.F) {
	seed, _ := os.ReadFile("testdata/resources-9.json")
	f.Add(string(seed), "virtio=02:00:5E:10:00:01,bridge=vmbr0,tag=20")
	f.Add(`{"data":[{"type":"qemu","vmid":"1e3","node":"a","cpu":-1,"mem":1e300,"maxmem":"NaN","uptime":0.5}]}`, "name=eth0,hwaddr=x,ip=1/2,tag=-1")
	f.Fuzz(func(t *testing.T, resources, net string) {
		var answer struct{ Data []resource }
		if json.Unmarshal([]byte(resources), &answer) != nil {
			return
		}
		inv, _ := sortOut(answer.Data)
		raw, _ := json.Marshal(net)
		for _, g := range inv.guests {
			g.cards = cards(string(g.Type), map[string]json.RawMessage{"net0": raw, "net12": raw, "netx": raw})
		}
		d := contract.Document{Contract: contract.Version, ID: "x", Title: contract.Text{"en": "x"}, Status: contract.StatusOK, ReadAt: time.Now(),
			Views: []contract.View{guestsView(inv), backupsView(inv, &backups{}, time.Now()), nodesView(inv), storageView(inv), networkView(inv)}}
		if err := d.Validate(); err != nil && !strings.Contains(err.Error(), "invalid text") { // cells over 16 KiB
			t.Error(err)
		}
	})
}

var _ module.Module = (*reader)(nil)
