package linux

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MrThomish/faraman/internal/module"
)

type machine struct {
	name, system, kernel string
	restart              string // key of restartStates
	started              time.Time
	fullest              string // share of the disk that has the least room
	cards                []string
	// failed is nil when it is not known.
	failed []service
}

type service struct {
	name, description, reason string
	since                     time.Time
}

// release reads /etc/os-release, whose format is described in os-release(5).
func (r *reader) release() (map[string]string, error) {
	raw, err := r.readFile("/etc/os-release")
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for line := range strings.Lines(strings.ToValidUTF8(string(raw), "\uFFFD")) {
		name, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || strings.HasPrefix(name, "#") {
			continue
		}
		if n := len(value); n >= 2 && (value[0] == '"' || value[0] == '\'') && value[n-1] == value[0] {
			value = value[1 : n-1]
		}
		out[name] = unescape.Replace(value)
	}
	return out, nil
}

var unescape = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\$`, `$`, "\\`", "`")

// systemd asks when the system started, and which units failed. "systemctl
// show" is made for programs, unlike the other outputs of systemctl.
func (r *reader) systemd(ctx context.Context, m *machine) error {
	out, _, code, err := r.Run(ctx, "systemctl", "show", "--timestamp=unix", "--property=Version,UserspaceTimestamp,UserspaceTimestampMonotonic")
	if err != nil || code != 0 {
		return errors.Join(err, errors.New("systemctl failed"))
	}
	about := properties(out)
	if len(about) != 1 || about[0]["Version"] == "" {
		return errors.New("unknown answer")
	}
	m.started = r.start(about[0]["UserspaceTimestamp"], about[0]["UserspaceTimestampMonotonic"])

	out, _, code, err = r.Run(ctx, "systemctl", "show", "--timestamp=unix", "--state=failed",
		"--property=Id,Description,Result,StateChangeTimestamp", "*")
	if err != nil || code != 0 {
		return errors.Join(err, errors.New("systemctl failed"))
	}
	failed := []service{}
	for _, unit := range properties(out) {
		if unit["Id"] == "" {
			return errors.New("unknown answer")
		}
		s := service{name: unit["Id"], description: unit["Description"], since: timestamp(unit["StateChangeTimestamp"]), reason: "other"}
		if _, ok := reasons[unit["Result"]]; ok {
			s.reason = unit["Result"]
		}
		if s.description == s.name {
			s.description = "" // systemd repeats the name when there is none
		}
		failed = append(failed, s)
	}
	slices.SortFunc(failed, func(a, b service) int { return strings.Compare(a.name, b.name) })
	m.failed = failed
	return nil
}

// possible is older than any true answer: systemd writes times in this form since
// its version 251, of May 2022.
var possible = time.Date(2022, 1, 1, 0, 0, 0, 0, time.UTC)

// start tells when systemd started. Without a battery for its clock, as on most
// Raspberry Pi, a machine starts in 1970 and gets the time from the network a
// moment later, but systemd keeps the first one. How long ago it was is right:
// systemd also gives the microseconds since the start of the kernel.
func (r *reader) start(clock, sinceKernel string) time.Time {
	t := timestamp(clock)
	if !t.Before(possible) {
		return t
	}
	after, err := strconv.ParseInt(sinceKernel, 10, 64)
	if err != nil || after <= 0 {
		return time.Time{}
	}
	up, err := r.Uptime()
	if err != nil || after > up.Microseconds() {
		return time.Time{}
	}
	t = r.Now().Add(time.Duration(after)*time.Microsecond - up).Round(time.Second)
	if t.Before(possible) {
		return time.Time{} // the clock is still wrong
	}
	return t
}

// properties reads blocks of NAME=VALUE lines separated by an empty line.
func properties(out []byte) (blocks []map[string]string) {
	var block map[string]string
	lines := bufio.NewScanner(bytes.NewReader(bytes.ToValidUTF8(out, []byte("\uFFFD"))))
	for lines.Scan() {
		name, value, ok := strings.Cut(lines.Text(), "=")
		if !ok {
			block = nil
			continue
		}
		if block == nil {
			block = map[string]string{}
			blocks = append(blocks, block)
		}
		block[name] = value
	}
	return blocks
}

// timestamp reads the form "@1798537946", which is empty for "never".
func timestamp(s string) time.Time {
	t, ok := module.UnixTime(strings.TrimPrefix(s, "@"))
	if !ok || t.Unix() == 0 {
		return time.Time{}
	}
	return t
}

// restart tells whether something is known to wait for a restart: a newer
// kernel, or the file that packages of Debian and Ubuntu create for this.
func (r *reader) restart(running string) string {
	if asked, _ := r.exists("/run/reboot-required"); asked {
		return "asked"
	}
	var kernels []string
	for _, path := range r.glob(kernelFile + "*") {
		kernels = append(kernels, strings.TrimPrefix(filepath.Base(path), "vmlinuz-"))
	}
	if state := newerKernel(running, kernels); state != "" {
		return state
	}
	// On a hardened machine, only root can enter /boot. The list of the files of
	// each package says the same on Debian, Ubuntu and Proxmox VE.
	return newerKernel(running, r.packagedKernels())
}

const kernelFile = "/boot/vmlinuz-"

func newerKernel(running string, installed []string) string {
	version, flavour := splitKernel(running)
	found, newer := false, false
	for _, one := range installed {
		v, f := splitKernel(one)
		if f != flavour {
			continue // for example "cloud", which is another choice
		}
		found = found || v == version
		newer = newer || compareVersions(v, version) > 0
	}
	switch {
	case newer && found:
		return "kernel"
	case found:
		return "no"
	}
	// A container, or a system that keeps its kernels elsewhere.
	return ""
}

// packagedKernels reads the lists that dpkg keeps. That of a package that was
// removed but not purged only names its settings, so not its kernel.
func (r *reader) packagedKernels() (kernels []string) {
	for _, pattern := range []string{"linux-image-*.list", "*-kernel-*.list"} {
		for _, path := range r.glob("/var/lib/dpkg/info/" + pattern) {
			raw, err := os.ReadFile(path) // #nosec G304 -- fixed folder
			if err != nil {
				continue
			}
			for line := range strings.Lines(string(raw)) {
				if one, ok := strings.CutPrefix(strings.TrimSpace(line), kernelFile); ok {
					kernels = append(kernels, one)
				}
			}
		}
	}
	return kernels
}

// kernelVersion is the part of a release that holds the version. What comes
// after is the flavour: "6.12.57+deb13-cloud-amd64", "6.8.0-90-generic",
// "6.12.0-124.8.1.el10_1.x86_64+rt".
var kernelVersion = regexp.MustCompile(`^\d[^-]*(-\d[^-]*)*`)

func splitKernel(release string) (version, flavour string) {
	version = kernelVersion.FindString(release)
	flavour = release[len(version):]
	for _, arch := range []string{".x86_64", ".aarch64"} {
		if v, rest, ok := strings.Cut(version, arch); ok {
			return v, rest + flavour
		}
	}
	return version, flavour
}

// compareVersions follows rpmvercmp, the comparison of RPM: runs of digits
// compare as numbers, runs of letters as text, and a number is newer than a
// letter. A tilde comes before everything, even the end.
func compareVersions(a, b string) int {
	x, y := versionParts.FindAllString(a, -1), versionParts.FindAllString(b, -1)
	for i := 0; i < len(x) || i < len(y); i++ {
		switch {
		case i >= len(x):
			if y[i] == "~" {
				return 1
			}
			return -1
		case i >= len(y):
			if x[i] == "~" {
				return -1
			}
			return 1
		case x[i] == y[i]:
			continue
		case x[i] == "~":
			return -1
		case y[i] == "~":
			return 1
		}
		n, err1 := strconv.ParseUint(x[i], 10, 64)
		m, err2 := strconv.ParseUint(y[i], 10, 64)
		switch {
		case err1 == nil && err2 == nil && n != m:
			if n > m {
				return 1
			}
			return -1
		case err1 == nil && err2 == nil:
			continue
		case err1 == nil:
			return 1
		case err2 == nil:
			return -1
		}
		return strings.Compare(x[i], y[i])
	}
	return 0
}

var versionParts = regexp.MustCompile(`[0-9]+|[A-Za-z]+|~`)
