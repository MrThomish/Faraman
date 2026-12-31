package demo

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/MrThomish/faraman/internal/config"
	"github.com/MrThomish/faraman/internal/module"
	"github.com/MrThomish/faraman/internal/pki"
)

const pveToken = "faraman@pve!demo=00000000-0000-4000-8000-000000000000" // #nosec G101 -- made up

// startProxmox starts an imitation of the API, and prepares the module that
// reads it. The interface runs this module itself, without agent.
func (d *Demo) startProxmox(ca pki.Pair, now time.Time) ([]*module.Runner, error) {
	pair, err := pki.NewServer(ca, "pve", []string{"127.0.0.1"}, now)
	if err != nil {
		return nil, err
	}
	cert, err := tls.X509KeyPair(pair.Cert, pair.Key)
	if err != nil {
		return nil, err
	}
	s := &source{id: "pve", all: []string{ok, down, stopped, refused, writer, unknown}, situation: ok, address: "127.0.0.1:0",
		tls: &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}}
	s.handler = d.proxmox(s)
	d.sources = append(d.sources, s)
	if err := s.listen(); err != nil {
		return nil, err
	}
	if err := d.write("pve-ca.crt", string(ca.Cert)); err != nil {
		return nil, err
	}
	if err := d.write("pve-token", pveToken+"\n"); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(map[string]string{"url": "https://" + s.address,
		"ca_file": filepath.Join(d.dir, "pve-ca.crt"), "token_file": filepath.Join(d.dir, "pve-token")})
	if err != nil {
		return nil, err
	}
	runners, err := config.BuildModules([]config.AgentModule{{ID: "pve", Type: "proxmox", Settings: raw}})
	if err != nil {
		return nil, err
	}
	runners[0].MinInterval = 0
	return runners, nil
}

type object = map[string]any

type machine struct {
	id           int
	kind, name   string
	state, lock  string
	template     bool
	cpus         int
	cpu, mem     float64 // shares of what the machine has
	memory, disk int64   // GiB
	started      int64   // seconds after the host
	tags         string
	config       object
}

const gib = int64(1) << 30

// Some machines have a lease of the made-up DHCP server.
var machines = []machine{
	{id: 100, kind: "qemu", name: "nas", state: "running", cpus: 2, cpu: 0.06, mem: 0.71, memory: 4, disk: 32, started: 40, tags: "files",
		config: object{"onboot": 1, "net0": "virtio=02:00:5E:00:00:0D,bridge=vmbr0,firewall=1"}},
	{id: 101, kind: "qemu", name: "media", state: "running", cpus: 4, cpu: 0.38, mem: 0.55, memory: 8, disk: 64, started: 70, tags: "files;home", lock: "backup",
		config: object{"onboot": 1, "net0": "virtio=02:00:5E:00:01:01,bridge=vmbr0,tag=10,firewall=1", "net1": "virtio=02:00:5E:00:01:02,bridge=vmbr1,tag=30"}},
	{id: 102, kind: "qemu", name: "home-automation", state: "running", cpus: 2, cpu: 0.03, mem: 0.42, memory: 2, disk: 16, started: 1_640_000, tags: "home",
		config: object{"onboot": 1, "net0": "virtio=02:00:5E:00:01:03,bridge=vmbr0,tag=30,firewall=1"}},
	{id: 103, kind: "qemu", name: "test-lab", state: "stopped", cpus: 2, memory: 4, disk: 20,
		config: object{"net0": "virtio=02:00:5E:00:01:04,bridge=vmbr0,tag=40,link_down=1"}},
	{id: 200, kind: "lxc", name: "wiki", state: "running", cpus: 1, cpu: 0.01, mem: 0.33, memory: 1, disk: 8, started: 90, tags: "home",
		config: object{"onboot": 1, "net0": "name=eth0,bridge=vmbr0,firewall=1,gw=198.18.10.1,hwaddr=02:00:5E:00:01:05,ip=198.18.10.30/24,tag=10,type=veth"}},
	{id: 9000, kind: "qemu", name: "debian-template", state: "stopped", template: true, cpus: 2, memory: 2, disk: 10,
		config: object{"template": 1, "net0": "virtio=02:00:5E:00:01:06,bridge=vmbr0"}},
}

// proxmox imitates the part of the API that the module reads.
func (d *Demo) proxmox(s *source) http.Handler {
	const node = "pve-demo"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		situation := s.situation
		wave := func(base float64) float64 { return base * (0.8 + 0.4*d.world.random.Float64()) }
		var data any
		path, ok := strings.CutPrefix(r.URL.Path, "/api2/json")
		switch {
		case path == "/version":
			data = object{"version": "9.2.2", "release": "9.2", "repoid": "0000000000000000"}
			if situation == unknown {
				data = object{"version": "12.0.1", "release": "12.0", "repoid": "0000000000000000"}
			}
		case path == "/access/permissions":
			rights := object{"Datastore.Audit": 1, "Mapping.Audit": 1, "Pool.Audit": 1, "SDN.Audit": 1, "Sys.Audit": 1, "VM.Audit": 1, "VM.GuestAgent.Audit": 1}
			if situation == writer {
				rights["VM.PowerMgmt"] = 1
			}
			data = object{"/": rights, "/nodes": rights, "/storage": rights, "/vms": rights}
		case path == "/cluster/resources":
			data = d.world.resources(node, situation == stopped, wave)
		case path == "/nodes/"+node+"/tasks":
			data = d.world.backups(node)
		case strings.HasPrefix(path, "/nodes/"+node+"/tasks/"):
			data = backupLog(strings.Contains(path, ":0000A3D1:"))
		default:
			for _, m := range machines {
				if path == fmt.Sprintf("/nodes/%s/%s/%d/config", node, m.kind, m.id) {
					data = m.config
				}
			}
		}
		d.mu.Unlock()
		switch {
		case r.Method != http.MethodGet || !ok || data == nil:
			w.WriteHeader(http.StatusNotImplemented)
		case situation == refused || r.Header.Get("Authorization") != "PVEAPIToken="+pveToken:
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.Header().Set("Content-Type", "application/json;charset=UTF-8")
			_ = json.NewEncoder(w).Encode(object{"data": data})
		}
	})
}

// backups imitates the list of the tasks: a backup of three machines each week,
// and one of the container, that nobody has started again for weeks.
func (w *world) backups(node string) []object {
	var out []object
	for _, t := range []struct {
		pid    int
		days   int64
		id     string
		status string
	}{{0xA3D1, 3, "", "job errors"}, {0x91C4, 10, "", "OK"}, {0x70B2, 24, "200", "OK"}} {
		start := w.night - t.days*24*3600
		out = append(out, object{"upid": fmt.Sprintf("UPID:%s:%08X:%08X:%08X:vzdump:%s:root@pam:", node, t.pid, t.pid*99, start, t.id),
			"node": node, "type": "vzdump", "id": t.id, "user": "root@pam", "starttime": start, "endtime": start + 1900, "status": t.status})
	}
	return out
}

func backupLog(failed bool) (lines []object) {
	last := "INFO: Finished Backup of VM 101 (00:14:02)"
	if failed {
		last = "ERROR: Backup of VM 101 failed - job failed with err -28 - No space left on device"
	}
	for i, l := range []string{
		"INFO: starting new backup job: vzdump 100 101 102 --storage nas-backup",
		"INFO: Starting Backup of VM 100 (qemu)", "INFO: Finished Backup of VM 100 (00:08:51)",
		"INFO: Starting Backup of VM 101 (qemu)", last,
		"INFO: Starting Backup of VM 102 (qemu)", "INFO: Finished Backup of VM 102 (00:03:40)",
	} {
		lines = append(lines, object{"n": i + 1, "t": l})
	}
	return lines
}

// resources imitates /cluster/resources. When pvestatd is stopped, Proxmox VE
// gives the state "unknown" and no figure.
func (w *world) resources(node string, stale bool, wave func(float64) float64) []object {
	up := time.Now().Unix() - w.booted
	var out []object
	for _, m := range machines {
		o := object{"id": fmt.Sprintf("%s/%d", m.kind, m.id), "type": m.kind, "vmid": m.id, "node": node, "status": "unknown"}
		if m.tags != "" {
			o["tags"] = m.tags
		}
		if m.lock != "" {
			o["lock"] = m.lock
		}
		if !stale {
			total := m.memory * gib
			o["name"], o["status"], o["template"] = m.name, m.state, 0
			o["maxcpu"], o["maxmem"], o["maxdisk"], o["disk"] = m.cpus, total, m.disk*gib, 0
			o["cpu"], o["mem"], o["uptime"] = 0, 0, 0
			if m.template {
				o["template"] = 1
			}
			if m.state == "running" {
				o["cpu"], o["mem"], o["uptime"] = wave(m.cpu), int64(m.mem*float64(total)), up-m.started
			}
		}
		out = append(out, o)
	}
	host := object{"id": "node/" + node, "type": "node", "node": node, "status": "unknown"}
	if !stale {
		host["status"], host["uptime"], host["cpu"], host["maxcpu"] = "online", up, wave(0.14), 8
		host["mem"], host["maxmem"], host["disk"], host["maxdisk"] = 19*gib, 32*gib, 21*gib, 94*gib
	}
	out = append(out, host)
	for _, s := range []struct {
		name, kind, content string
		used, size          int64
	}{
		{"local", "dir", "iso,vztmpl,import", 21, 94},
		{"local-lvm", "lvmthin", "images,rootdir", 187, 340},
		{"nas-backup", "nfs", "backup", 1210, 3600},
		{"usb-archive", "dir", "backup", 0, 0}, // unplugged
	} {
		o := object{"id": "storage/" + node + "/" + s.name, "type": "storage", "storage": s.name, "node": node,
			"plugintype": s.kind, "content": s.content, "shared": 0, "status": "unknown"}
		if s.kind == "nfs" {
			o["shared"] = 1
		}
		if s.size > 0 && !stale {
			o["status"], o["disk"], o["maxdisk"] = "available", s.used*gib, s.size*gib
		}
		out = append(out, o)
	}
	return append(out, object{"id": "network/" + node + "/zone/localnetwork", "type": "network", "network": "localnetwork",
		"network-type": "zone", "node": node, "status": "ok"})
}
