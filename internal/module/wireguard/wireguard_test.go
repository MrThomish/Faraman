package wireguard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
)

// The recorded answers are those of tunnels made for them, around this moment.
var now = time.Unix(1798541300, 0).UTC()

func recorded(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func read(t *testing.T, answer string, fail error, settings string) contract.Document {
	t.Helper()
	m, err := NewFor(System{Now: func() time.Time { return now },
		Socket: func(context.Context, string) ([]byte, error) { return []byte(answer), fail }}, json.RawMessage(settings))
	if err != nil {
		t.Fatal(err)
	}
	doc := m.Read(t.Context())
	doc.Contract, doc.ID, doc.Module = contract.Version, "vpn", "wireguard"
	if err := doc.Validate(); err != nil {
		t.Fatal(err)
	}
	return doc
}

// table gives the cells of a view, one line for each row.
func table(t *testing.T, doc contract.Document, id string) string {
	t.Helper()
	for _, v := range doc.Views {
		if v.ID == id {
			var b strings.Builder
			for _, row := range v.Rows {
				b.WriteString(strings.Join(row, "|") + "\n")
			}
			return b.String()
		}
	}
	t.Fatalf("no view %s in %s %v", id, doc.Status, doc.Messages)
	return ""
}

func TestRealAnswers(t *testing.T) {
	for name, want := range map[string]struct{ peers, devices string }{
		// This version writes the endpoints in its own way.
		"tools-20210914": {
			"198.18.200.2|open|198.51.100.81|2026-12-29T10:47:00Z|244|92|2001:db8:200::2|3t8mQaA0qyqs3cKp+DqVtI0ADlqutj+UEKt+c0yiezQ=\n" +
				"198.18.200.3|never|||0|0||5C/x3662MCZuoEjYEn19mCM2pOFEB3CoeaS8hsP7/Xg=\n" +
				"198.18.200.4|never|198.51.100.99||0|2072|198.18.64.0/24, 2001:db8:64::/64|zuw9npa3x+EAF64f9URssBluhrSAe8RHUtZfrAYCQh0=\n",
			"wg0|3|1||7PLxpa+N4zT2bnVwVxzDJT3dp4YAmqpNZos8n+Xc00Q=\nwg1|0|0||RI/2YBa/BpS2I1r32SX9A+VQ7a94tkWNmjRFglAnoy0=\n",
		},
		"tools-20250521": {
			"198.18.200.2|open|198.51.100.81|2026-12-29T10:47:01Z|244|92|2001:db8:200::2|AD049EZdMy+dM1+zTAL0yoHMpfk54/UZQSSbYwLBI2k=\n" +
				"198.18.200.3|never|||0|0||+9ijrVqd29JUiEBN80uImBQDAcNGertT4m5soPx2xxE=\n" +
				"198.18.200.4|never|198.51.100.99||0|2072|198.18.64.0/24, 2001:db8:64::/64|EfmmCzILz98BV5IipAS6PFjeDqk6rw8xUb2vcl+r70s=\n",
			"wg0|3|1||lz0hfM44BS6QCW6A+Mt7UvjHPV9SjmbmdTj414qfUQ0=\nwg1|0|0||kskbpXs3RdcX3e0uE0SIDF6u2Hk4m/vYA2JojBGEOAI=\n",
		},
		"tools-20260223": {
			"198.18.200.2|open|198.51.100.81|2026-12-29T10:47:02Z|244|92|2001:db8:200::2|0S4ylN7bss0E+J/Wg8lUvTpAolCwl4XtRkP0ygefDG8=\n" +
				"198.18.200.3|never|||0|0||aX9FT2jDOHc1DF6td08MrEp1/McbwyIYAUEQx60kjWs=\n" +
				"198.18.200.4|never|198.51.100.99||0|2072|198.18.64.0/24, 2001:db8:64::/64|eQGyaUgqUDM9bmROoeA7/yFR6PZo70JzG8WW3sSdsjs=\n",
			"",
		},
	} {
		doc := read(t, strings.ReplaceAll(recorded(t, name), "wg1 wg0", "wg0 wg1"), nil, `{}`)
		if doc.Status != contract.StatusOK {
			t.Errorf("%s: %s %v", name, doc.Status, doc.Messages)
		}
		// The interface of each peer comes before its key.
		if got := strings.ReplaceAll(table(t, doc, "peers"), "|wg0|", "|"); got != want.peers {
			t.Errorf("%s:\n%s\nwanted:\n%s", name, got, want.peers)
		}
		if got := table(t, doc, "interfaces"); want.devices != "" && got != want.devices {
			t.Errorf("%s:\n%s\nwanted:\n%s", name, got, want.devices)
		}
	}
}

const (
	alice = "AD049EZdMy+dM1+zTAL0yoHMpfk54/UZQSSbYwLBI2k="
	bob   = "+9ijrVqd29JUiEBN80uImBQDAcNGertT4m5soPx2xxE="
	other = "EfmmCzILz98BV5IipAS6PFjeDqk6rw8xUb2vcl+r70s="
)

// made builds an answer from the lines of each section. A space stands for a
// tab, and a comma for a space.
func made(lines map[string]string) string {
	base := map[string]string{"version": "wireguard-tools,v1.0.20250521,-,https://git.zx2c4.com/wireguard-tools/\n", "interfaces": "wg0\n",
		"public-key": "wg0 " + other + "\n", "listen-port": "wg0 51820\n"}
	var b strings.Builder
	for _, name := range sections {
		text, ok := lines[name]
		if !ok {
			text = base[name]
		}
		b.WriteString("[" + name + "]\n" + strings.NewReplacer(" ", "\t", ",", " ").Replace(text))
	}
	return b.String()
}

func TestStates(t *testing.T) {
	doc := read(t, made(map[string]string{
		"endpoints":         "wg0 " + alice + " [2001:db8::7]:51820\nwg0 " + bob + " 203.0.113.9:1024\n",
		"allowed-ips":       "wg0 " + alice + " 2001:db8:1::2/128,198.18.200.2/32\nwg0 " + bob + " (none)\nwg0 " + other + " 0.0.0.0/0\n",
		"latest-handshakes": "wg0 " + alice + " 1798541120\nwg0 " + bob + " 1798541119\n",
		"transfer":          "wg0 " + alice + " 5 6\n",
	}), nil, `{"names": {"`+alice+`": "laptop-alice"}}`)
	// A peer that appears between two questions has empty cells.
	want := "|||||||0.0.0.0/0|" + other + "\n"
	if got := table(t, doc, "peers"); !strings.Contains(got, want) ||
		!strings.Contains(got, "laptop-alice|198.18.200.2|open|2001:db8::7|2026-12-29T10:45:20Z|5|6|2001:db8:1::2|"+alice+"\n") ||
		!strings.Contains(got, "||closed|203.0.113.9|2026-12-29T10:45:19Z||||"+bob+"\n") {
		t.Error(got)
	}
	if got := table(t, doc, "interfaces"); got != "wg0|3|1|51820|"+other+"\n" {
		t.Error(got)
	}

	// Handshakes a little after now, which was read before asking, and well
	// after it, when the clock of the machine went back.
	at := time.Unix(1798541120, 0).UTC()
	for ahead, want := range map[time.Duration]string{0: "open", 5 * time.Second: "open", time.Minute: "", -180 * time.Second: "open", -181 * time.Second: "closed"} {
		p := &peer{}
		if p.handshake(uint64(at.Add(ahead).Unix()), at); p.state != want || p.last.IsZero() {
			t.Errorf("%s: %q", ahead, p.state)
		}
	}
}

// Up to 2021, wg names an interface once, and does not end the line of one that
// has no peer.
func TestOldEndpoints(t *testing.T) {
	answer := made(map[string]string{
		"interfaces":  "wg0,wg1,wg2,wg3\n",
		"public-key":  "wg0 (none)\nwg1 " + other + "\nwg2 " + other + "\nwg3 " + other + "\n",
		"endpoints":   "wg0 wg1 " + alice + " 203.0.113.1:1\n" + bob + " 203.0.113.2:2\nwg2 " + alice + " 203.0.113.3:3\nwg3 ",
		"allowed-ips": "wg1 " + alice + " 198.18.1.1/32\nwg1 " + bob + " 198.18.1.2/32\nwg2 " + alice + " 198.18.2.1/32\n",
	})
	if !strings.Contains(answer, "wg3\t[allowed-ips]\n") {
		t.Fatal(answer)
	}
	got := table(t, read(t, answer, nil, `{}`), "peers")
	want := "198.18.1.1||203.0.113.1||||wg1|" + alice + "\n198.18.1.2||203.0.113.2||||wg1|" + bob + "\n198.18.2.1||203.0.113.3||||wg2|" + alice + "\n"
	if got != want {
		t.Errorf("%s\nwanted:\n%s", got, want)
	}
}

func TestIncomplete(t *testing.T) {
	doc := read(t, made(map[string]string{"interfaces": "wg0,wg1\n"}), nil, `{}`)
	if doc.Status != contract.StatusPartial || !strings.Contains(doc.Messages[0]["en"], "wg1") || table(t, doc, "interfaces") != "wg0|0|0|51820|"+other+"\nwg1||||\n" {
		t.Error(doc.Status, doc.Messages, table(t, doc, "interfaces"))
	}
	nothing := read(t, made(map[string]string{"interfaces": "", "public-key": "", "listen-port": ""}), nil, `{}`)
	if nothing.Status != contract.StatusUnavailable || len(nothing.Views) != 0 || !strings.Contains(nothing.Messages[0]["en"], "it is stopped") {
		t.Error(nothing.Status, nothing.Messages)
	}
}

func TestNoAnswer(t *testing.T) {
	if doc := read(t, "", errors.New("permission denied"), `{}`); doc.Status != contract.StatusUnavailable || !strings.Contains(doc.Messages[0]["en"], "/run/faraman-wireguard.sock does not answer") {
		t.Error(doc.Status, doc.Messages)
	}
	whole := recorded(t, "tools-20250521")
	for _, end := range []string{"", "[version]\n", "[transfer]\n", "[end]"} {
		if doc := read(t, whole[:strings.Index(whole, end)], nil, `{}`); doc.Status != contract.StatusUnavailable || len(doc.Views) != 0 {
			t.Errorf("cut before %q: %s %v", end, doc.Status, doc.Messages)
		}
	}
}

// An answer serves for two minutes, with its age. One that shows a problem serves
// less at first, then as long as the others.
func TestKept(t *testing.T) {
	at, asked, answer := now, 0, recorded(t, "tools-20250521")
	m, err := NewFor(System{Now: func() time.Time { return at }, Socket: func(context.Context, string) ([]byte, error) {
		asked++
		return []byte(answer), nil
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		after time.Duration
		asked int
		given time.Duration
	}{{0, 1, 0}, {30 * time.Second, 1, 0}, {119 * time.Second, 1, 0}, {2 * time.Minute, 2, 2 * time.Minute}, {3 * time.Minute, 2, 2 * time.Minute}} {
		at = now.Add(c.after)
		if doc := m.Read(t.Context()); asked != c.asked || !doc.ReadAt.Equal(at) || !doc.DataAt.Equal(now.Add(c.given)) {
			t.Errorf("after %s: asked %d times, read at %s, given at %s", c.after, asked, doc.ReadAt, doc.DataAt)
		}
	}
	for name, wrong := range map[string]string{"cut": "[version]\n", "stopped": "[version]\nwireguard-tools v1.0.20210914 - https://git.zx2c4.com/wireguard-tools/\n[interfaces]\n\n[public-key]\n[listen-port]\n[endpoints]\n[allowed-ips]\n[latest-handshakes]\n[transfer]\n[end]\n"} {
		right := answer
		answer, at, asked = wrong, at.Add(time.Hour), 0
		var when []int
		for i := range 20 { // the interface reads every 30 seconds
			before := asked
			if doc := m.Read(t.Context()); doc.DataAt != nil || doc.Status != contract.StatusUnavailable {
				t.Error(name, doc.Status, doc.DataAt)
			}
			if asked > before {
				when = append(when, i)
			}
			at = at.Add(30 * time.Second)
		}
		if got := fmt.Sprint(when); got != "[0 1 3 6 10 14 18]" {
			t.Errorf("%s: asked at the readings %s", name, got)
		}
		answer, at = right, at.Add(2*time.Minute)
		if doc := m.Read(t.Context()); doc.Status != contract.StatusOK {
			t.Errorf("%s: %s after the repair", name, doc.Status)
		}
	}
}

func TestUnknownAnswers(t *testing.T) {
	for section, answers := range map[string][]string{
		"version":           {"", "wg,2\n", "a\nb\n"},
		"interfaces":        {"wg0 wg1\n"},
		"public-key":        {"wg0\n", "wg0 key\n", "wg0 " + alice + " more\n"},
		"listen-port":       {"wg0 x\n", "wg0 -1\n", "wg0 "},
		"endpoints":         {"wg0\n", "wg0 " + alice + " here\n", "wg0 key 203.0.113.1:1\n"},
		"allowed-ips":       {"wg0 " + alice + "\n", "wg0 " + alice + " here\n", "wg0 key 198.18.0.1/32\n"},
		"latest-handshakes": {"wg0 " + alice + "\n", "wg0 " + alice + " x\n"},
		"transfer":          {"wg0 " + alice + " 1\n", "wg0 " + alice + " 1 x\n"},
		"end":               {"more\n"},
	} {
		for _, answer := range answers {
			lines := map[string]string{"allowed-ips": "wg0 " + alice + " 198.18.0.1/32\n"}
			lines[section] = answer
			if doc := read(t, made(lines), nil, `{}`); doc.Status != contract.StatusUnsupported || len(doc.Views) != 0 {
				t.Errorf("%s: %q is accepted: %s", section, answer, doc.Status)
			}
		}
	}
	for _, before := range []string{"hello\n", "hello\t"} {
		if doc := read(t, before+recorded(t, "tools-20250521"), nil, `{}`); doc.Status != contract.StatusUnsupported {
			t.Errorf("%q before the answer is accepted: %s", before, doc.Status)
		}
	}
}

// The service must ask what this module expects, in the same order, and never a
// question whose answer holds a private or preshared key.
func TestService(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "packaging", "faraman-wireguard@.service"))
	if err != nil {
		t.Fatal(err)
	}
	var asked []string
	_, text, _ := strings.Cut(string(b), "\nExecStart=/bin/sh -c '\\\n")
	text, _, ok := strings.Cut(text, "'\n")
	if !ok || strings.Count(string(b), "\nExec") != 1 {
		t.Fatal("the service has another form")
	}
	for command := range strings.SplitSeq(strings.ReplaceAll(text, "\\\n", ""), ";") {
		command = strings.TrimSuffix(strings.TrimSpace(command), " || exit")
		if name, ok := strings.CutPrefix(command, "echo "); ok {
			asked = append(asked, strings.Trim(name, `"`))
			continue
		}
		last := asked[len(asked)-1]
		switch command {
		case "/usr/bin/wg --version", "/usr/bin/wg show interfaces", "/usr/bin/wg show all " + strings.Trim(last, "[]"):
		default:
			t.Errorf("unexpected question after %s: %s", last, command)
		}
	}
	if got, want := strings.Join(asked, " "), "["+strings.Join(sections, "] [")+"]"; got != want {
		t.Errorf("%s instead of %s", got, want)
	}
}

func TestSettings(t *testing.T) {
	for _, bad := range []string{`{"socket": "faraman.sock"}`, `{"unknown": true}`, `{"names": {"alice": "laptop-alice"}}`, `{"names": {"` + alice + `": " "}}`,
		`{"names": {"laptop-alice": "` + alice + `"}}`, `{"names": {"` + alice[:43] + `": "laptop-alice"}}`, `{"names": {"` + alice + `": "` + alice + `"}}`} {
		if _, err := New(json.RawMessage(bad)); err == nil {
			t.Error("accepted:", bad)
		} else if strings.Contains(err.Error(), alice[:43]) {
			t.Error("a key, maybe a private one, goes to the log:", err)
		}
	}
	if _, err := New(nil); err != nil {
		t.Error(err)
	}
}

func FuzzAnswers(f *testing.F) {
	for _, name := range []string{"tools-20210914", "tools-20260223"} {
		b, err := os.ReadFile(filepath.Join("testdata", name+".txt"))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(string(b))
	}
	f.Fuzz(func(t *testing.T, answer string) {
		m, err := NewFor(System{Now: func() time.Time { return now },
			Socket: func(context.Context, string) ([]byte, error) { return []byte(answer), nil }}, nil)
		if err != nil {
			t.Fatal(err)
		}
		doc := m.Read(t.Context())
		doc.Contract, doc.ID, doc.Module = contract.Version, "vpn", "wireguard"
		if err := doc.Validate(); err != nil {
			t.Error(err)
		}
	})
}
