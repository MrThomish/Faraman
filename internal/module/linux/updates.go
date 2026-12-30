package linux

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// The packages are counted again when something changed, and at least once
	// an hour: it takes a second or two of processor time.
	countEvery = time.Hour
	// After a failure, for example during an update.
	retryAfter = 5 * time.Minute
	// On a slow machine, the page does not wait for the end.
	countPatience = 3 * time.Second
	countLimit    = 3 * time.Minute
	// Repositories publish several times a week.
	oldLists = 7 * 24 * time.Hour
)

type update struct {
	name, installed, available, origin string
	security                           bool
}

// count is what the package manager answered.
type count struct {
	list []update
	// held are the updates that exist but would not be installed.
	held int
	// lists is the date of the lists of packages.
	lists time.Time
	// closed are the files that the agent is not allowed to read. The package
	// manager works without them, so its answer can lack updates.
	closed []string
	err    error
}

// old tells that the lists miss the updates of the last days.
func (c *count) old(now time.Time) bool { return now.Sub(c.lists) > oldLists }

// updates keeps the last count.
type updates struct {
	mu    sync.Mutex
	last  *count
	at    time.Time
	stamp string        // what the count was made from
	busy  chan struct{} // closed when the count in progress ends
	// patience is the longest wait for a count.
	patience time.Duration
}

var (
	errNoLists = errors.New("no list of packages")
	errClosed  = errors.New("the agent is not allowed to read the settings or the lists of packages")
)

// get gives the last count, and starts another one if needed. It can return
// nothing the first time, or an older count, when counting takes long.
func (u *updates) get(ctx context.Context, stamp string, now time.Time, read func(context.Context) count) *count {
	u.mu.Lock()
	if u.last != nil && u.stamp == stamp {
		keep := countEvery
		if u.last.err != nil {
			keep = retryAfter
		}
		if age := now.Sub(u.at); age >= 0 && age < keep {
			defer u.mu.Unlock()
			return u.last
		}
	}
	if u.busy == nil {
		u.busy = make(chan struct{})
		// The count outlives the request, with its own time limit.
		go u.count(u.busy, stamp, now, read) // #nosec G118
	}
	busy := u.busy
	u.mu.Unlock()
	patience := time.NewTimer(u.patience)
	defer patience.Stop()
	select {
	case <-busy:
	case <-patience.C:
	case <-ctx.Done():
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.last
}

func (u *updates) count(done chan struct{}, stamp string, now time.Time, read func(context.Context) count) {
	c := count{err: errors.New("the count crashed")}
	defer func() {
		if p := recover(); p != nil {
			slog.Error("counting the updates crashed", "panic", p)
		}
		u.mu.Lock()
		u.last, u.stamp, u.at, u.busy = &c, stamp, now, nil
		u.mu.Unlock()
		close(done)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), countLimit)
	defer cancel()
	c = read(ctx)
}

// Prepare implements module.Preparer.
func (r *reader) Prepare(ctx context.Context) {
	release, _ := r.release()
	r.updates.patience = countLimit
	r.waiting(ctx, release, func(string, string) {})
	r.updates.patience = countPatience
}

// waiting gives the updates that wait, or nothing if they are not known.
func (r *reader) waiting(ctx context.Context, release map[string]string, missing func(en, fr string)) *count {
	like := strings.Fields(release["ID"] + " " + release["ID_LIKE"])
	image, _ := r.exists("/run/ostree-booted") // updated as a whole, not by package
	var read func(context.Context) count
	var sources []string
	switch {
	case slices.Contains(like, "debian") || slices.Contains(like, "ubuntu"):
		read = r.apt
		sources = []string{"/var/lib/dpkg/status", aptLists, "/var/lib/apt/lists/partial", "/etc/apt", "/etc/apt/*", "/etc/apt/*/*"}
	case !image && (slices.Contains(like, "fedora") || slices.Contains(like, "rhel")):
		read = r.dnf
		sources = append([]string{"/usr/lib/sysimage/rpm/*", "/var/lib/rpm/*", dnfCache + dnfLists, dnf5Cache + dnfLists}, dnfFiles...)
	default:
		missing("The updates of this system are not read: only those of Debian, Ubuntu, AlmaLinux, Fedora and the systems made from them are.",
			"Les mises à jour de ce système ne sont pas lues : seules celles de Debian, Ubuntu, AlmaLinux, Fedora et des systèmes qui en dérivent le sont.")
		return nil
	}
	c := r.updates.get(ctx, r.stamp(sources), r.Now(), read)
	switch {
	case c == nil:
		missing("The updates are being counted, which is long on this machine. They will appear soon.",
			"Les mises à jour sont en cours de comptage, ce qui est long sur cette machine. Elles apparaîtront bientôt.")
		return nil
	case errors.Is(c.err, errNoLists):
		missing("This machine has no list of packages yet, so the updates that wait are not known. “apt update” or “dnf makecache” downloads it.",
			"Cette machine n’a pas encore de liste de paquets, donc les mises à jour en attente ne sont pas connues. « apt update » ou « dnf makecache » la télécharge.")
		return nil
	case errors.Is(c.err, errClosed):
		missing(fmt.Sprintf("The agent is not allowed to read %s, so the updates that wait are not known. See “Linux machines” in the installation guide.", some(c.closed, "and %d others")),
			fmt.Sprintf("L’agent n’a pas le droit de lire %s, donc les mises à jour en attente ne sont pas connues. Voir « Linux machines » dans le guide d’installation.", some(c.closed, "et %d autres")))
		return nil
	case c.err != nil:
		slog.Warn("the updates cannot be counted", "error", c.err)
		missing("The package manager does not give the updates that wait. The log of the agent says why.",
			"Le gestionnaire de paquets ne donne pas les mises à jour en attente. Le journal de l’agent dit pourquoi.")
		return nil
	}
	if now := r.Now(); c.old(now) {
		days := int(now.Sub(c.lists).Hours() / 24)
		missing(fmt.Sprintf("The lists of packages of this machine are %d days old: newer updates are not counted. “apt update” or “dnf makecache” downloads them again.", days),
			fmt.Sprintf("Les listes de paquets de cette machine ont %d jours : les mises à jour plus récentes ne sont pas comptées. « apt update » ou « dnf makecache » les télécharge à nouveau.", days))
	}
	return c
}

// some names the first files of a list, and counts the others.
func some(files []string, others string) string {
	const most = 5
	if left := len(files) - most; left > 1 {
		return strings.Join(files[:most], ", ") + " " + fmt.Sprintf(others, left)
	}
	return strings.Join(files, ", ")
}

// closed names the files and folders that exist, but that the agent is not
// allowed to open. A pattern that ends with / is about folders only.
func (r *reader) closed(patterns []string) (list []string) {
	for _, p := range patterns {
		for _, path := range r.glob(strings.TrimSuffix(p, "/")) {
			info, err := os.Stat(path)
			if err == nil {
				if strings.HasSuffix(p, "/") && !info.IsDir() {
					continue
				}
				var f *os.File
				if f, err = os.Open(path); err == nil { // #nosec G304 -- fixed folders
					_ = f.Close()
				}
			}
			if errors.Is(err, fs.ErrPermission) {
				if inside, err := filepath.Rel(r.Root, path); err == nil {
					list = append(list, "/"+filepath.ToSlash(inside))
				}
			}
		}
	}
	return list
}

// stamp changes when one of these files changes, or its rights.
func (r *reader) stamp(patterns []string) string {
	var b strings.Builder
	for _, p := range patterns {
		for _, path := range r.glob(p) {
			if info, err := os.Stat(path); err == nil {
				fmt.Fprintf(&b, "%s %d %o\n", path, info.ModTime().UnixNano(), info.Mode())
			}
		}
	}
	return b.String()
}

// apt asks what "apt full-upgrade" would do. The simulation needs no right and
// changes nothing, see apt-get(8). It uses the lists already on the machine.
func (r *reader) apt(ctx context.Context) count {
	// Of a folder that it cannot open, apt says nothing.
	if closed := r.closed([]string{"/var/lib/apt/", aptLists + "/"}); len(closed) > 0 {
		return count{closed: closed, err: errClosed}
	}
	lists := r.aptDate()
	if lists.IsZero() {
		return count{err: errNoLists}
	}
	out, said, code, err := r.Run(ctx, "apt-get", "--simulate", "dist-upgrade")
	if err != nil {
		return count{err: err}
	}
	// Without a repository that it cannot read, apt gives an answer that looks
	// right. Its other warnings are the same for root, and change nothing.
	if closed := aptClosed(said); len(closed) > 0 {
		return count{closed: closed, err: errClosed}
	}
	if code != 0 {
		return count{err: stopped("apt-get", code, said)}
	}
	c := parseApt(out)
	c.lists = lists
	return c
}

// stopped keeps the first complaint of a program for the log.
func stopped(name string, code int, said []byte) error {
	first, _, _ := strings.Cut(strings.TrimSpace(strings.ToValidUTF8(string(said), "\uFFFD")), "\n")
	return fmt.Errorf("%s stopped with the code %d: %.300s", name, code, first)
}

// aptRefused is how apt says that it was not allowed to open a file:
//
//	W: Unable to read /etc/apt/sources.list.d/x.sources - open (13: Permission denied)
//	E: flAbsPath on /var/lib/dpkg/status failed - realpath (13: Permission denied)
var aptRefused = regexp.MustCompile(`(?m)^[EW]: [^/\n]*(/.*?)(?: failed)? - \w+ \(13: .*\)$`)

func aptClosed(said []byte) (list []string) {
	for _, m := range aptRefused.FindAllSubmatch(said, -1) {
		if path := strings.ToValidUTF8(string(m[1]), "\uFFFD"); !slices.Contains(list, path) {
			list = append(list, path)
		}
	}
	return list
}

const aptLists = "/var/lib/apt/lists"

// aptDate is the date that the most recent repository wrote in its list, so
// the lists were downloaded after it. apt itself does not keep the date of a
// download that worked. Ubuntu does.
func (r *reader) aptDate() (last time.Time) {
	for _, path := range append(r.glob(aptLists+"/*_InRelease"), r.glob(aptLists+"/*_Release")...) {
		raw, err := os.ReadFile(path) // #nosec G304 -- fixed folder
		if err != nil {
			continue
		}
		if m := releaseDate.FindSubmatch(raw); m != nil {
			for _, layout := range []string{time.RFC1123, time.RFC1123Z, "Mon, _2 Jan 2006 15:04:05 MST"} {
				if t, err := time.Parse(layout, string(bytes.TrimSpace(m[1]))); err == nil && t.After(last) {
					last = t
				}
			}
		}
	}
	if info, err := os.Stat(r.path("/var/lib/apt/periodic/update-success-stamp")); err == nil && !last.IsZero() && info.ModTime().After(last) {
		last = info.ModTime()
	}
	return last.UTC()
}

var (
	releaseDate = regexp.MustCompile(`(?m)^Date: (.+)$`)
	// Inst NAME [INSTALLED] (AVAILABLE ORIGIN, ORIGIN [ARCHITECTURE])
	aptInstall = regexp.MustCompile(`^Inst (\S+) (?:\[([^\]]+)\] )?\((\S+) (.*) \[[^\]]*\]\)`)
	aptSummary = regexp.MustCompile(`^(\d+) upgraded, (\d+) newly installed, (?:(\d+) reinstalled, )?(?:(\d+) downgraded, )?\d+ to remove and (\d+) not upgraded\.$`)
)

func parseApt(out []byte) count {
	c := count{list: []update{}}
	added, wanted, summary := 0, 0, false
	for line := range strings.Lines(strings.ToValidUTF8(string(out), "\uFFFD")) {
		line = strings.TrimSpace(line)
		if m := aptSummary.FindStringSubmatch(line); m != nil {
			summary = true
			for _, n := range m[1:5] {
				one, _ := strconv.Atoi(n)
				wanted += one
			}
			c.held, _ = strconv.Atoi(m[5])
		}
		if !strings.HasPrefix(line, "Inst ") {
			continue
		}
		m := aptInstall.FindStringSubmatch(line)
		if m == nil {
			return count{err: errors.New("unknown answer of apt-get")}
		}
		if m[2] == "" {
			added++ // a new package that an update needs
			continue
		}
		u := update{name: m[1], installed: m[2], available: m[3], origin: m[4]}
		for one := range strings.SplitSeq(u.origin, ", ") {
			// "Debian-Security:13/stable-security", "Ubuntu:24.04/noble-security"
			u.security = u.security || strings.HasSuffix(one, "-security")
		}
		c.list = append(c.list, u)
	}
	// Nothing is left out without a word.
	if !summary || len(c.list)+added != wanted {
		return count{err: errors.New("unknown answer of apt-get")}
	}
	sortUpdates(c.list)
	return c
}

func sortUpdates(list []update) {
	slices.SortFunc(list, func(a, b update) int {
		return cmp.Or(strings.Compare(a.name, b.name), strings.Compare(a.available, b.available))
	})
}

const (
	dnfCache  = "/var/cache/dnf"
	dnf5Cache = "/var/cache/libdnf5"
	dnfLists  = "/*/repodata/*primary*"
	dnfFormat = `%{name}.%{arch}|%{evr}|%{repoid}\n`
	rpmFormat = `%{NAME}.%{ARCH}|%{EVR}\n`
)

// dnfFiles are the settings that dnf 4 and 5 read. dnf 4 leaves out without a
// word those that it cannot open, and then the updates of their repositories.
var dnfFiles = []string{
	"/etc/dnf/", "/etc/dnf/dnf.conf", "/etc/dnf/vars/", "/etc/dnf/vars/*", "/etc/dnf/libdnf5.conf.d/", "/etc/dnf/libdnf5.conf.d/*.conf",
	"/etc/dnf/repos.override.d/", "/etc/dnf/repos.override.d/*.repo", "/etc/yum.repos.d/", "/etc/yum.repos.d/*.repo",
	"/etc/distro.repos.d/", "/etc/distro.repos.d/*.repo", "/usr/share/dnf5/repos.d/", "/usr/share/dnf5/repos.d/*.repo",
}

// dnf asks for the updates in the lists that the machine has already
// downloaded, which it does by itself every few hours. Nothing is downloaded.
func (r *reader) dnf(ctx context.Context) count {
	query := []string{"--quiet", "--cacheonly"}
	cache := dnfCache
	if five, _ := r.exists("/usr/bin/dnf5"); five {
		// It would otherwise copy the lists, about 100 MB, each time.
		query, cache = append(query, "--setopt=cachedir="+dnf5Cache), dnf5Cache
	}
	if closed := r.closed(append(slices.Clone(dnfFiles), cache+"/", cache+"/*/", cache+"/*/repodata/", cache+dnfLists)); len(closed) > 0 {
		return count{closed: closed, err: errClosed}
	}
	c := count{}
	for _, path := range r.glob(cache + dnfLists) {
		// dnf sets this date each time it finds that a list is up to date.
		if info, err := os.Stat(path); err == nil && info.ModTime().After(c.lists) {
			c.lists = info.ModTime().UTC()
		}
	}
	if c.lists.IsZero() {
		return count{err: errNoLists}
	}
	query = append(query, "repoquery", "--upgrades", "--queryformat", dnfFormat)
	ask := func(name string, args ...string) ([][]string, error) {
		out, said, code, err := r.Run(ctx, name, args...)
		if err != nil {
			return nil, err
		}
		if code != 0 {
			return nil, stopped(name, code, said)
		}
		return parseRPM(out)
	}
	list, err := ask("dnf", append(slices.Clone(query), "--latest-limit=1")...)
	if err != nil {
		return count{err: err}
	}
	c.list = []update{}
	if len(list) == 0 {
		return c
	}
	fixes, err := ask("dnf", append(slices.Clone(query), "--security")...)
	if err != nil {
		return count{err: err}
	}
	security := map[string]bool{}
	for _, f := range fixes {
		security[f[0]] = true
	}
	names := []string{"--query", "--queryformat", rpmFormat, "--"}
	for _, u := range list {
		if len(u) != 3 {
			return count{err: errors.New("unknown answer of dnf")}
		}
		c.list = append(c.list, update{name: u[0], available: u[1], origin: u[2], security: security[u[0]]})
		names = append(names, u[0])
	}
	// Without the versions in place, the rest is still right.
	if installed, err := ask("rpm", names...); err == nil {
		now := map[string]string{}
		for _, i := range installed {
			if compareVersions(i[1], now[i[0]]) >= 0 { // several kernels can be installed
				now[i[0]] = i[1]
			}
		}
		for n := range c.list {
			c.list[n].installed = now[c.list[n].name]
		}
	}
	sortUpdates(c.list)
	return c
}

// parseRPM reads the lines of dnfFormat and rpmFormat.
func parseRPM(out []byte) (rows [][]string, err error) {
	for line := range strings.Lines(strings.ToValidUTF8(string(out), "\uFFFD")) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue // dnf 4 adds one after each line
		}
		f := strings.Split(line, "|")
		if len(f) < 2 || f[0] == "" || f[1] == "" {
			return nil, errors.New("unknown answer about packages")
		}
		rows = append(rows, f)
	}
	return rows, nil
}
