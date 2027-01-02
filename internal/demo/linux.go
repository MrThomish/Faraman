package demo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MrThomish/faraman/internal/module"
	"github.com/MrThomish/faraman/internal/module/linux"
	"github.com/MrThomish/faraman/internal/pki"
)

// host is a made-up machine.
type host struct {
	name string
	// mac is that of its network card: the virtual machine of the same name in
	// the demonstration of Proxmox VE.
	mac string
	// certificates are their names and the time that they have left.
	certificates map[string]time.Duration
	spaces       map[string]linux.Space
	// waiting tells whether updates and a newer kernel wait, failed whether a
	// service failed.
	waiting, failed        bool
	added, removed, change int // found by AIDE
}

const day = 24 * time.Hour

// The machines of the demonstration, by the source that reads them. All is well
// on some of them, as on a real installation.
var hosts = map[string]host{
	"dhcp": {name: "dhcp-demo", spaces: system(31, 19)},
	"vpn":  {name: "vpn-demo", spaces: system(31, 14), waiting: true, added: 12, change: 25},
	"ntp":  {name: "ntp-demo", spaces: system(15, 9)},
	"linux": {name: "nas", mac: "02:00:5e:00:00:0d", waiting: true, failed: true,
		certificates: map[string]time.Duration{"web.example.org": pki.LeafLifetime, "wiki.example.org": 12 * day},
		spaces: map[string]linux.Space{
			"/":          {Size: 31 * giga, Free: 13 * giga, Available: 11 * giga, Device: "253:0", Folder: true},
			"/boot/efi":  {Size: giga / 8, Free: giga / 9, Available: giga / 9, Device: "253:15", Folder: true},
			"/srv/files": {Size: 492 * giga, Free: 57 * giga, Available: 32 * giga, Device: "253:16", Folder: true},
		}},
}

const giga = 1 << 30

func system(size, free uint64) map[string]linux.Space {
	return map[string]linux.Space{"/": {Size: size * giga, Free: free * giga, Available: (free - 1) * giga, Device: "253:0", Folder: true}}
}

// linux makes the files of a machine and the answers of its programs, and
// prepares the module that reads them.
func (d *Demo) linux(ca pki.Pair, now time.Time, id string) (*module.Runner, error) {
	const kernel = "6.12.57+deb13-amd64"
	h := hosts[id]
	root := filepath.Join(d.dir, "linux", id)
	files := map[string]string{
		"etc/os-release":                          "PRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\nNAME=\"Debian GNU/Linux\"\nVERSION=\"13 (trixie)\"\nID=debian\n",
		"var/lib/dpkg/status":                     "",
		"var/lib/apt/lists/deb.example_InRelease": "Date: " + now.Add(-5*time.Hour).UTC().Format(time.RFC1123) + "\n",
		"boot/vmlinuz-" + kernel:                  "",
		"proc/self/mountinfo":                     "29 1 253:0 / / rw,relatime shared:1 - ext4 /dev/vda1 rw\n",
	}
	if h.mac != "" {
		files["sys/class/net/eth0/type"], files["sys/class/net/eth0/address"] = "1\n", h.mac+"\n"
		files["sys/class/net/eth0/device/uevent"] = "DRIVER=virtio_net\n"
	}
	if h.waiting {
		files["boot/vmlinuz-6.12.63+deb13-amd64"] = ""
	}
	if len(h.spaces) > 1 {
		files["proc/self/mountinfo"] += "30 29 253:15 / /boot/efi rw,relatime shared:2 - vfat /dev/vda15 rw\n" +
			"31 29 253:16 / /srv/files rw,relatime shared:3 - ext4 /dev/vdb rw\n" +
			"32 29 0:25 / /run rw,nosuid shared:4 - tmpfs tmpfs rw\n"
	}
	left := h.certificates
	if left == nil {
		left = map[string]time.Duration{h.name: pki.LeafLifetime} // that of its agent
	}
	for name, left := range left {
		pair, err := pki.NewServer(ca, name, []string{name}, now.Add(left-pki.LeafLifetime))
		if err != nil {
			return nil, err
		}
		files["etc/ssl/example/"+name+".crt"] = string(pair.Cert)
	}
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(content), 0o600)); err != nil {
			return nil, err
		}
	}
	m, err := linux.NewFor(linux.System{
		Root:   root,
		Name:   func() string { return h.name },
		Kernel: func() string { return kernel },
		Now:    time.Now,
		Space: func(path string) (linux.Space, error) {
			s, ok := h.spaces[path]
			if !ok {
				return s, os.ErrNotExist
			}
			return s, nil
		},
		Socket: func(context.Context, string) ([]byte, error) { return h.aide(d.world.night), nil },
		Run: func(_ context.Context, name string, args ...string) (out, said []byte, code int, err error) {
			failed := strings.Contains(strings.Join(args, " "), "--state=failed")
			switch {
			case name == "apt-get" && h.waiting:
				return []byte(aptAnswer), nil, 0, nil
			case name == "apt-get":
				return []byte("Reading package lists...\n0 upgraded, 0 newly installed, 0 to remove and 0 not upgraded.\n"), nil, 0, nil
			case name == "systemctl" && failed && !h.failed:
				return nil, nil, 0, nil
			case name == "systemctl" && failed:
				return fmt.Appendf(nil, "Id=backup.service\nDescription=Nightly backup\nResult=exit-code\nStateChangeTimestamp=@%d\n", now.Add(-7*time.Hour).Unix()), nil, 0, nil
			case name == "systemctl":
				return fmt.Appendf(nil, "Version=257.9-1~deb13u1\nUserspaceTimestamp=@%d\n", now.Add(-23*24*time.Hour).Unix()), nil, 0, nil
			}
			return nil, nil, 0, os.ErrNotExist
		},
	}, []byte(`{"certificates": ["/etc/ssl/example/*.crt"], "aide_socket": "/run/faraman-aide.sock"}`))
	if err != nil {
		return nil, err
	}
	return &module.Runner{ID: "linux", Type: "linux", Module: m, Timeout: 5 * time.Second}, nil
}

// aide is the result of the last night, as packaging/faraman-aide@.service gives
// it.
func (h *host) aide(night int64) []byte {
	code := 0
	for bit, n := range []int{h.added, h.removed, h.change} {
		if n > 0 {
			code |= 1 << bit
		}
	}
	result := "AIDE returned with a zero exit code\nNumber of entries:\t48213\n"
	if code > 0 {
		result = fmt.Sprintf("AIDE returned with exit code %d\n  Total number of entries:\t51207\n  Added entries:\t\t%d\n  Removed entries:\t%d\n  Changed entries:\t%d\n",
			code, h.added, h.removed, h.change)
	}
	return fmt.Appendf(nil, "[report]\n%d\n%sEnd of AIDE daily aide check\n[reference]\n%d\n[end]\n", night, result, night-int64(20*day/time.Second))
}

// The numbers of versions are made up.
const aptAnswer = `Reading package lists...
Building dependency tree...
Reading state information...
Calculating upgrade...
4 upgraded, 1 newly installed, 0 to remove and 0 not upgraded.
Inst linux-image-6.12.73+deb13-amd64 (6.12.73-1 Debian-Security:13/stable-security [amd64])
Inst linux-image-amd64 [6.12.63-1] (6.12.73-1 Debian-Security:13/stable-security [amd64])
Inst openssl [3.5.4-1~deb13u1] (3.5.4-1~deb13u2 Debian-Security:13/stable-security [amd64]) []
Inst libssl3t64 [3.5.4-1~deb13u1] (3.5.4-1~deb13u2 Debian-Security:13/stable-security [amd64])
Inst tzdata [2025b-4+deb13u1] (2026a-0+deb13u1 Debian:13.8/stable, Debian:13-updates/stable-updates [all])
`
