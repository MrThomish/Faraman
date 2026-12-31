package chrony

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
)

// The recorded answers are those of real servers, on a network made for them,
// around this moment.
var now = time.Unix(1798540500, 0).UTC()

// fake is a machine that gives recorded answers.
type fake struct {
	answers map[string]string
	fail    error // of the socket
	asked   []string
}

func recorded(t *testing.T, name string) *fake {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{answers: map[string]string{}}
	for part := range strings.SplitSeq(string(b), "$ ") {
		question, answer, _ := strings.Cut(part, "\n")
		f.answers[question] = answer
	}
	return f
}

// replace changes the answer to the question that ends in this way.
func (f *fake) replace(question, answer string) {
	for q := range f.answers {
		if strings.HasSuffix(q, question) {
			f.answers[q] = answer
		}
	}
}

func (f *fake) Run(_ context.Context, name string, args ...string) ([]byte, int, error) {
	question := strings.Join(append([]string{name}, args...), " ")
	f.asked = append(f.asked, question)
	answer, ok := f.answers[question]
	if !ok {
		return nil, 0, &exec.Error{Name: name, Err: exec.ErrNotFound}
	}
	return []byte(answer), 0, nil
}

// Socket gives what packaging/faraman-chrony@.service would. In most of the
// recordings, only the clients come from there: the other sections repeat what
// the local port said, since they ask the same program the same questions.
func (f *fake) Socket(context.Context, string) ([]byte, error) {
	clients := f.answers["socket"]
	if strings.HasPrefix(clients, "[") || f.fail != nil {
		return []byte(clients), f.fail
	}
	const port = "chronyc -c -n -h 127.0.0.1,::1 "
	var sources, names string
	var found []string
	for q, answer := range f.answers {
		if strings.HasPrefix(q, port+"-m sourcename ") {
			found = strings.Fields(answer)
		}
	}
	for line := range strings.Lines(f.answers[port+"sources -a"]) {
		sources += line
		if row := strings.Split(line, ","); len(row) == 10 && row[0] != "#" && len(found) > 0 {
			row[2], found = found[0], found[1:]
			line = strings.Join(row, ",")
		}
		names += line
	}
	return []byte("[tracking]\n" + f.answers[port+"tracking"] + "[sources]\n" + sources + "[names]\n" + names + "[clients]\n" + clients + "[end]\n"), nil
}

func (f *fake) read(t *testing.T, settings string) contract.Document {
	t.Helper()
	m, err := NewFor(System{Run: f.Run, Socket: f.Socket, Now: func() time.Time { return now }}, json.RawMessage(settings))
	if err != nil {
		t.Fatal(err)
	}
	doc := m.Read(t.Context())
	doc.Contract, doc.ID, doc.Module = contract.Version, "chrony", "chrony"
	if err := doc.Validate(); err != nil {
		t.Fatal(err)
	}
	return doc
}

const (
	throughSocket = `{"socket": "/run/faraman-chrony.sock"}`
	withClients   = `{"socket": "/run/faraman-chrony.sock", "clients": true}`
)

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
	t.Fatalf("no view %s", id)
	return ""
}

func TestRealAnswers(t *testing.T) {
	for _, c := range []struct{ file, clock, sources, clients string }{
		{file: "4.5"}, {file: "4.6.1"}, {file: "4.8"},
		{"4.9",
			"yes|198.51.100.2|3|3|45|2026-12-29T10:34:07Z\n",
			"|198.51.100.2|selected|8|2026-12-29T10:34:56Z|6|48|2\n|198.51.100.99|silent|0||||\n",
			"198.51.100.101|2026-12-29T10:35:00Z|16|26\n198.51.100.102|2026-12-29T10:35:00Z|16|29\n"},
	} {
		t.Run(c.file, func(t *testing.T) {
			doc := recorded(t, c.file).read(t, withClients)
			if doc.Status != contract.StatusOK || doc.Service.Version != c.file || len(doc.Views) != 3 {
				t.Fatalf("%s %s %v", doc.Status, doc.Service.Version, doc.Messages)
			}
			for id, want := range map[string]string{"clock": c.clock, "sources": c.sources, "clients": c.clients} {
				if got := table(t, doc, id); want != "" && got != want {
					t.Errorf("%s:\n%s\nwanted:\n%s", id, got, want)
				} else if !strings.Contains(got, "198.51.100.") {
					t.Errorf("%s: %s", id, got)
				}
			}
		})
	}
}

// Both ways to ask show the same.
func TestSocket(t *testing.T) {
	for _, file := range []string{"4.5", "4.6.1", "4.8", "4.9", "names", "lost", "local", "devices", "no-list"} {
		port, socket := recorded(t, file).read(t, `{}`), recorded(t, file).read(t, throughSocket)
		if port.Status != contract.StatusOK || socket.Status != port.Status || len(socket.Views) != 2 {
			t.Errorf("%s: %s %v, %s %v", file, port.Status, port.Messages, socket.Status, socket.Messages)
			continue
		}
		for _, id := range []string{"clock", "sources"} {
			if a, b := table(t, port, id), table(t, socket, id); a != b {
				t.Errorf("%s, %s:\n%s\nthrough the socket:\n%s", file, id, a, b)
			}
		}
	}

	// A chrony whose local port is closed, recorded as a whole.
	doc := recorded(t, "no-port").read(t, withClients)
	if doc.Status != contract.StatusOK || len(doc.Views) != 3 {
		t.Fatal(doc.Status, doc.Messages)
	}
	if got := table(t, doc, "clock"); !strings.HasPrefix(got, "yes|web.example.org (203.0.113.10)|") {
		t.Error(got)
	}
	got := table(t, doc, "sources")
	for _, want := range []string{"kea.example.org|203.0.113.11|combined|", "nowhere.example.org||unresolved|0||||\n", "web.example.org|203.0.113.10|selected|"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is not in\n%s", want, got)
		}
	}
	if strings.Count(got, "\n") != 3 {
		t.Errorf("the empty places of the pool are listed:\n%s", got)
	}
	if got := table(t, doc, "clients"); !strings.HasPrefix(got, "203.0.113.12|") {
		t.Error(got)
	}
}

// An answer of the socket serves for five minutes, with its age. One that shows
// a problem serves less, at first. The local port is asked each time.
func TestKept(t *testing.T) {
	f, at := recorded(t, "no-port"), now
	asked := 0
	m, err := NewFor(System{Run: f.Run, Now: func() time.Time { return at }, Socket: func(ctx context.Context, path string) ([]byte, error) {
		asked++
		return f.Socket(ctx, path)
	}}, json.RawMessage(throughSocket))
	if err != nil {
		t.Fatal(err)
	}
	first := table(t, m.Read(t.Context()), "sources")
	at = now.Add(299 * time.Second)
	if doc := m.Read(t.Context()); asked != 1 || !doc.ReadAt.Equal(at) || !doc.DataAt.Equal(now) || table(t, doc, "sources") != first {
		t.Errorf("asked %d times, read at %s, given at %s", asked, doc.ReadAt, doc.DataAt)
	}
	at = now.Add(5 * time.Minute)
	if doc := m.Read(t.Context()); asked != 2 || !doc.DataAt.Equal(at) {
		t.Errorf("asked %d times, given at %s", asked, doc.DataAt)
	}
	right := f.answers["socket"]
	f.answers["socket"], at = "[tracking]\n[sources]\n[names]\n[clients]\n[end]\n", now.Add(time.Hour)
	for range 2 {
		if doc := m.Read(t.Context()); doc.DataAt != nil || doc.Status != contract.StatusUnavailable {
			t.Error(doc.Status, doc.DataAt)
		}
		at = at.Add(30 * time.Second)
	}
	// It starts again: the first answer says that its clock is not right yet.
	_, others, _ := strings.Cut(right, "\n[sources]\n")
	f.answers["socket"], at = "[tracking]\n00000000,,0,0.0,0.0,0.0,0.0,0.0,0.0,0.0,1.0,1.0,0.0,Not synchronised\n[sources]\n"+others, now.Add(2*time.Hour)
	if doc := m.Read(t.Context()); asked != 5 || !strings.HasPrefix(table(t, doc, "clock"), "no") {
		t.Errorf("asked %d times: %v", asked, doc.Messages)
	}
	f.answers["socket"], at = right, at.Add(time.Minute+20*time.Second)
	if doc := m.Read(t.Context()); asked != 6 || !strings.HasPrefix(table(t, doc, "clock"), "yes") {
		t.Errorf("asked %d times, a clock that is right again is not seen", asked)
	}
	f = recorded(t, "no-port")
	r := &reader{System: System{Socket: f.Socket}}
	if raw, err := r.listen(t.Context()); err != nil || strings.Contains(string(raw), "203.0.113.12") || !strings.HasSuffix(string(raw), "[clients]\n[end]\n") {
		t.Errorf("the clients are kept without being asked for: %v\n%s", err, raw)
	}
	if doc := recorded(t, "4.9").read(t, `{}`); doc.DataAt != nil {
		t.Error("the local port gives an age:", doc.DataAt)
	}
}

// The service must ask what this module expects, in the same order, and never a
// question that changes something.
func TestService(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "packaging", "faraman-chrony@.service"))
	if err != nil {
		t.Fatal(err)
	}
	want := "\nExecStart=/bin/sh -c '\\\n"
	for i, question := range []string{"-c -n tracking", "-c -n sources -a", "-c -N sources -a", "-c -n -m clients activity"} {
		want += `  echo "[` + sections[i] + `]"; /usr/bin/chronyc ` + question + "; \\\n"
	}
	want += `  echo "[end]"'` + "\n"
	if !strings.Contains(string(b), want) || strings.Count(string(b), "\nExec") != 1 || len(sections) != 5 {
		t.Errorf("the service does not only hold:%s", want)
	}
}

// A name is only given to a source when it is surely its own.
func TestNamesFromSocket(t *testing.T) {
	const names = "[names]\n^,+,kea.example.org,"
	for change, to := range map[string]string{
		names:                               "[names]\n",
		names + "5":                         "[names]\n^,+,203.0.113.11,5",
		"[names]\n^":                        "[names]\n=",
		"^,?,nowhere.example.org,0,6,0,429": "^,?,203.0.113.9,0,6,0,429",
		"[names]\n":                         "[names]\n501 Not authorised\n",
	} {
		f := recorded(t, "no-port")
		whole := f.answers["socket"]
		f.answers["socket"] = strings.Replace(whole, change, to, 1)
		if f.answers["socket"] == whole {
			t.Fatalf("%q is not in the recording", change)
		}
		doc := f.read(t, throughSocket)
		if doc.Status != contract.StatusOK {
			t.Errorf("%q: %s %v", to, doc.Status, doc.Messages)
		}
		if got := table(t, doc, "sources"); strings.Contains(got, "kea.example.org") || !strings.Contains(got, "|203.0.113.11|combined|") {
			t.Errorf("%q:\n%s", to, got)
		}
	}
}

func TestSpecialCases(t *testing.T) {
	for _, c := range []struct{ file, view, want string }{
		// The names are those of the configuration, and the free places of a pool are left out.
		{"names", "clock", "yes|time1.example.org (198.51.100.2)|3|"},
		{"names", "sources", "time1.example.org|198.51.100.2|selected|"},
		{"names", "sources", "nowhere.example.org||unresolved|0||||\n"},
		{"names", "sources", "pool.example.org|198.51.100.46|combined|"},
		{"lost", "clock", "no|||||\n"},
		{"lost", "sources", "nowhere.example.org||unresolved|0||||\nabsent.example.org||unresolved|0||||\n"},
		{"local", "clock", "local||8|||\n"},
		{"devices", "sources", "GPS||device|silent|0||||\n"},
		{"devices", "sources", "|198.51.100.46|peer|unusable|2|"},
	} {
		got := table(t, recorded(t, c.file).read(t, `{}`), c.view)
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: %q is not in\n%s", c.file, c.want, got)
		}
		if n := strings.Count(got, "pool.example.org"); c.file == "names" && c.view == "sources" && n != 1 {
			t.Errorf("the pool appears %d times:\n%s", n, got)
		}
	}
}

func TestSourcesThatStopped(t *testing.T) {
	f := recorded(t, "4.6.1")
	f.replace("sources -a", "^,?,198.51.100.2,2,4,0,310,-0.000004,-0.000005,0.000045\n")
	doc := f.read(t, `{}`)
	if got := table(t, doc, "clock"); !strings.HasPrefix(got, "alone|") {
		t.Error(got)
	}
	if got := table(t, doc, "sources"); !strings.Contains(got, "|silent|0|2026-12-29T10:29:50Z|") {
		t.Error(got)
	}
}

func TestFarOff(t *testing.T) {
	for offset, want := range map[string]string{"-0.9": "yes|", "1.5": "far|", "-3600.0": "far|"} {
		f := recorded(t, "4.9")
		f.replace("tracking", "C6336402,198.51.100.2,3,1798540426.9,"+offset+",0,0,0,0,0,0,0,8.0,Normal\n")
		if got := table(t, f.read(t, `{}`), "clock"); !strings.HasPrefix(got, want) {
			t.Errorf("%s: %s", offset, got)
		}
	}
	// Without a source, this matters more.
	f := recorded(t, "4.9")
	f.replace("tracking", "C6336402,198.51.100.2,3,1798540426.9,5,0,0,0,0,0,0,0,8.0,Normal\n")
	f.replace("sources -a", "")
	doc := f.read(t, `{}`)
	if got := table(t, doc, "clock"); !strings.HasPrefix(got, "alone|") || doc.Views[0].Columns[1].Title["en"] != "Last source followed" {
		t.Error(got)
	}
}

// Two places without a name are not taken for the same pool.
func TestNamelessPlaces(t *testing.T) {
	const line = "^,?,ID#000000000%s,0,6,0,4294967295,0.0,0.0,0.0\n"
	f := recorded(t, "4.9")
	f.replace("sources -a", strings.ReplaceAll(line, "%s", "1")+strings.ReplaceAll(line, "%s", "2"))
	if got, want := table(t, f.read(t, `{}`), "sources"), "ID#0000000001||unresolved|0||||\nID#0000000002||unresolved|0||||\n"; got != want {
		t.Errorf("%s\nwanted:\n%s", got, want)
	}
}

func TestNoAnswer(t *testing.T) {
	stopped := recorded(t, "no-port").read(t, `{}`)
	if stopped.Status != contract.StatusUnavailable || !strings.Contains(stopped.Messages[0]["en"], "cmdport 0") {
		t.Error(stopped.Status, stopped.Messages)
	}
	for _, settings := range []string{`{}`, throughSocket} {
		absent := (&fake{}).read(t, settings)
		if absent.Status != contract.StatusUnavailable || !strings.Contains(absent.Messages[0]["en"], "not installed") {
			t.Error(absent.Status, absent.Messages)
		}
	}
	const silent = "506 Cannot talk to daemon\n"
	for answer, want := range map[string]string{
		// Recorded with chrony stopped.
		"[tracking]\n[sources]\n[names]\n[clients]\n[end]\n":                                                         "it is stopped, or the service",
		"[tracking]\n" + silent + "[sources]\n" + silent + "[names]\n" + silent + "[clients]\n" + silent + "[end]\n": "it is stopped, or the service",
		"[":                        "not recognised",
		"[tracking]\n":             "faraman-chrony@",
		"[tracking]\n1\n[sources]": "faraman-chrony@",
	} {
		f := recorded(t, "no-port")
		f.answers["socket"] = answer
		if doc := f.read(t, throughSocket); len(doc.Views) != 0 || !strings.Contains(doc.Messages[0]["en"], want) {
			t.Errorf("%q: %s %v", answer, doc.Status, doc.Messages)
		}
	}
	closed := recorded(t, "4.9")
	closed.fail = errors.New("permission denied")
	if doc := closed.read(t, throughSocket); doc.Status != contract.StatusUnavailable || !strings.Contains(doc.Messages[0]["en"], "/run/faraman-chrony.sock does not answer the agent") {
		t.Error(doc.Status, doc.Messages)
	}
	f := recorded(t, "4.9")
	f.replace("tracking", "501 Not authorised\n")
	if doc := f.read(t, `{}`); doc.Status != contract.StatusUnavailable || !strings.Contains(doc.Messages[0]["en"], "opencommands") {
		t.Error(doc.Status, doc.Messages)
	}
}

func TestUnknownAnswers(t *testing.T) {
	for question, answers := range map[string][]string{
		"tracking": {"a\n", "a\nb\n", "502 Something new\n",
			"C6336402,198.51.100.2,3,1798540426.9,x,0,0,0,0,0,0,0,8.0,Normal\n",
			"C6336402,198.51.100.2,3,1798540426.9,NaN,0,0,0,0,0,0,0,8.0,Normal\n",
			"C6336402,198.51.100.2,3,1798540426.9,0,0,0,0,0,0,0,0,8.0,Something new\n",
			"C6336402,198.51.100.2,3,1798540426.9,0,0,0,0,0,0,0,0,8.0,Normal,more\n"},
		"sources -a": {"a\n", "^,!,198.51.100.2,2,4,377,6,0,0,0\n", "@,*,198.51.100.2,2,4,377,6,0,0,0\n",
			"^,*,time.example.org,2,4,377,6,0,0,0\n", "^,*,198.51.100.2,2,4,9,6,0,0,0\n", "^,*,198.51.100.2,2,4,777,6,0,0,0\n"},
	} {
		for _, answer := range answers {
			f := recorded(t, "4.9")
			f.replace(question, answer)
			if doc := f.read(t, withClients); doc.Status != contract.StatusUnsupported || len(doc.Views) != 0 {
				t.Errorf("%s: %q is accepted: %s %v", question, answer, doc.Status, doc.Messages)
			}
		}
	}
}

func TestClientsLeftOut(t *testing.T) {
	doc := recorded(t, "4.9").read(t, `{}`)
	if doc.Status != contract.StatusOK || len(doc.Views) != 2 {
		t.Error("the list is asked for without the setting", doc.Status, doc.Messages)
	}
	cut := recorded(t, "4.9")
	cut.answers["socket"] = "198.51.100.102,29,0,4,127,0,0,0,127,4294967295\n198.51\n"
	short := recorded(t, "4.9")
	short.answers["socket"] = "198.51.100.102,29,0,4,127,0,0,0,127,4294967295\n"
	silent := recorded(t, "4.9")
	silent.answers["socket"] = "506 Cannot talk to daemon\n"
	for want, f := range map[string]*fake{
		"noclientlog": recorded(t, "no-list"), "was cut short": cut, "or was cut": short, "did not give the list": silent,
	} {
		doc := f.read(t, withClients)
		if doc.Status != contract.StatusPartial || len(doc.Views) != 2 || !strings.Contains(doc.Messages[0]["en"], want) {
			t.Errorf("%s: %s %v", want, doc.Status, doc.Messages)
		}
	}
}

func TestClients(t *testing.T) {
	f := recorded(t, "4.9")
	f.answers["socket"] = "2001:db8::7,40,3,-2,1,10,0,0,127,4294967295\n198.51.100.9,1,0,127,127,4294967295,0,0,127,4294967295\n1,0,0,0,0\n"
	want := "198.51.100.9|||1|0\n2001:db8::7|2026-12-29T10:34:50Z|0|40|3\n"
	if got := table(t, f.read(t, withClients), "clients"); got != want {
		t.Errorf("%s\nwanted:\n%s", got, want)
	}
	f.answers["socket"] = "1,0,0,0,0\n"
	if got := table(t, f.read(t, withClients), "clients"); got != "" {
		t.Error(got)
	}
}

// The agent must only ask, and through the port that cannot change anything.
func TestQuestions(t *testing.T) {
	f := recorded(t, "names")
	f.read(t, `{}`)
	want := []string{"chronyc --version", "tracking", "sources -a", "-m sourcename 198.51.100.2 sourcename ID#0000000002"}
	if len(f.asked) != len(want) {
		t.Fatal(f.asked)
	}
	for i, q := range f.asked {
		if !strings.Contains(q, want[i]) || i > 0 && !strings.HasPrefix(q, "chronyc -c -n -h 127.0.0.1,::1 ") {
			t.Error(q)
		}
	}
	f = recorded(t, "names")
	if f.read(t, withClients); len(f.asked) != 1 || f.asked[0] != "chronyc --version" {
		t.Error("the local port is asked as well:", f.asked)
	}
	f = recorded(t, "4.9")
	f.replace("sources -a", "^,*,fe80::1%eth0 delete,2,4,377,6,0,0,0\n")
	f.read(t, `{}`)
	if slices.ContainsFunc(f.asked, func(q string) bool { return strings.Contains(q, "sourcename") }) {
		t.Error(f.asked)
	}
}

func TestSettings(t *testing.T) {
	for _, bad := range []string{`{"socket": "faraman-chrony.sock"}`, `{"socket": 1}`, `{"clients": true}`, `{"unknown": true}`} {
		if _, err := New(json.RawMessage(bad)); err == nil {
			t.Error("accepted:", bad)
		}
	}
	if _, err := New(nil); err != nil {
		t.Error(err)
	}
}

func FuzzAnswers(f *testing.F) {
	f.Add("C6336402,198.51.100.2,3,1798540426.96,-0.0000097,0.0,0.0,0.031,-0.035,1.845,0.0001,0.00002,8.0,Normal",
		"^,*,198.51.100.2,2,3,377,7,0.000007771,0.000008197,0.000051629", "198.51.100.101,10,0,4,127,7,0,0,127,4294967295\n2,0,0,0,0")
	f.Add("7F7F0101,,8,1.0,0,0,0,0,0,0,0,0,0,Normal", "#,?,GPS,0,4,0,4294967295,0,0,0", "519 Client logging is not active in the daemon")
	f.Fuzz(func(t *testing.T, tracking, sources, clients string) {
		run := func(_ context.Context, _ string, args ...string) ([]byte, int, error) {
			switch args[len(args)-1] {
			case "tracking":
				return []byte(tracking), 0, nil
			case "-a":
				return []byte(sources), 0, nil
			}
			return []byte("time.example.org\n"), 0, nil
		}
		socket := func(context.Context, string) ([]byte, error) {
			return []byte("[tracking]\n" + tracking + "\n[sources]\n" + sources + "\n[names]\n" + clients + "\n[clients]\n" + clients + "\n[end]\n"), nil
		}
		for _, settings := range []string{`{}`, withClients} {
			m, err := NewFor(System{Run: run, Now: func() time.Time { return now }, Socket: socket}, json.RawMessage(settings))
			if err != nil {
				t.Fatal(err)
			}
			doc := m.Read(t.Context())
			doc.Contract, doc.ID, doc.Module = contract.Version, "chrony", "chrony"
			if err := doc.Validate(); err != nil {
				t.Error(err)
			}
		}
	})
}
