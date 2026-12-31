package linux

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
)

const withAIDE = `{"certificates": [], "aide_socket": "/run/faraman-aide.sock"}`

// aide answers as packaging/faraman-aide@.service does with this report, which
// was recorded on Debian 13 (AIDE 0.19.1). Those of Debian 12, Ubuntu 24.04 and
// Ubuntu 26.04 have the same lines.
func aide(t *testing.T, report string, at time.Time) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the service only runs on Linux")
	}
	unit, err := os.ReadFile(filepath.Join("..", "..", "..", "packaging", "faraman-aide@.service"))
	if err != nil {
		t.Fatal(err)
	}
	_, script, _ := strings.Cut(string(unit), "\nExecStart=/bin/sh -c '")
	script, _, ok := strings.Cut(script, "'\n")
	if !ok || strings.Count(string(unit), "\nExec") != 1 || strings.Contains(script, "'") {
		t.Fatal("the service does not run one fixed text")
	}
	dir := t.TempDir()
	// What systemd does with this text: see "Quoting" and "Command lines" in
	// systemd.syntax(7) and systemd.service(5).
	script = strings.NewReplacer("\\\n", " ", `\\`, `\`, "%%", "%", "$$", "$", "/var/log/aide/", dir+"/", "/var/lib/aide/", dir+"/").Replace(script)
	put := func(name, content string, at time.Time) {
		if err := errors.Join(os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600), os.Chtimes(filepath.Join(dir, name), at, at)); err != nil {
			t.Fatal(err)
		}
	}
	if report != "" {
		put("aide.log", report, at)
	}
	if !strings.Contains(report, "does not exist!") {
		put("aide.db", "", now.Add(-20*24*time.Hour))
	}
	out, err := exec.CommandContext(t.Context(), "/bin/sh", "-c", script).CombinedOutput() // #nosec G204 -- that of the package
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return string(out)
}

func (f *fake) says(answer string) *int {
	asked := 0
	f.socket = func(_ context.Context, path string) ([]byte, error) {
		if path != "/run/faraman-aide.sock" {
			f.t.Errorf("another socket is read: %s", path)
		}
		asked++
		return []byte(answer), nil
	}
	return &asked
}

func TestIntegrity(t *testing.T) {
	night := now.Add(-9 * time.Hour)
	numbers := func(entries, added, removed, changed string) map[string]string {
		return map[string]string{"entries": entries, "added": added, "removed": removed, "changed": changed}
	}
	differences := recorded(t, "aide-differences.txt")
	for name, c := range map[string]struct {
		report string
		at     time.Time
		result string
		want   map[string]string
	}{
		"same":        {recorded(t, "aide-same.txt"), night, "No difference", numbers("3", "0", "0", "0")},
		"differences": {differences, night, "3 differences", numbers("3", "1", "1", "1")},
		"one": {strings.NewReplacer("exit code 7", "exit code 4", "Added entries:\t\t1", "Added entries:\t\t0", "Removed entries:\t1", "Removed entries:\t0",
			"Removed entries:\t\t1", "Removed entries:\t\t0").Replace(differences), night, "1 difference", numbers("3", "0", "0", "1")},
		// report_level=minimal in the settings of AIDE.
		"no number":   {strings.ReplaceAll(differences, " entries:\t", " things:\t"), night, "Differences", numbers("", "", "", "")},
		"no database": {recorded(t, "aide-no-database.txt"), night, "Check not completed", numbers("", "", "", "")},
		"invalid":     {recorded(t, "aide-invalid.txt"), night, "Check not completed", numbers("", "", "", "")},
		"cut":         {differences[:len(differences)/2], night, "Check not completed", numbers("", "", "", "")},
		"empty":       {"\n", night, "Check not completed", numbers("", "", "", "")},
		"old":         {recorded(t, "aide-same.txt"), now.Add(-49 * time.Hour), "Last check too old", numbers("3", "0", "0", "0")},
		"never":       {"", time.Time{}, "No report", numbers("", "", "", "")},
	} {
		t.Run(name, func(t *testing.T) {
			f := debian(t)
			answer := aide(t, c.report, c.at)
			for _, secret := range []string{"/t/data", "/etc/aide", "/var", "machine", "sha", "="} {
				if strings.Contains(answer, secret) {
					t.Errorf("%q leaves the service:\n%s", secret, answer)
				}
			}
			f.says(answer)
			d := f.read(withAIDE)
			if d.Status != contract.StatusOK {
				t.Errorf("%s: %v\n%s", d.Status, d.Messages, answer)
			}
			c.want["result"], c.want["checked"], c.want["reference"], c.want["packages"] = c.result, when(c.at), when(now.Add(-20*24*time.Hour)), when(now)
			if name == "no database" {
				c.want["reference"] = ""
			}
			want := map[string]string{"machine/0/integrity": c.result}
			for column, value := range c.want {
				want["integrity/0/"+column] = value
			}
			f.expect(d, want)
		})
	}
}

// What is not whole, or not understood, never says that all is well.
func TestIntegrityNotKnown(t *testing.T) {
	const good = "[report]\n1798700000\nAIDE returned with a zero exit code\nNumber of entries:\t3\n" + aideEnd + "\n[reference]\n1797000000\n[end]\n"
	const bad = "[report]\n1798700000\nAIDE returned with exit code 5\n  Added entries:\t\t1\n  Removed entries:\t\t0\n  Changed entries:\t\t2\n" + aideEnd + "\n[reference]\n[end]\n"
	for _, whole := range []string{good, bad} {
		if _, err := parseIntegrity(whole, now); err != nil {
			t.Fatal(err)
		}
		for n := range len(whole) {
			if i, err := parseIntegrity(whole[:n], now); !errors.Is(err, errCut) {
				t.Fatalf("cut after %d bytes: %v, %v", n, i, err)
			}
		}
	}
	for name, answer := range map[string]string{
		"another service":  "Hello\n[end]\n",
		"no reference":     strings.Replace(good, "[reference]\n", "", 1),
		"no date":          strings.Replace(good, "1798700000\n", "", 1),
		"wrong date":       strings.Replace(good, "1797000000", "yesterday", 1),
		"two dates":        strings.Replace(good, "1797000000", "1797000000\n1797000001", 1),
		"another line":     strings.Replace(good, aideEnd, "Something else\n"+aideEnd, 1),
		"two results":      strings.Replace(good, "Number of", "AIDE returned with exit code 4\nNumber of", 1),
		"two ends":         strings.Replace(good, aideEnd, aideEnd+"\n"+aideEnd, 1),
		"two numbers":      strings.Replace(bad, "  Removed", "  Added entries:\t\t0\n  Removed", 1),
		"same with counts": strings.Replace(good, "Number of", "Added entries:\t\t1\nNumber of", 1),
		"code and numbers": strings.Replace(bad, "exit code 5", "exit code 4", 1),
		"number missing":   strings.Replace(bad, "Changed entries:\t\t2", "Changed entries:\t\t0", 1),
		"huge number":      strings.Replace(bad, "entries:\t\t2", "entries:\t\t99999999999", 1),
	} {
		if i, err := parseIntegrity(answer, now); !errors.Is(err, errUnknown) {
			t.Errorf("%s: %+v, %v", name, i, err)
		}
		f := debian(t)
		f.says(answer)
		d := f.read(withAIDE)
		if d.Status != contract.StatusPartial || cell(t, d, "machine", 0, "integrity") != "" || strings.Contains(strings.Join(views(d), " "), "integrity") {
			t.Errorf("%s: %s, %v", name, d.Status, views(d))
		}
	}
}

func TestIntegritySocket(t *testing.T) {
	f := debian(t)
	asked := f.says("[report]\n[reference]\n[end]\n")
	d := f.read(nothing)
	if *asked != 0 || strings.Contains(strings.Join(views(d), " "), "integrity") {
		t.Error("AIDE is read without being asked for")
	}
	for _, v := range d.Views {
		for _, c := range v.Columns {
			if c.ID == "integrity" {
				t.Error("a line about AIDE without its setting")
			}
		}
	}

	f.socket = func(context.Context, string) ([]byte, error) { return nil, os.ErrNotExist }
	d = f.read(withAIDE)
	if d.Status != contract.StatusPartial || cell(t, d, "machine", 0, "integrity") != "" || !strings.Contains(d.Messages[0]["en"], "/run/faraman-aide.sock") {
		t.Errorf("no socket: %s, %v", d.Status, d.Messages)
	}
	if _, err := NewFor(System{}, []byte(`{"aide_socket": "run/faraman-aide.sock"}`)); err == nil {
		t.Error("a socket without its whole path is accepted")
	}

	// An answer serves for a while, unless it shows a check that did not end: it
	// may be ending now.
	date := func(result string) string { return "[report]\n1798700000\n" + result + "[reference]\n[end]\n" }
	for answer, times := range map[string]int{date("AIDE returned with a zero exit code\n" + aideEnd + "\n"): 1, date(""): 2} {
		f := debian(t)
		asked := f.says(answer)
		m, clock := f.module(withAIDE), now
		m.Now = func() time.Time { return clock }
		for range 2 {
			check(t, m.Read(t.Context()))
			clock = clock.Add(time.Minute)
		}
		if *asked != times {
			t.Errorf("asked %d times instead of %d for:\n%s", *asked, times, answer)
		}
		clock = clock.Add(keepIntegrity)
		check(t, m.Read(t.Context()))
		if *asked != times+1 {
			t.Errorf("an old answer is not asked again")
		}
	}
}

func FuzzIntegrity(f *testing.F) {
	f.Add("[report]\n1798700000\nAIDE returned with exit code 5\n  Added entries:\t\t1\n  Changed entries:\t\t2\n" + aideEnd + "\n[reference]\n1797000000\n[end]\n")
	f.Add("[report]\n[reference]\n[end]\n")
	f.Fuzz(func(t *testing.T, answer string) {
		i, err := parseIntegrity(answer, now)
		if err != nil {
			return
		}
		check(t, contract.Document{ReadAt: now, Title: contract.Text{"en": "x"}, Status: contract.StatusOK, Views: []contract.View{integrityView(i)}})
	})
}
