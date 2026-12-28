package proxmox

import (
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MrThomish/planier/internal/contract"
	"github.com/MrThomish/planier/internal/module"
)

const token = "planier@pve!test=01234567-89ab-4cde-8f01-23456789abcd"

// server answers like the API, from a list of paths. A number instead of a
// text is an error.
type server struct {
	*testing.T
	*httptest.Server
	mu      sync.Mutex
	answers map[string]any
	seen    []string
	dir     string
}

func start(t *testing.T) *server {
	t.Helper()
	resources, err := os.ReadFile("testdata/resources-9.json")
	if err != nil {
		t.Fatal(err)
	}
	s := &server{T: t, dir: t.TempDir(), answers: map[string]any{
		"/version":            `{"data":{"version":"9.2.2","release":"9.2","repoid":"0123456789abcdef"}}`,
		"/access/permissions": `{"data":{"/":{"VM.Audit":1,"Sys.Audit":1,"Datastore.Audit":0,"Pool.Audit":1,"VM.GuestAgent.Audit":1}}}`,
		"/cluster/resources":  string(resources),
		"/nodes/node-a/qemu/100/config": `{"data":{"onboot":1,"name":"web","cipassword":"**********","description":"private note",
			"net1":"e1000=02:00:5E:10:00:02,bridge=vmbr1,link_down=1","net0":"virtio=02:00:5E:10:00:01,bridge=vmbr0,firewall=1,tag=20","digest":"x"}}`,
		"/nodes/node-a/lxc/1000/config": `{"data":{"onboot":"0","hostname":"wiki","net0":"name=eth0,bridge=vmbr0,hwaddr=02:00:5E:10:00:03,ip=192.0.2.30/24,ip6=auto,type=veth"}}`,
		"/nodes/node-b/qemu/101/config": `{"data":{"template":1,"net0":"virtio=02:00:5E:10:00:04,bridge=vmbr0"}}`,
		"/nodes/node-b/qemu/102/config": 595,
	}}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.seen = append(s.seen, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Authorization") != "PVEAPIToken="+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch a := s.answers[strings.TrimPrefix(r.URL.Path, "/api2/json")].(type) {
		case string:
			_, _ = w.Write([]byte(a))
		case int:
			w.WriteHeader(a)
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

func (s *server) readAt(url string) contract.Document {
	s.Helper()
	raw, _ := json.Marshal(settings{URL: url, CAFile: filepath.Join(s.dir, "ca.crt"), TokenFile: filepath.Join(s.dir, "token")})
	m, err := New(raw)
	if err != nil {
		s.Fatal(err)
	}
	d := m.Read(s.Context())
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
		"name=node-b state=offline cpus=8 memory-size=34359738368 disk-size=107374182400",
	})
	same(t, table(t, d, "storage"), []string{
		"name=backup state=unknown node=node-a type=nfs shared=yes content=backup",
		"name=local state=available node=node-a type=dir used=20 used-size=21474836480 size=107374182400 shared=no content=iso, vztmpl",
	})
	same(t, table(t, d, "network"), []string{
		"machine=web card=net0 mac=02:00:5e:10:00:01 bridge=vmbr0 vlan=20 link=up firewall=yes",
		"machine=web card=net1 mac=02:00:5e:10:00:02 bridge=vmbr1 vlan=none link=down firewall=no",
		"machine=base card=net0 mac=02:00:5e:10:00:04 bridge=vmbr0 vlan=none link=up firewall=no",
		"machine=wiki card=net0 mac=02:00:5e:10:00:03 ip=192.0.2.30 bridge=vmbr0 vlan=none link=up firewall=no",
	})
	s.answers["/nodes/node-b/qemu/102/config"] = `{"data":{}}`
	if d := s.read(); d.Status != contract.StatusOK || len(d.Messages) > 0 {
		t.Errorf("%s %v", d.Status, d.Messages)
	}
}

// Whatever happens, the module never sends anything but these requests.
func TestOnlyReads(t *testing.T) {
	s := start(t)
	s.read()
	for _, r := range s.seen {
		path, ok := strings.CutPrefix(r, "GET /api2/json")
		if !ok || path != "/version" && path != "/access/permissions" && path != "/cluster/resources" && !strings.HasSuffix(path, "/config?current=1") {
			t.Errorf("unexpected request: %s", r)
		}
	}
	if len(s.seen) != 7 {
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
		`{"/vms":{"VM.Audit":1}}`: {contract.StatusPartial, "Datastore.Audit, Sys.Audit"},
	} {
		s.answers["/access/permissions"] = `{"data":` + rights + `}`
		s.seen = nil
		d := s.read()
		s.expect(d, want.status, want.words)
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
		},
		"/access/permissions": {"other layout": {`{"data":["VM.Audit"]}`, contract.StatusUnsupported, "does not recognise"}},
		"/cluster/resources": {
			"cut":          {`{"data":[{"type":"node"`, contract.StatusUnsupported, "does not recognise"},
			"other layout": {`{"data":{"nodes":[]}}`, contract.StatusUnsupported, "does not recognise"},
			"incomplete":   {`{"data":[{"type":"qemu"},{"type":"storage"},{"type":"node"}]}`, contract.StatusPartial, "3 unreadable"},
			"no measure":   {`{"data":[{"type":"node","node":"a","status":"unknown"}]}`, contract.StatusPartial, "pvestatd"},
			"forbidden":    {403, contract.StatusUnavailable, "not allowed"},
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

func TestLinkAndToken(t *testing.T) {
	s := start(t)
	s.expect(s.readAt("https://127.0.0.1:1"), contract.StatusUnavailable, "pveproxy")
	// The certificate of the test server is valid for example.com and 127.0.0.1.
	s.expect(s.readAt(strings.Replace(s.URL, "127.0.0.1", "localhost", 1)), contract.StatusUnavailable, "not valid for the address")

	s.write("token", "planier@pve!test=aaaaaaaa-89ab-4cde-8f01-23456789abcd")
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
	if d := time.Since(begin); d > limit+time.Second/2 {
		t.Errorf("took %s", d)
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
			Views: []contract.View{guestsView(inv), nodesView(inv), storageView(inv), networkView(inv)}}
		if err := d.Validate(); err != nil && !strings.Contains(err.Error(), "invalid text") { // cells over 16 KiB
			t.Error(err)
		}
	})
}

var _ module.Module = (*reader)(nil)
