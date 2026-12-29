package chrony

import (
	"context"
	"encoding/json"
	"errors"
	"net"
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

func (f *fake) Socket(context.Context, string) ([]byte, error) {
	return []byte(f.answers["socket"]), f.fail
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

const withClients = `{"clients_socket": "/run/faraman-chrony.sock"}`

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

func TestNoAnswer(t *testing.T) {
	stopped := recorded(t, "no-port").read(t, `{}`)
	if stopped.Status != contract.StatusUnavailable || !strings.Contains(stopped.Messages[0]["en"], "cmdport 0") {
		t.Error(stopped.Status, stopped.Messages)
	}
	absent := (&fake{}).read(t, `{}`)
	if absent.Status != contract.StatusUnavailable || !strings.Contains(absent.Messages[0]["en"], "not installed") {
		t.Error(absent.Status, absent.Messages)
	}
	f := recorded(t, "4.9")
	f.replace("tracking", "501 Not authorised\n")
	if doc := f.read(t, `{}`); doc.Status != contract.StatusUnavailable || !strings.Contains(doc.Messages[0]["en"], "opencommands") {
		t.Error(doc.Status, doc.Messages)
	}
}

func TestUnknownAnswers(t *testing.T) {
	for question, answers := range map[string][]string{
		"tracking": {"", "a\n", "a\nb\n", "502 Something new\n",
			"C6336402,198.51.100.2,3,1798540426.9,x,0,0,0,0,0,0,0,8.0,Normal\n",
			"C6336402,198.51.100.2,3,1798540426.9,NaN,0,0,0,0,0,0,0,8.0,Normal\n",
			"C6336402,198.51.100.2,3,1798540426.9,0,0,0,0,0,0,0,0,8.0,Something new\n",
			"C6336402,198.51.100.2,3,1798540426.9,0,0,0,0,0,0,0,0,8.0,Normal,more\n"},
		"sources -a": {"a\n", "^,!,198.51.100.2,2,4,377,6,0,0,0\n", "@,*,198.51.100.2,2,4,377,6,0,0,0\n",
			"^,*,time.example.org,2,4,377,6,0,0,0\n", "^,*,198.51.100.2,2,4,9,6,0,0,0\n"},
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
	cut.answers["socket"] = "198.51.100.102,29,0,4,127,0,0,0,127,4294967295\n198.51"
	short := recorded(t, "4.9")
	short.answers["socket"] = "198.51.100.102,29,0,4,127,0,0,0,127,4294967295\n"
	closed := recorded(t, "4.9")
	closed.fail = errors.New("permission denied")
	silent := recorded(t, "4.9")
	silent.answers["socket"] = "506 Cannot talk to daemon\n"
	for want, f := range map[string]*fake{
		"noclientlog": recorded(t, "no-list"), "was cut short": cut, "or was cut": short, "installation guide": closed, "does not answer the agent": silent,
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
	f.read(t, withClients)
	want := []string{"chronyc --version", "tracking", "sources -a", "-m sourcename 198.51.100.2 sourcename ID#0000000002"}
	if len(f.asked) != len(want) {
		t.Fatal(f.asked)
	}
	for i, q := range f.asked {
		if !strings.Contains(q, want[i]) || i > 0 && !strings.HasPrefix(q, "chronyc -c -n -h 127.0.0.1,::1 ") {
			t.Error(q)
		}
	}
	f = recorded(t, "4.9")
	f.replace("sources -a", "^,*,fe80::1%eth0 delete,2,4,377,6,0,0,0\n")
	f.read(t, `{}`)
	if slices.ContainsFunc(f.asked, func(q string) bool { return strings.Contains(q, "sourcename") }) {
		t.Error(f.asked)
	}
}

func TestSettings(t *testing.T) {
	for _, bad := range []string{`{"clients_socket": "faraman-chrony.sock"}`, `{"clients_socket": 1}`, `{"unknown": true}`} {
		if _, err := New(json.RawMessage(bad)); err == nil {
			t.Error("accepted:", bad)
		}
	}
	if _, err := New(nil); err != nil {
		t.Error(err)
	}
}

func TestReadSocket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s")
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", path)
	if err != nil {
		t.Skip("no Unix socket here:", err)
	}
	defer l.Close()
	go func() {
		if c, err := l.Accept(); err == nil {
			_, _ = c.Write([]byte("1,0,0,0,0\n"))
			_ = c.Close()
		}
	}()
	if out, err := readSocket(t.Context(), path); err != nil || string(out) != "1,0,0,0,0\n" {
		t.Error(string(out), err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := readSocket(ctx, path); err == nil { // nobody accepts any more
		t.Error("a silent socket is accepted")
	}
	if _, err := readSocket(t.Context(), path+"-absent"); err == nil {
		t.Error("an absent socket is accepted")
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
		m, err := NewFor(System{Run: run, Now: func() time.Time { return now },
			Socket: func(context.Context, string) ([]byte, error) { return []byte(clients), nil }}, json.RawMessage(withClients))
		if err != nil {
			t.Fatal(err)
		}
		doc := m.Read(t.Context())
		doc.Contract, doc.ID, doc.Module = contract.Version, "chrony", "chrony"
		if err := doc.Validate(); err != nil {
			t.Error(err)
		}
	})
}
