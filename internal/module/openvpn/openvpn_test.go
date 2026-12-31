package openvpn

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
)

// Fixtures status-*.log were written by real OpenVPN servers of the version
// in their name, with a fictional client. See docs/testing.md. They were
// written in UTC, which matters for format 1 only.

func TestMain(m *testing.M) {
	time.Local = time.UTC
	os.Exit(m.Run())
}

func read(t *testing.T, content string, now time.Time) contract.Document {
	t.Helper()
	path := filepath.Join(t.TempDir(), "status.log")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return readPath(t, path, now)
}

func readPath(t *testing.T, path string, now time.Time) contract.Document {
	t.Helper()
	r := &reader{path: path, staleAfter: 3 * time.Minute, now: func() time.Time { return now }}
	d := r.Read(context.Background())
	d.Contract, d.ID = contract.Version, "vpn"
	if err := d.Validate(); err != nil {
		t.Fatalf("invalid document: %v", err)
	}
	return d
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRealStatusFiles(t *testing.T) {
	for version, unix := range map[string]int64{"2.6.14": 1798465778, "2.7.10": 1798465790} {
		for _, format := range []string{"1", "2", "3"} {
			t.Run(version+" format "+format, func(t *testing.T) {
				d := read(t, fixture(t, "status-"+version+"-v"+format+".log"), time.Unix(unix+30, 0))
				if d.Status != contract.StatusOK {
					t.Fatalf("status %s: %v", d.Status, d.Messages)
				}
				if d.DataAt.Unix() != unix {
					t.Errorf("updated at %d, want %d", d.DataAt.Unix(), unix)
				}
				if format != "1" && d.Service.Version != version {
					t.Errorf("version %q", d.Service.Version)
				}
				rows := d.Views[0].Rows
				if len(rows) != 1 {
					t.Fatalf("%d sessions, want 1", len(rows))
				}
				start := time.Unix(unix-5, 0).UTC().Format(time.RFC3339)
				got := strings.Join(rows[0][:5], " ")
				if want := "laptop connected 10.8." + format + ".2 203.0.113.24 " + start; got != want {
					t.Errorf("got  %s\nwant %s", got, want)
				}
			})
		}
	}
}

func TestStoppedServiceIsReported(t *testing.T) {
	d := read(t, fixture(t, "status-2.6.14-v2.log"), time.Unix(1798465778+3600, 0))
	if d.Status != contract.StatusPartial || len(d.Messages) != 1 {
		t.Fatalf("status %s, messages %v", d.Status, d.Messages)
	}
	// These sessions may be over: they are still listed, but not as good.
	if s := d.Views[0].Columns[1].States["connected"]; len(d.Views[0].Rows) == 0 || s.Tone != contract.ToneNeutral || s.Label["en"] != "Connected" {
		t.Errorf("unexpected state: %+v", s)
	}
}

func TestSpecialSessions(t *testing.T) {
	real := fixture(t, "status-2.6.14-v2.log")
	extra := "CLIENT_LIST,UNDEF,198.51.100.7:1000,,,0,0,2026-12-28 13:49:33,1798465773,UNDEF,1,1,\n" +
		"CLIENT_LIST,tablet,2001:db8::7,10.8.2.9,2001:db8:1::9,1,2,2026-12-28 13:49:33,1798465773,alice,1,1,AES-256-GCM\n" +
		"CLIENT_LIST,broken,line\n"
	d := read(t, strings.Replace(real, "HEADER,ROUTING", extra+"HEADER,ROUTING", 1), time.Unix(1798465780, 0))
	if d.Status != contract.StatusPartial {
		t.Errorf("status %s", d.Status)
	}
	rows := d.Views[0].Rows
	if len(rows) != 3 {
		t.Fatalf("%d sessions, want 3", len(rows))
	}
	var pending, tablet bool
	for _, r := range rows {
		pending = pending || r[0] == "" && r[1] == "pending"
		tablet = tablet || r[0] == "tablet" && r[3] == "2001:db8::7" && r[7] == "alice" && r[8] == "2001:db8:1::9"
	}
	if !pending || !tablet {
		t.Errorf("rows = %v", rows)
	}
}

// A device that the server refuses has a name, a cipher and no address, like
// one that is about to be accepted.
func TestAcceptedOrNot(t *testing.T) {
	v2 := func(clients, routes string) string {
		return "TITLE,OpenVPN 2.6.14 x86_64-pc-linux-gnu\nTIME,2026-12-28 13:49:38,1798465778\n" +
			"HEADER,CLIENT_LIST,Common Name,Real Address,Virtual Address,Virtual IPv6 Address,Bytes Received,Bytes Sent,Connected Since,Connected Since (time_t),Username,Client ID,Peer ID,Data Channel Cipher\n" +
			clients + "HEADER,ROUTING_TABLE,Virtual Address,Common Name,Real Address,Last Ref,Last Ref (time_t)\n" + routes + "END\n"
	}
	client := func(name, real, virtual, virtual6, user string) string {
		return "CLIENT_LIST," + name + "," + real + "," + virtual + "," + virtual6 + ",1,2,2026-12-28 13:49:33,1798465773," + user + ",0,0,AES-256-GCM\n"
	}
	d := read(t, v2(
		client("a refused", "203.0.113.24:1000", "", "", "alice")+
			client("b tap", "203.0.113.24:1001", "", "", "UNDEF")+
			client("c six", "203.0.113.24:1002", "", "2001:db8:1::9", "UNDEF")+
			client("UNDEF", "203.0.113.24:1003", "10.8.0.9", "", "bob")+
			client("UNDEF", "203.0.113.24:1004", "", "", "UNDEF"),
		"ROUTING_TABLE,00:00:5e:00:53:01@0,b tap,203.0.113.24:1001,2026-12-28 13:49:33,1798465773\n"), time.Unix(1798465780, 0))
	var got []string
	for _, r := range d.Views[0].Rows {
		got = append(got, strings.Join([]string{r[0], r[1], r[7], r[9]}, "/"))
	}
	want := "a refused/pending/alice/, b tap/connected//AES-256-GCM, c six/connected//AES-256-GCM, /connected/bob/AES-256-GCM, /pending//"
	if strings.Join(got, ", ") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, ", "), want)
	}
}

// Two devices with one name behind one router, and machines behind them.
func TestRoutesOfFormat1(t *testing.T) {
	d := read(t, "OpenVPN CLIENT LIST\nUpdated,2026-12-28 13:49:38\nCommon Name,Real Address,Bytes Received,Bytes Sent,Connected Since\n"+
		"box,203.0.113.24:1000,1,2,2026-12-28 13:49:33\nbox,203.0.113.24:1001,3,4,2026-12-28 13:49:33\nbox,203.0.113.24:1002,5,6,2026-12-28 13:49:33\n"+
		"ROUTING TABLE\nVirtual Address,Common Name,Real Address,Last Ref\n"+
		"192.0.2.77C,box,203.0.113.24:1000,2026-12-28 13:49:33\n192.0.2.0/24,box,203.0.113.24:1000,2026-12-28 13:49:33\n"+
		"10.8.0.2,box,203.0.113.24:1000,2026-12-28 13:49:33\n10.8.0.3,box,203.0.113.24:1001,2026-12-28 13:49:33\n2001:db8:1::3,box,203.0.113.24:1001,2026-12-28 13:49:33\n"+
		"GLOBAL STATS\nMax bcast/mcast queue length,0\nEND\n", time.Unix(1798465780, 0))
	var got []string
	for _, r := range d.Views[0].Rows {
		got = append(got, strings.Join([]string{r[1], r[2], r[5], r[7]}, " "))
	}
	if want := "connected 10.8.0.2 1 , connected 10.8.0.3 3 2001:db8:1::3, pending  5 "; strings.Join(got, ", ") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, ", "), want)
	}
}

func TestUnknownFormats(t *testing.T) {
	v1, v2 := fixture(t, "status-2.6.14-v1.log"), fixture(t, "status-2.6.14-v2.log")
	for name, content := range map[string]string{
		"empty":             "",
		"another file":      "hello\n",
		"v1 cut short":      strings.Replace(v1, "END\n", "", 1),
		"v2 cut short":      strings.Replace(v2, "END\n", "", 1),
		"v1 other columns":  strings.Replace(v1, "Real Address", "Address", 1),
		"v1 old date":       strings.Replace(v1, "Updated,2026-12-28 13:49:38", "Updated,Mon Dec 28 13:49:38 2026", 1),
		"v2 missing column": strings.Replace(v2, "Real Address", "Address", 1),
		"v2 column twice":   strings.Replace(v2, "Real Address", "Username", 1),
		"v2 no header":      strings.Replace(v2, "HEADER,CLIENT_LIST", "HEADER,X", 1),
		"v2 no time":        strings.Replace(v2, "TIME,", "TIMES,", 1),
	} {
		t.Run(name, func(t *testing.T) {
			d := read(t, content, time.Unix(1798465780, 0))
			if d.Status != contract.StatusUnsupported || len(d.Views) > 0 || len(d.Messages) != 1 {
				t.Errorf("status %s, %d views, messages %v", d.Status, len(d.Views), d.Messages)
			}
		})
	}
}

func TestMissingFile(t *testing.T) {
	d := readPath(t, filepath.Join(t.TempDir(), "absent"), time.Unix(1, 0))
	if d.Status != contract.StatusUnavailable || len(d.Messages) != 1 {
		t.Errorf("status %s, messages %v", d.Status, d.Messages)
	}
}

func TestSettings(t *testing.T) {
	for raw, ok := range map[string]bool{
		`{"status_file":"/x"}`: true,
		`{}`:                   false,
		`{"status_file":"/x","stale_after":"soon"}`: false,
		`{"status_file":"/x","other":1}`:            false,
	} {
		if _, err := New(json.RawMessage(raw)); (err == nil) != ok {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, v := range []string{"1", "2", "3"} {
		b, _ := os.ReadFile("testdata/status-2.7.10-v" + v + ".log")
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		st, err := parse(b)
		if err != nil {
			return
		}
		d := contract.Document{Contract: contract.Version, ID: "x", Title: contract.Text{"en": "x"},
			Status: contract.StatusOK, ReadAt: time.Unix(1, 0), Views: []contract.View{sessionsView(st, contract.ToneGood)}}
		if err := d.Validate(); err != nil {
			t.Fatal(err)
		}
	})
}
