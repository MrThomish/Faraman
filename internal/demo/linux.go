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

// linux makes the files of a machine and the answers of its programs, and
// prepares the module that reads them.
func (d *Demo) linux(ca pki.Pair, now time.Time) (*module.Runner, error) {
	const kernel = "6.12.57+deb13-amd64"
	root := filepath.Join(d.dir, "linux")
	files := map[string]string{
		"etc/os-release":                          "PRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\nNAME=\"Debian GNU/Linux\"\nVERSION=\"13 (trixie)\"\nID=debian\n",
		"var/lib/dpkg/status":                     "",
		"var/lib/apt/lists/deb.example_InRelease": "Date: " + now.Add(-5*time.Hour).UTC().Format(time.RFC1123) + "\n",
		"boot/vmlinuz-" + kernel:                  "",
		"boot/vmlinuz-6.12.63+deb13-amd64":        "",
		"proc/self/mountinfo": "29 1 253:0 / / rw,relatime shared:1 - ext4 /dev/vda1 rw\n" +
			"30 29 253:15 / /boot/efi rw,relatime shared:2 - vfat /dev/vda15 rw\n" +
			"31 29 253:16 / /srv/files rw,relatime shared:3 - ext4 /dev/vdb rw\n" +
			"32 29 0:25 / /run rw,nosuid shared:4 - tmpfs tmpfs rw\n",
	}
	for name, start := range map[string]time.Time{
		"web":  now,
		"wiki": now.Add(-pki.LeafLifetime + 12*24*time.Hour),
	} {
		pair, err := pki.NewServer(ca, name+".example.org", []string{name + ".example.org"}, start)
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
		Name:   func() string { return "files-demo" },
		Kernel: func() string { return kernel },
		Now:    time.Now,
		Space: func(path string) (linux.Space, error) {
			s, ok := spaces[path]
			if !ok {
				return s, os.ErrNotExist
			}
			return s, nil
		},
		Run: func(_ context.Context, name string, args ...string) (out, said []byte, code int, err error) {
			switch {
			case name == "apt-get":
				return []byte(aptAnswer), nil, 0, nil
			case name == "systemctl" && strings.Contains(strings.Join(args, " "), "--state=failed"):
				return fmt.Appendf(nil, "Id=backup.service\nDescription=Nightly backup\nResult=exit-code\nStateChangeTimestamp=@%d\n", now.Add(-7*time.Hour).Unix()), nil, 0, nil
			case name == "systemctl":
				return fmt.Appendf(nil, "Version=257.9-1~deb13u1\nUserspaceTimestamp=@%d\n", now.Add(-23*24*time.Hour).Unix()), nil, 0, nil
			}
			return nil, nil, 0, os.ErrNotExist
		},
	}, []byte(`{"certificates": ["/etc/ssl/example/*.crt"]}`))
	if err != nil {
		return nil, err
	}
	return &module.Runner{ID: "linux", Type: "linux", Module: m, Timeout: 5 * time.Second}, nil
}

const giga = 1 << 30

var spaces = map[string]linux.Space{
	"/":          {Size: 31 * giga, Free: 13 * giga, Available: 11 * giga, Device: "253:0", Folder: true},
	"/boot/efi":  {Size: giga / 8, Free: giga / 9, Available: giga / 9, Device: "253:15", Folder: true},
	"/srv/files": {Size: 492 * giga, Free: 57 * giga, Available: 32 * giga, Device: "253:16", Folder: true},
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
