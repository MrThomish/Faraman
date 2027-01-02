package linux

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
)

var now = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

const (
	dnf4      = "dnf --quiet --cacheonly "
	dnf5      = "dnf --quiet --cacheonly --setopt=cachedir=/var/cache/libdnf5 --setopt=build_cache=0 "
	repoquery = "repoquery --upgrades --latest-limit=1 --queryformat " + dnfFormat
	allowed4  = "--disableexcludes=all "
	allowed5  = "--setopt=disable_excludes=* "
	installed = "rpm --query --queryformat " + rpmFormat + " --"
	manager   = "systemctl show --timestamp=unix --property=Version,UserspaceTimestamp,UserspaceTimestampMonotonic"
	failed    = "systemctl show --timestamp=unix --state=failed --property=Id,Description,Result,StateChangeTimestamp *"
	simulate  = "apt-get --simulate dist-upgrade"
	corrected = "apt-get --simulate --target-release /-security$/ dist-upgrade"
)

// fake is a machine made of files and of recorded answers.
type fake struct {
	t       *testing.T
	root    string
	kernel  string
	uptime  time.Duration
	answers map[string]string // by command; "!" and a number for a failure
	said    string            // what the last program complained about
	spaces  map[string]Space
	asked   []string
	socket  func(ctx context.Context, path string) ([]byte, error)
}

func recorded(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (f *fake) put(path, content string, at time.Time) {
	f.t.Helper()
	full := filepath.Join(f.root, path)
	if err := errors.Join(os.MkdirAll(filepath.Dir(full), 0o750), os.WriteFile(full, []byte(content), 0o600), os.Chtimes(full, at, at)); err != nil {
		f.t.Fatal(err)
	}
}

// debian is a Debian 13 with updates that wait.
func debian(t *testing.T) *fake {
	f := &fake{t: t, root: t.TempDir(), kernel: "6.12.57+deb13-amd64", answers: map[string]string{
		manager: recorded(t, "manager-257.txt"), failed: recorded(t, "failed-257.txt"), simulate: recorded(t, "apt-debian-13.txt"),
	}, spaces: map[string]Space{"/": {Size: 1000, Free: 400, Available: 350, Device: "253:0", Folder: true}}}
	f.put("etc/os-release", recorded(t, "os-release-debian-13"), now)
	f.put("var/lib/dpkg/status", "", now)
	f.put("var/lib/apt/lists/a_InRelease", "Hash: SHA256\nDate: Mon, 28 Dec 2026 21:18:05 UTC\nValid-Until: Mon, 04 Jan 2027 21:18:05 UTC\n", now)
	f.put("var/lib/apt/lists/b_InRelease", "Date: Sat, 21 Nov 2026 09:41:30 UTC\n", now)
	f.put("boot/vmlinuz-6.12.57+deb13-amd64", "", now)
	f.put("proc/self/mountinfo", "29 1 253:0 / / rw shared:1 - ext4 /dev/vda1 rw\n", now)
	return f
}

func rpmSystem(t *testing.T, id, version, name string, five bool) *fake {
	f := debian(t)
	delete(f.answers, simulate)
	query, allowed, fixes, enabled, folder := dnf4, allowed4, "updateinfo list --security --updates", "baseos", "var/cache/dnf/baseos-0123456789abcdef/repodata/"
	if five {
		query, allowed, fixes, enabled, folder = dnf5, allowed5, "advisory list --security --updates --json", "updates", "var/cache/libdnf5/updates-0123456789abcdef/repodata/"
		f.put("usr/bin/dnf5", "", now)
	}
	f.put(folder+"x-primary.xml.gz", "", now.Add(-2*time.Hour))
	f.put(folder+"y-updateinfo.xml.gz", "", now.Add(-30*24*time.Hour))
	f.put("etc/os-release", fmt.Sprintf("NAME=%q\nVERSION=%q\nID=%s\n", name, version, id), now)
	base := "dnf-" + strings.ToLower(strings.Fields(name)[0]) + "-" + version
	f.answers[query+"repolist --enabled"] = "repo id               repo name\n" + enabled + "               The system\nextras    More\n"
	f.answers[query+repoquery] = recorded(t, base+"-upgrades.txt")
	f.answers[query+allowed+repoquery] = recorded(t, base+"-upgrades.txt")
	f.answers[query+fixes] = recorded(t, base+"-security.txt")
	var names []string
	for line := range strings.Lines(recorded(t, base+"-upgrades.txt")) {
		if n, _, ok := strings.Cut(line, "|"); ok {
			names = append(names, n)
		}
	}
	f.answers[installed+" "+strings.Join(names, " ")] = recorded(t, base+"-installed.txt")
	return f
}

func (f *fake) module(settings string) *reader {
	f.t.Helper()
	m, err := NewFor(System{
		Root: f.root, Now: func() time.Time { return now },
		Uptime: func() (time.Duration, error) {
			if f.uptime == 0 {
				return 0, errors.New("not known")
			}
			return f.uptime, nil
		},
		Name: func() string { return "machine" }, Kernel: func() string { return f.kernel },
		Socket: f.socket,
		Space: func(path string) (Space, error) {
			if s, ok := f.spaces[path]; ok {
				return s, nil
			}
			switch path {
			case "/faulty":
				return Space{}, errors.New("input/output error")
			case "/gone":
				return Space{}, os.ErrNotExist
			}
			return Space{}, os.ErrPermission
		},
		Run: func(_ context.Context, name string, args ...string) ([]byte, []byte, int, error) {
			command := strings.Join(append([]string{name}, args...), " ")
			f.asked = append(f.asked, name)
			out, ok := f.answers[command]
			if !ok {
				return nil, nil, 0, fmt.Errorf("unexpected command: %s", command)
			}
			if code, ok := strings.CutPrefix(out, "!"); ok {
				return nil, []byte(f.said), len(code), nil
			}
			return []byte(out), []byte(f.said), 0, nil
		},
	}, json.RawMessage(settings))
	if err != nil {
		f.t.Fatal(err)
	}
	return m.(*reader)
}

func (f *fake) read(settings string) contract.Document {
	f.t.Helper()
	return check(f.t, f.module(settings).Read(f.t.Context()))
}

const nothing = `{"certificates": []}`

// check makes sure that the interface accepts the document.
func check(t *testing.T, d contract.Document) contract.Document {
	t.Helper()
	d.Contract, d.ID, d.Module = contract.Version, "linux", "linux"
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	if d.Status != contract.StatusOK && len(d.Messages) == 0 {
		t.Error("a problem without a message")
	}
	return d
}

func views(d contract.Document) (ids []string) {
	for _, v := range d.Views {
		ids = append(ids, v.ID)
	}
	return ids
}

// cell gives what the reader sees, in English.
func cell(t *testing.T, d contract.Document, id string, row int, column string) string {
	t.Helper()
	for _, v := range d.Views {
		if v.ID != id {
			continue
		}
		for i, c := range v.Columns {
			if c.ID == column {
				if s, ok := c.States[v.Rows[row][i]]; ok {
					return s.Label["en"]
				}
				return v.Rows[row][i]
			}
		}
	}
	t.Fatalf("no column %s in %s of %v", column, id, views(d))
	return ""
}

func (f *fake) expect(d contract.Document, want map[string]string) {
	f.t.Helper()
	for _, path := range slices.Sorted(maps.Keys(want)) {
		var row int
		id, rest, _ := strings.Cut(path, "/")
		n, column, _ := strings.Cut(rest, "/")
		if _, err := fmt.Sscan(n, &row); err != nil {
			f.t.Fatal(err)
		}
		if got := cell(f.t, d, id, row, column); got != want[path] {
			f.t.Errorf("%s: %q instead of %q", path, got, want[path])
		}
	}
}

func TestDebian(t *testing.T) {
	f := debian(t)
	d := f.read(nothing)
	if d.Status != contract.StatusOK || d.Service.Name != "Debian GNU/Linux" || d.Service.Version != "13 (trixie)" {
		t.Errorf("unexpected document: %+v", d)
	}
	if got := strings.Join(views(d), " "); got != "machine updates services disks" {
		t.Errorf("unexpected views: %s", got)
	}
	f.expect(d, map[string]string{
		"machine/0/name": "machine", "machine/0/system": "Debian GNU/Linux 13 (trixie)", "machine/0/kernel": "6.12.57+deb13-amd64",
		"machine/0/started": "2026-12-29T09:52:26Z", "machine/0/restart": "No known reason", "machine/0/services": "2",
		"machine/0/updates": "5, of which 5 for security", "machine/0/held": "1", "machine/0/lists": "2026-12-28T21:18:05Z",
		"updates/0/package": "libgssapi-krb5-2", "updates/0/installed": "1.21.3-5+deb13u1", "updates/0/available": "1.21.3-5+deb13u2",
		"updates/0/security": "Yes", "updates/4/package": "libzstd1",
		"services/0/name": "broken.service", "services/0/description": "Made-up service, façade n° 1", "services/0/reason": "Ended with an error",
		"services/0/since": "2026-12-29T09:52:44Z", "services/1/name": "killed@one.service",
		"disks/0/folder": "/", "disks/0/used": "64", "disks/0/free": "350", "disks/0/size": "1000", "disks/0/type": "ext4",
	})
}

func TestUbuntu(t *testing.T) {
	f := debian(t)
	f.put("etc/os-release", "ID=ubuntu\nID_LIKE=debian\nNAME=Ubuntu\n", now)
	// apt touches this file even when nothing could be downloaded.
	f.put("var/lib/apt/periodic/update-success-stamp", "", now.Add(-time.Hour))
	// "gpgv" would come from noble-updates, which holds a later version than
	// noble-security.
	f.answers[simulate], f.answers[corrected] = recorded(t, "apt-ubuntu-24.04.txt"), recorded(t, "apt-ubuntu-24.04-security.txt")
	d := f.read(nothing)
	f.expect(d, map[string]string{"machine/0/updates": "67, of which 46 for security", "machine/0/lists": "2026-12-28T21:18:05Z"})
	for i, r := range d.Views[1].Rows {
		if r[0] == "gpgv" {
			f.expect(d, map[string]string{fmt.Sprintf("updates/%d/security", i): "Yes", fmt.Sprintf("updates/%d/installed", i): "2.4.4-2ubuntu17",
				fmt.Sprintf("updates/%d/available", i): "2.4.4-2ubuntu17.7", fmt.Sprintf("updates/%d/origin", i): "Ubuntu:24.04/noble-updates"})
		}
		if r[0] == "base-files" {
			f.expect(d, map[string]string{fmt.Sprintf("updates/%d/security", i): "Not marked as such"})
		}
	}

	// Without a security repository, nothing is marked, and that is no fault.
	f.answers[corrected] = "!x"
	f.said = "E: The value '/-security$/' is invalid for APT::Default-Release as such a release is not available in the sources\n"
	f.answers[simulate] = strings.ReplaceAll(f.answers[simulate], "noble-security", "noble-other")
	if d := f.module(nothing).simulate(t.Context(), "dist-upgrade"); !errors.Is(d.err, errNoRelease) {
		t.Fatalf("unexpected error: %v", d.err)
	}
}

// The only question that fails is the second one.
func TestNoSecurityRepository(t *testing.T) {
	for said, want := range map[string]string{
		"E: The value '/-security$/' is invalid for APT::Default-Release as such a release is not available in the sources\n": "67",
		"E: Unmet dependencies.\n": "",
	} {
		f := debian(t)
		f.answers[simulate] = strings.ReplaceAll(recorded(t, "apt-ubuntu-24.04.txt"), "noble-security", "noble-other")
		m := f.module(nothing)
		run := m.Run
		m.Run = func(ctx context.Context, name string, args ...string) ([]byte, []byte, int, error) {
			if slices.Contains(args, "--target-release") {
				return nil, []byte(said), 100, nil
			}
			return run(ctx, name, args...)
		}
		if got := cell(t, check(t, m.Read(t.Context())), "machine", 0, "updates"); got != want {
			t.Errorf("%q instead of %q after %s", got, want, said)
		}
	}
}

// The date is that of the list of security updates, whatever the others say.
func TestOldSecurityList(t *testing.T) {
	f := debian(t)
	f.put("var/lib/apt/lists/a_InRelease", "Suite: stable-updates\nDate: Mon, 28 Dec 2026 21:18:05 UTC\n", now)
	f.put("var/lib/apt/lists/s_InRelease", "Suite: stable-security\nDate: Mon, 09 Nov 2026 21:18:05 UTC\n", now)
	d := f.read(nothing)
	f.expect(d, map[string]string{"machine/0/lists": "2026-11-09T21:18:05Z"})
	if d.Status != contract.StatusPartial || !strings.Contains(fmt.Sprint(d.Messages), "49 days old") {
		t.Errorf("%s %v", d.Status, d.Messages)
	}

	// dnf: the repository "extras" has no security update, and the folder of
	// one that was removed stays there.
	f = rpmSystem(t, "fedora", "45", "Fedora Linux", true)
	f.put("var/cache/libdnf5/extras-0123456789abcdef/repodata/x-primary.xml.zck", "", now)
	f.put("var/cache/libdnf5/removed-0123456789abcdef/repodata/x-primary.xml.zck", "", now.Add(-90*24*time.Hour))
	f.put("var/cache/libdnf5/removed-0123456789abcdef/repodata/x-updateinfo.xml.zck", "", now)
	f.put("var/cache/libdnf5/updates-testing-0123456789abcdef/repodata/x-primary.xml.zck", "", now)
	d = f.read(nothing)
	f.expect(d, map[string]string{"machine/0/lists": "2026-12-29T10:00:00Z"})
	if d.Status != contract.StatusOK {
		t.Errorf("%s %v", d.Status, d.Messages)
	}
	f.put("var/cache/libdnf5/updates-0123456789abcdef/repodata/x-primary.xml.gz", "", now.Add(-10*24*time.Hour))
	if d = f.read(nothing); d.Status != contract.StatusPartial || !strings.Contains(fmt.Sprint(d.Messages), "10 days old") {
		t.Errorf("%s %v", d.Status, d.Messages)
	}
}

// An update that is held back or excluded is not "none".
func TestHeldBack(t *testing.T) {
	tone := func(d contract.Document) contract.Tone {
		v := d.Views[0]
		for i, c := range v.Columns {
			if c.ID == "updates" {
				return c.States[v.Rows[0][i]].Tone
			}
		}
		return ""
	}
	f := debian(t)
	f.answers[simulate] = "0 upgraded, 0 newly installed, 0 to remove and 3 not upgraded.\n"
	d := f.read(nothing)
	f.expect(d, map[string]string{"machine/0/updates": "None to install, 3 held back", "machine/0/held": "3"})
	if got := tone(d); got != contract.ToneNeutral {
		t.Errorf("unexpected tone: %s", got)
	}

	f = rpmSystem(t, "almalinux\nID_LIKE=\"rhel centos fedora\"", "10", "AlmaLinux", false)
	f.answers[dnf4+allowed4+repoquery] = f.answers[dnf4+repoquery]
	f.answers[dnf4+repoquery] = ""
	d = f.read(nothing)
	f.expect(d, map[string]string{"machine/0/updates": "None to install, 31 held back", "machine/0/held": "31"})
	if got := tone(d); got != contract.ToneNeutral {
		t.Errorf("unexpected tone: %s", got)
	}
}

func TestAlmaLinuxAndFedora(t *testing.T) {
	f := rpmSystem(t, "almalinux\nID_LIKE=\"rhel centos fedora\"", "10", "AlmaLinux", false)
	d := f.read(nothing)
	if d.Status != contract.StatusOK {
		t.Errorf("unexpected status: %s %v", d.Status, d.Messages)
	}
	f.expect(d, map[string]string{
		"machine/0/updates": "31, of which 27 for security", "machine/0/lists": "2026-12-29T10:00:00Z",
		"updates/0/package": "curl.x86_64", "updates/0/installed": "8.12.1-6.el10", "updates/0/available": "8.12.1-9.el10_3", "updates/0/origin": "baseos",
	})
	f = rpmSystem(t, "fedora", "45", "Fedora Linux", true)
	d = f.read(nothing)
	f.expect(d, map[string]string{
		"machine/0/updates": "45, of which 20 for security",
		"updates/0/package": "audit-libs.x86_64", "updates/0/security": "Not marked as such", "updates/0/installed": "4.2.1-2.fc45", "updates/0/available": "4.2.2-2.fc45",
	})
}

func TestNothingToDo(t *testing.T) {
	f := debian(t)
	f.answers[failed] = ""
	f.answers[simulate] = "Calculating upgrade...\n0 upgraded, 0 newly installed, 0 to remove and 0 not upgraded.\n"
	d := f.read(nothing)
	if d.Status != contract.StatusOK || len(d.Views[1].Rows) != 0 || len(d.Views[2].Rows) != 0 {
		t.Errorf("unexpected document: %+v", d)
	}
	f.expect(d, map[string]string{"machine/0/updates": "None", "machine/0/services": "None"})
	tone := func(d contract.Document) contract.Tone {
		for _, c := range d.Views[0].Columns {
			if c.ID == "updates" {
				return c.States["none"].Tone
			}
		}
		return ""
	}
	if got := tone(d); got != contract.ToneGood {
		t.Errorf("no update waits: %q", got)
	}
	// "None" is worth little when the lists are old.
	f.put("var/lib/apt/lists/a_InRelease", "Date: Mon, 09 Nov 2026 21:18:05 UTC\n", now)
	d = f.read(nothing)
	f.expect(d, map[string]string{"machine/0/updates": "None"})
	if got := tone(d); got != contract.ToneNeutral {
		t.Errorf("no update waits in old lists: %q", got)
	}
}

// What is not known is never shown as "none".
func TestUnknown(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*fake)
		view   string // that must be missing
		says   string
	}{
		"other system":        {func(f *fake) { f.put("etc/os-release", "ID=arch\n", now) }, "updates", "not read: only those of Debian"},
		"updated as an image": {func(f *fake) { f.put("etc/os-release", "ID=fedora\n", now); f.put("run/ostree-booted", "", now) }, "updates", "not read"},
		"no os-release":       {func(f *fake) { _ = os.Remove(filepath.Join(f.root, "etc/os-release")) }, "updates", "/etc/os-release"},
		"no lists":            {func(f *fake) { _ = os.RemoveAll(filepath.Join(f.root, "var/lib/apt/lists")) }, "updates", "no list of packages yet"},
		"no dnf lists":        {func(f *fake) { f.put("etc/os-release", "ID=fedora\n", now) }, "updates", "no list of packages yet"},
		"old lists":           {func(f *fake) { f.put("var/lib/apt/lists/a_InRelease", "Date: Mon, 09 Nov 2026 21:18:05 UTC\n", now) }, "", "38 days old"},
		"apt fails":           {func(f *fake) { f.answers[simulate] = "!" + strings.Repeat("x", 100) }, "updates", "does not give the updates"},
		"apt has no security update": {func(f *fake) {
			f.answers[simulate] = recorded(f.t, "apt-ubuntu-24.04.txt")
			delete(f.answers, corrected)
		}, "updates", "does not give the updates"},
		"apt is missing": {func(f *fake) { delete(f.answers, simulate) }, "updates", "does not give the updates"},
		"apt cut short":  {func(f *fake) { f.answers[simulate] = f.answers[simulate][:900] }, "updates", "does not give the updates"},
		"apt has another form": {func(f *fake) {
			f.answers[simulate] = strings.Replace(f.answers[simulate], "Inst libzstd1 [", "Inst libzstd1 from [", 1)
		}, "updates", "does not give the updates"},
		"a line of apt is lost": {func(f *fake) {
			f.answers[simulate] = strings.Replace(f.answers[simulate], "Inst libzstd1", "Put libzstd1", 1)
		}, "updates", "does not give the updates"},
		"no systemd":              {func(f *fake) { delete(f.answers, manager) }, "services", "systemd does not answer"},
		"no list of failures":     {func(f *fake) { f.answers[failed] = "!x" }, "services", "systemd does not answer"},
		"systemd in another form": {func(f *fake) { f.answers[manager] = "{}" }, "services", "systemd does not answer"},
		"no disks":                {func(f *fake) { _ = os.Remove(filepath.Join(f.root, "proc/self/mountinfo")) }, "disks", "list of the disks"},
	} {
		t.Run(name, func(t *testing.T) {
			f := debian(t)
			c.change(f)
			d := f.read(nothing)
			if d.Status != contract.StatusPartial {
				t.Errorf("status %s", d.Status)
			}
			if c.view != "" && slices.Contains(views(d), c.view) {
				t.Errorf("the table %s is shown", c.view)
			}
			if !strings.Contains(fmt.Sprint(d.Messages), c.says) {
				t.Errorf("%q is missing from %v", c.says, d.Messages)
			}
			if c.view == "updates" && cell(t, d, "machine", 0, "updates") != "" || c.view == "services" && cell(t, d, "machine", 0, "services") != "" {
				t.Error("an unknown number is given")
			}
		})
	}
}

// apt and dnf work without what they cannot read, and then forget updates.
func TestClosedSettings(t *testing.T) {
	const denied = " (13: Permission denied)\n"
	const none = "0 upgraded, 0 newly installed, 0 to remove and 0 not upgraded.\n"
	unread := "W: Unable to read /etc/apt/sources.list.d/lab.sources - open" + denied
	for name, c := range map[string]struct{ out, said, says string }{
		"a repository": {none, unread, "read /etc/apt/sources.list.d/lab.sources, so"},
		"a folder":     {none, "W: Unable to read /etc/apt/sources.list.d/ - opendir" + denied, "read /etc/apt/sources.list.d/, so"},
		"everything": {none, "W: Unable to read /etc/apt/apt.conf.d/ - DirectoryExists" + denied + "W: Unable to read /etc/apt/sources.list - RealFileExists" + denied,
			"read /etc/apt/apt.conf.d/, /etc/apt/sources.list, so"},
		"a list": {"!", "E: Could not open file /var/lib/apt/lists/x_Packages.lz4 - open" + denied + "E: Problem opening /var/lib/apt/lists/x_Packages.lz4\n",
			"read /var/lib/apt/lists/x_Packages.lz4, so"},
		"the date of a list":     {"!", "E: can not open /var/lib/apt/lists/x_InRelease - fopen" + denied, "read /var/lib/apt/lists/x_InRelease, so"},
		"the installed packages": {"!", "E: flAbsPath on /var/lib/dpkg/status failed - realpath" + denied, "read /var/lib/dpkg/status, so"},
		"many":                   {none, strings.Repeat(unread, 2) + strings.ReplaceAll("W: Unable to read /1 - open|W: Unable to read /2 - open|W: Unable to read /3 - open|W: Unable to read /4 - open|W: Unable to read /5 - open|W: Unable to read /6 - open|", "|", denied), "/3, /4 and 2 others, so"},
	} {
		f := debian(t)
		f.answers[simulate], f.said = c.out, c.said
		if c.out == "!" {
			f.answers[simulate] = "!x"
		}
		d := f.read(nothing)
		if d.Status != contract.StatusPartial || slices.Contains(views(d), "updates") || cell(t, d, "machine", 0, "updates") != "" || !strings.Contains(fmt.Sprint(d.Messages), c.says) {
			t.Errorf("%s: %s %v", name, d.Status, d.Messages)
		}
	}

	// Root gets this warning too, and the same updates.
	f := debian(t)
	f.said = "W: Target Packages (main/binary-amd64/Packages) is configured multiple times in /etc/apt/sources.list:1 and /etc/apt/sources.list.d/twice.sources:1\n"
	if d := f.read(nothing); d.Status != contract.StatusOK || cell(t, d, "machine", 0, "updates") != "5, of which 5 for security" {
		t.Errorf("a harmless warning hides the updates: %v", d.Messages)
	}
}

// Of these, neither apt nor dnf 4 says anything.
func TestClosedWithoutAWord(t *testing.T) {
	if os.Getuid() <= 0 { // -1 on Windows, where a mode closes nothing
		t.Skip("nothing can be closed to this user")
	}
	alma := func(t *testing.T) *fake {
		f := rpmSystem(t, "almalinux\nID_LIKE=\"rhel centos fedora\"", "10", "AlmaLinux", false)
		f.put("etc/yum.repos.d/almalinux-baseos.repo", "", now)
		return f
	}
	for path, machine := range map[string]func(*testing.T) *fake{
		"/var/lib/apt/lists": debian, "/var/lib/apt": debian,
		"/etc/yum.repos.d/almalinux-baseos.repo": alma, "/etc/yum.repos.d": alma, "/var/cache/dnf": alma, "/var/cache/dnf/baseos-0123456789abcdef": alma,
	} {
		f := machine(t)
		m, full := f.module(nothing), filepath.Join(f.root, path)
		if d := check(t, m.Read(t.Context())); d.Status != contract.StatusOK {
			t.Fatalf("%s: %v", path, d.Messages)
		}
		info, err := os.Stat(full)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(full, 0); err != nil {
			t.Fatal(err)
		}
		d := check(t, m.Read(t.Context()))
		if err := os.Chmod(full, info.Mode()); err != nil {
			t.Fatal(err)
		}
		if d.Status != contract.StatusPartial || cell(t, d, "machine", 0, "updates") != "" || !strings.Contains(fmt.Sprint(d.Messages), "read "+path+", so") {
			t.Errorf("%s: %s %v", path, d.Status, d.Messages)
		}
		// Opened again, the next reading counts at once.
		if d := check(t, m.Read(t.Context())); d.Status != contract.StatusOK {
			t.Errorf("%s: still %v", path, d.Messages)
		}
	}
}

// A machine without a battery for its clock starts in 1970: seen with the
// system of the Raspberry Pi, whose systemd said 10 seconds after midnight.
func TestStarted(t *testing.T) {
	hour := now.Add(-time.Hour).UTC().Format(time.RFC3339)
	for name, c := range map[string]struct {
		answer string
		uptime time.Duration
		at     time.Time
		want   string
	}{
		"a right clock":               {"@1798537946\nUserspaceTimestampMonotonic=9500000", time.Hour, now, "2026-12-29T09:52:26Z"},
		"1970":                        {"@10\nUserspaceTimestampMonotonic=9500000", time.Hour + 9500*time.Millisecond, now, hour},
		"the first second of 1970":    {"@0\nUserspaceTimestampMonotonic=500000", time.Hour + 500*time.Millisecond, now, hour},
		"a clock with a flat battery": {"@946684805\nUserspaceTimestampMonotonic=5000000", time.Hour + 5*time.Second, now, hour},
		"still 1970":                  {"@10\nUserspaceTimestampMonotonic=9500000", time.Hour, time.Unix(3610, 0), "unknown"},
		"no uptime":                   {"@10\nUserspaceTimestampMonotonic=9500000", 0, now, "unknown"},
		"no microseconds":             {"@10", time.Hour, now, "unknown"},
		"zero microseconds":           {"\nUserspaceTimestampMonotonic=0", time.Hour, now, "unknown"},
		"after now":                   {"@10\nUserspaceTimestampMonotonic=9223372036854775807", time.Hour, now, "unknown"},
		"not a number":                {"@10\nUserspaceTimestampMonotonic=9.5s", time.Hour, now, "unknown"},
	} {
		t.Run(name, func(t *testing.T) {
			f := debian(t)
			f.answers[manager] = "Version=257\nUserspaceTimestamp=" + c.answer + "\n"
			f.uptime = c.uptime
			r := f.module(nothing)
			r.Now = func() time.Time { return c.at }
			var m machine
			if err := r.systemd(t.Context(), &m); err != nil {
				t.Fatal(err)
			}
			got := "unknown"
			if !m.started.IsZero() {
				got = m.started.UTC().Format(time.RFC3339)
			}
			if got != c.want {
				t.Errorf("%s instead of %s", got, c.want)
			}
		})
	}
}

func TestRestart(t *testing.T) {
	for _, c := range []struct {
		running   string
		installed []string
		flag      bool
		want      string
	}{
		{"6.12.57+deb13-amd64", []string{"6.12.57+deb13-amd64", "6.12.63+deb13-amd64"}, false, "kernel"},
		{"6.12.63+deb13-amd64", []string{"6.12.57+deb13-amd64", "6.12.63+deb13-amd64"}, false, "no"},
		{"6.12.63+deb13-amd64", []string{"6.12.63+deb13-amd64", "6.12.73+deb13-cloud-amd64"}, false, "no"},
		{"6.1.0-9-amd64", []string{"6.1.0-9-amd64", "6.1.0-41-amd64"}, false, "kernel"},
		{"6.8.0-90-generic", []string{"6.8.0-90-generic", "6.8.0-100-lowlatency"}, false, "no"},
		{"6.12.0-124.el10.x86_64", []string{"6.12.0-124.el10.x86_64", "6.12.0-124.8.1.el10_1.x86_64"}, false, "kernel"},
		{"6.12.0-124.8.1.el10_1.x86_64", []string{"6.12.0-124.el10.x86_64", "6.12.0-124.8.1.el10_1.x86_64", "6.12.0-200.el10.x86_64+rt"}, false, "no"},
		{"7.0.4-300.fc45.x86_64", []string{"7.0.4-300.fc45.x86_64", "7.0.10-300.fc45.x86_64", "0-rescue-0123456789abcdef"}, false, "kernel"},
		{"6.14.11-4-pve", []string{"6.14.11-4-pve", "6.17.2-1-pve"}, false, "kernel"},
		// ARM. A Raspberry Pi holds a kernel for each of its models, and starts one.
		{"6.12.57+deb13-arm64", []string{"6.12.57+deb13-arm64", "6.12.63+deb13-arm64", "6.12.73+deb13-cloud-arm64"}, false, "kernel"},
		{"6.18.51+rpt-rpi-v8", []string{"6.18.51+rpt-rpi-2712", "6.18.51+rpt-rpi-v8", "6.18.65+rpt-rpi-2712", "6.18.65+rpt-rpi-v8"}, false, "kernel"},
		{"6.18.65+rpt-rpi-2712", []string{"6.18.51+rpt-rpi-2712", "6.18.51+rpt-rpi-v8", "6.18.65+rpt-rpi-2712", "6.18.65+rpt-rpi-v8"}, false, "no"},
		{"6.8.0-1030-raspi", []string{"6.8.0-1030-raspi", "6.8.0-1043-raspi"}, false, "kernel"},
		{"6.12.0-124.el10.aarch64", []string{"6.12.0-124.el10.aarch64", "6.12.0-124.8.1.el10_1.aarch64"}, false, "kernel"},
		{"6.12.0-124.8.1.el10_1.aarch64", []string{"6.12.0-124.8.1.el10_1.aarch64", "6.12.0-200.el10.aarch64+64k"}, false, "no"},
		{"6.12.57+deb13-amd64", []string{"6.12.57+deb13-amd64"}, true, "asked"},
		// The kernel of a container is that of its host.
		{"6.14.11-4-pve", nil, false, ""},
		{"6.14.11-4-pve", []string{"6.12.63+deb13-amd64"}, false, ""},
		{"6.14.11-4-pve", nil, true, "asked"},
		{"", nil, false, ""},
	} {
		f := &fake{t: t, root: t.TempDir()}
		for _, k := range c.installed {
			f.put("boot/vmlinuz-"+k, "", now)
		}
		if c.flag {
			f.put("run/reboot-required", "", now)
		}
		if got := f.module(nothing).restart(c.running); got != c.want {
			t.Errorf("%s with %v: %q instead of %q", c.running, c.installed, got, c.want)
		}
	}
}

// Only root enters /boot on a hardened machine: the packages say the same.
func TestRestartFromPackages(t *testing.T) {
	f := &fake{t: t, root: t.TempDir()}
	list := func(name, kernel string) {
		f.put("var/lib/dpkg/info/"+name+".list", "/.\n/boot\n/boot/System.map-"+kernel+"\n/boot/vmlinuz-"+kernel+"\n/usr/lib/modules/"+kernel+"\n", now)
	}
	want := func(running, state string) {
		t.Helper()
		if got := f.module(nothing).restart(running); got != state {
			t.Errorf("%s: %q instead of %q", running, got, state)
		}
	}
	want("6.12.57+deb13-amd64", "")
	list("linux-image-6.12.57+deb13-amd64", "6.12.57+deb13-amd64")
	want("6.12.57+deb13-amd64", "no")
	want("6.12.48+deb13-amd64", "")
	// Removed, not purged: the kernel is no longer there.
	f.put("var/lib/dpkg/info/linux-image-6.12.63+deb13-amd64.list", "/etc\n/etc/kernel\n", now)
	want("6.12.57+deb13-amd64", "no")
	list("linux-image-6.12.73+deb13-amd64", "6.12.73+deb13-amd64")
	want("6.12.57+deb13-amd64", "kernel")
	list("proxmox-kernel-6.14.11-4-pve-signed", "6.14.11-4-pve")
	want("6.14.11-4-pve", "no")
	list("proxmox-kernel-6.17.2-1-pve-signed", "6.17.2-1-pve")
	want("6.14.11-4-pve", "kernel")
}

func TestCompareVersions(t *testing.T) {
	// From the tests of RPM, tests/rpmvercmp.at.
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"1.0", "1.0", 0}, {"1.0", "2.0", -1}, {"2.0.1", "2.0", 1}, {"2.0.1a", "2.0.1", 1}, {"5.5p1", "5.5p2", -1}, {"5.5p10", "5.5p1", 1},
		{"10xyz", "10.1xyz", -1}, {"xyz10", "xyz10.1", -1}, {"xyz.4", "8", -1}, {"5.5p2", "5.6p1", -1}, {"6.0.rc1", "6.0", 1},
		{"10b2", "10a1", 1}, {"1.0aa", "1.0a", 1}, {"10.0001", "10.0039", -1}, {"10.0001", "10.1", 0}, {"4.999.9", "5.0", -1},
		{"20101121", "20101122", -1}, {"2_0", "2.0", 0}, {"1.0~rc1", "1.0", -1}, {"1.0~rc1", "1.0~rc2", -1}, {"1.0~rc1~git123", "1.0~rc1", -1},
	} {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("%s and %s: %d", c.a, c.b, got)
		}
		if got := compareVersions(c.b, c.a); got != -c.want {
			t.Errorf("%s and %s: %d", c.b, c.a, got)
		}
	}
}

func TestDisks(t *testing.T) {
	f := debian(t)
	f.put("proc/self/mountinfo", strings.Join([]string{
		"28 29 253:16 /shared /a/part rw - xfs /dev/vdb rw", // one of its folders, elsewhere
		"29 1 253:0 / / rw shared:1 - ext4 /dev/vda1 rw",
		"43 29 253:49 / /faulty rw - ext4 /dev/vdg rw",
		"44 29 253:50 / /gone rw - ext4 /dev/vdh rw",
		"30 29 253:0 /var/log /var/log rw shared:1 - ext4 /dev/vda1 rw", // the same one again
		`31 29 253:16 / /srv/my\040files rw - xfs /dev/vdb rw`,
		"32 29 0:25 / /run rw shared:4 - tmpfs tmpfs rw",
		"33 29 0:60 / /mnt/nas rw - nfs4 192.0.2.5:/files rw",
		"34 29 7:1 / /snap/core/1 ro - squashfs /dev/loop1 ro",
		"35 29 0:40 /@data /data rw - btrfs /dev/vdc rw",
		"36 29 0:40 /@old /data/old rw - btrfs /dev/vdc rw",
		"37 29 253:32 / /secret/disk rw - ext4 /dev/vdd rw",
		"38 29 253:48 / /covered rw - ext4 /dev/vde rw",
		"39 38 0:61 / /covered rw - tmpfs tmpfs rw",
		"40 29 254:0 /containers/hosts /etc/hosts rw - ext4 /dev/vdf rw",
		"41 29 0:25 /systemd/inaccessible/dir /home ro - tmpfs tmpfs rw",
		"42 29 253:33 / /boot/efi rw - vfat /dev/vda15 rw",
		"cut",
	}, "\n"), now)
	f.spaces["/a/part"] = Space{Size: 10, Free: 10, Available: 10, Device: "253:16", Folder: true}
	f.spaces["/srv/my files"] = Space{Size: 10, Inodes: 200, FreeInodes: 1, Free: 10, Available: 10, Device: "253:16", Folder: true}
	f.spaces["/data"] = Space{Size: 3, Free: 1, Available: 1, Device: "0:41", Folder: true}
	f.spaces["/etc/hosts"] = Space{Size: 3, Free: 1, Available: 1, Device: "254:0"}
	d := f.read(nothing)
	v := d.Views[3]
	var got []string
	for _, r := range v.Rows {
		got = append(got, r[0]+" "+r[1])
	}
	if strings.Join(got, ", ") != "/ 64, /boot/efi , /data 67, /faulty , /secret/disk , /srv/my files 0" {
		t.Errorf("unexpected disks: %v", got)
	}
	f.expect(d, map[string]string{"disks/1/free": "", "disks/1/size": "", "disks/1/type": "vfat", "disks/3/free": "", "disks/4/free": "", "disks/4/size": "",
		"disks/2/inodes": "", "disks/5/inodes": "100"})
	if says := fmt.Sprint(d.Messages); d.Status != contract.StatusPartial || !strings.Contains(says, "reach /secret/disk,") || !strings.Contains(says, "space of /faulty.") || strings.Contains(says, "/gone") || !strings.Contains(says, "hides /home") || strings.Contains(says, "covered") || strings.Contains(says, "/boot") {
		t.Errorf("unexpected messages: %v", says)
	}

	// The partition that starts the machine is often closed on purpose.
	f = debian(t)
	f.put("proc/self/mountinfo", "29 1 253:0 / / rw shared:1 - ext4 /dev/vda1 rw\n42 29 253:15 / /boot/efi rw - vfat /dev/vda15 rw\n", now)
	d = f.read(nothing)
	if d.Status != contract.StatusOK || len(d.Messages) != 0 {
		t.Errorf("a closed /boot is a problem: %v", d.Messages)
	}
	f.expect(d, map[string]string{"disks/1/folder": "/boot/efi", "disks/1/used": "", "disks/1/size": ""})
}

// certified makes a certificate, and the key that goes with it.
// The cards that the network knows are those of a driver, what stands on them,
// and what a container got from its host.
func TestCards(t *testing.T) {
	type card struct {
		kind, mac string
		other     bool // its other end is elsewhere
		more      string
	}
	const first, second, third = "00:00:5e:00:53:01", "00:00:5e:00:53:02", "00:00:5e:00:53:03"
	// Left out everywhere. The last one has the same address on every machine.
	inside := map[string]card{
		"lo":      {"772", "00:00:00:00:00:00", false, ""},
		"docker0": {"1", "00:00:5e:00:53:a0", false, "lower_veth0/x"},
		"veth0":   {"1", "00:00:5e:00:53:a1", true, "master/x"},
		"wg0":     {"65534", "", false, ""},
		"cali0":   {"1", "ee:ee:ee:ee:ee:ee", true, "master/x"},
	}
	for name, c := range map[string]struct {
		container bool
		cards     map[string]card
		want      []string
	}{
		"none": {false, nil, []string{}},
		"two": {false, map[string]card{"eth0": {"1", strings.ToUpper(first), false, "device/x"}, "wlan0": {"1", second, false, "device/x"}},
			[]string{first, second}},
		// Both ends of a group say its address. A bridge can have its own, which
		// is then the one that the network sees.
		"bridge": {false, map[string]card{"bond0": {"1", first, false, "lower_eth0/x lower_eth1/x"}, "br0": {"1", third, false, "lower_bond0/x"},
			"eth0": {"1", first, false, "device/x"}, "eth1": {"1", first, false, "device/x"}}, []string{first, third}},
		"without address": {false, map[string]card{"eth0": {"1", "00:00:00:00:00:00", false, "device/x"}, "eth1": {"1", "", false, "device/x"}}, []string{}},
		"container":       {true, map[string]card{"eth0": {"1", first, true, ""}}, []string{first}},
		"no container":    {false, map[string]card{"eth0": {"1", first, true, ""}}, []string{}},
	} {
		f := debian(t)
		if c.container {
			f.put("run/systemd/container", "lxc", now)
		}
		f.put("sys/class/net/bonding_masters", "", now)
		all := maps.Clone(inside)
		maps.Copy(all, c.cards)
		for id, one := range all {
			folder := "sys/class/net/" + id + "/"
			link := "2\n"
			if one.other {
				link = "7\n"
			}
			for file, text := range map[string]string{"type": one.kind + "\n", "address": one.mac + "\n", "ifindex": "2\n", "iflink": link} {
				f.put(folder+file, text, now)
			}
			for more := range strings.FieldsSeq(one.more) {
				f.put(folder+more, "", now)
			}
		}
		if got := f.read("").Views[0].Device.MACs; len(got) != 1 || !slices.Equal(got[0], c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func certified(t *testing.T, name string, from, until time.Time) (cert, key []byte) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name, "www." + name}, NotBefore: from, NotAfter: until}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw})
}

func TestCertificates(t *testing.T) {
	const day = 24 * time.Hour
	f := debian(t)
	for name, c := range map[string]struct{ from, until time.Duration }{
		"old": {-90 * day, -day}, "soon": {-70 * day, 20 * day}, "year": {-340 * day, 25 * day}, "good": {-60 * day, 30 * day},
		"short": {-30 * day, 15 * day}, "future": {day, 90 * day},
	} {
		cert, key := certified(t, name+".example.org", now.Add(c.from), now.Add(c.until))
		f.put("etc/ssl/"+name+".pem", string(key)+string(cert), now)
	}
	f.put("etc/ssl/broken.pem", "not a certificate", now)
	cert, key := certified(t, "served.example.org", now.Add(-time.Hour), now.Add(60*day))
	pair, err := tls.X509KeyPair(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{pair}})
	if err != nil {
		t.Fatal(err)
	}
	conns := make(chan struct{}, 10)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			conns <- struct{}{}
			go func() { _ = c.(*tls.Conn).Handshake(); _ = c.Close() }()
		}
	}()
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = closed.Close()
	served, dead := l.Addr().String(), closed.Addr().String()

	m := f.module(fmt.Sprintf(`{"certificates": ["/etc/ssl/*.pem", "/etc/none/*.crt", "/etc/none.crt", %q, %q]}`, served, dead))
	d := check(t, m.Read(t.Context()))
	got := map[string]string{}
	var order []string
	for i, r := range d.Views[4].Rows {
		got[r[0]] = cell(t, d, "certificates", i, "state")
		order = append(order, r[0])
	}
	want := map[string]string{"/etc/ssl/old.pem": "Expired", "/etc/ssl/soon.pem": "Expires soon", "/etc/ssl/year.pem": "Expires soon", "/etc/ssl/good.pem": "Valid",
		"/etc/ssl/short.pem": "Valid", "/etc/ssl/future.pem": "Not valid yet", "/etc/ssl/broken.pem": "Could not be read", "/etc/none.crt": "Could not be read",
		served: "Valid", dead: "Could not be read"}
	if !maps.Equal(got, want) {
		t.Errorf("unexpected states: %v", got)
	}
	if order[3] != "/etc/ssl/old.pem" || order[4] != "/etc/ssl/short.pem" {
		t.Errorf("unexpected order: %v", order)
	}
	f.expect(d, map[string]string{"certificates/3/names": "old.example.org, www.old.example.org"})
	says := fmt.Sprint(d.Messages)
	for _, part := range []string{"broken.pem does not hold", "/etc/none.crt does not exist", "No certificate is found at /etc/none/*.crt", dead + " does not give"} {
		if !strings.Contains(says, part) {
			t.Errorf("%q is missing from %s", part, says)
		}
	}
	if strings.Contains(fmt.Sprint(d), "PRIVATE") {
		t.Error("a key left the machine")
	}
	// The service is not asked again at each reading.
	check(t, m.Read(t.Context()))
	if len(conns) != 1 {
		t.Errorf("%d connections", len(conns))
	}
}

// Old services, and those that ask for a certificate of ours and hang up,
// have one that expires like the others.
func TestCertificateOfDifficultServices(t *testing.T) {
	cert, key := certified(t, "served.example.org", now.Add(-time.Hour), now.Add(60*24*time.Hour))
	pair, err := tls.X509KeyPair(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]*tls.Config{
		"asks for a certificate": {MinVersion: tls.VersionTLS12, MaxVersion: tls.VersionTLS12, ClientAuth: tls.RequireAnyClientCert},
		"the same with TLS 1.3":  {MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAnyClientCert},
		"TLS 1.0":                {MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS10}, // #nosec G402
	} {
		c.Certificates = []tls.Certificate{pair}
		l, err := tls.Listen("tcp", "127.0.0.1:0", c)
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			for {
				one, err := l.Accept()
				if err != nil {
					return
				}
				_ = one.(*tls.Conn).Handshake()
				_ = one.Close()
			}
		}()
		got, err := servedCertificate(t.Context(), l.Addr().String())
		if err != nil || got.state(now) != "valid" {
			t.Errorf("%s: %+v %v", name, got, err)
		}
		_ = l.Close()
	}
}

func TestSettings(t *testing.T) {
	for _, bad := range []string{`{"certificates": ["relative.pem"]}`, `{"certificates": ["example.org"]}`, `{"certificates": [":443"]}`,
		`{"certificates": ["/etc/[.pem"]}`, `{"certificats": []}`, `{"certificates": [""]}`} {
		if _, err := New(json.RawMessage(bad)); err == nil {
			t.Errorf("%s is accepted", bad)
		}
	}
	m, err := New(nil)
	if err != nil || strings.Join(m.(*reader).certificates, " ") != "/etc/faraman/*.crt" {
		t.Errorf("unexpected module: %+v %v", m, err)
	}
}

// The packages are counted again only when something changed.
func TestCountIsKept(t *testing.T) {
	f := debian(t)
	m := f.module(nothing)
	counted := func() (n int) {
		check(t, m.Read(t.Context()))
		for _, a := range f.asked {
			if a == "apt-get" {
				n++
			}
		}
		return n
	}
	for range 2 {
		if n := counted(); n != 1 {
			t.Errorf("%d counts without a reason", n)
		}
	}
	f.put("var/lib/dpkg/status", "", now.Add(time.Minute))
	if n := counted(); n != 2 {
		t.Errorf("%d counts after an update", n)
	}
}

// A slow machine shows the rest at once, and the updates later.
func TestSlowCount(t *testing.T) {
	u := updates{patience: countPatience}
	free := make(chan struct{})
	read := func(context.Context) count { <-free; return count{held: 7} }
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if c := u.get(ctx, "a", now, read); c != nil {
		t.Errorf("an answer too soon: %+v", c)
	}
	close(free)
	if c := u.get(t.Context(), "a", now, read); c == nil || c.held != 7 {
		t.Errorf("no answer: %+v", c)
	}
	if c := u.get(t.Context(), "b", now, func(context.Context) count { panic("made up") }); c.err == nil {
		t.Error("a crash was not noticed")
	}
	if c := u.get(t.Context(), "b", now.Add(time.Minute), read); c.err == nil {
		t.Error("a failure is tried again at once")
	}
	if c := u.get(t.Context(), "b", now.Add(10*time.Minute), read); c.err != nil {
		t.Error("a failure is never tried again")
	}
}

// A check waits for the count: nobody would read its second answer.
func TestPrepare(t *testing.T) {
	m := debian(t).module(nothing)
	run := m.Run
	m.Run = func(ctx context.Context, name string, args ...string) ([]byte, []byte, int, error) {
		if name == "apt-get" {
			time.Sleep(50 * time.Millisecond)
		}
		return run(ctx, name, args...)
	}
	m.updates.patience = time.Millisecond
	if d := check(t, m.Read(t.Context())); d.Status != contract.StatusPartial || !strings.Contains(fmt.Sprint(d.Messages), "being counted") {
		t.Errorf("the first reading waits: %s %v", d.Status, d.Messages)
	}
	m.Prepare(t.Context())
	if d := check(t, m.Read(t.Context())); d.Status != contract.StatusOK {
		t.Errorf("%s %v", d.Status, d.Messages)
	}
	if m.updates.patience != countPatience {
		t.Error("the next readings would wait as well")
	}
}

func FuzzAnswers(f *testing.F) {
	for _, name := range []string{"apt-debian-13.txt", "apt-ubuntu-24.04.txt", "dnf-fedora-45-upgrades.txt", "dnf-fedora-45-security.txt", "dnf-almalinux-10-security.txt", "failed-257.txt", "os-release-debian-13"} {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Add([]byte(`31 29 253:16 / /srv/my\040files rw - xfs /dev/vdb rw`))
	f.Fuzz(func(t *testing.T, b []byte) {
		c := parseApt(b)
		aptClosed(b)
		_ = parseUpdateinfo(b, map[string]bool{})
		_ = parseAdvisories(b, map[string]bool{})
		for _, m := range parseMounts(b) {
			splitKernel(m.path)
			compareVersions(m.path, m.root)
		}
		_, _ = parseRPM(b)
		answers := map[string]string{manager: "Version=1\n", failed: string(b), simulate: string(b)}
		m := &reader{System: System{Root: t.TempDir(), Run: func(_ context.Context, name string, args ...string) ([]byte, []byte, int, error) {
			return []byte(answers[strings.Join(append([]string{name}, args...), " ")]), nil, 0, nil
		}}}
		var about machine
		_ = m.systemd(t.Context(), &about)
		d := contract.Document{ReadAt: now, Title: contract.Text{"en": "x"}, Status: contract.StatusOK, Views: []contract.View{machineView(&about, &c, nil, false, now), updatesView(c.list), servicesView(about.failed)}}
		check(t, d)
	})
}
