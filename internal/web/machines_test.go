package web

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MrThomish/faraman/internal/collector"
	"github.com/MrThomish/faraman/internal/contract"
)

// row is the row of a machine in a page, without its tags.
func row(body, name string) string {
	for _, r := range regexp.MustCompile(`(?s)<tr><th scope="row">.*?</tr>`).FindAllString(body, -1) {
		if strings.Contains(r, ">"+name+"<") {
			return strings.Join(strings.Fields(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(plain.Replace(r), " ")), " ")
		}
	}
	return ""
}

// A service and its machine each have their place, and lead to each other.
func TestMachinesAndServicesAreApart(t *testing.T) {
	s := open(t).signIn()
	navigation := regexp.MustCompile(`(?s)<nav class="menu".*?</nav>`)
	home := s.get("/")
	menu := navigation.FindString(home)
	s.has(menu, `<a href="/machines">Machines</a>`, "NTP-DEMO", "/s/dhcp/dhcp/leases")
	s.lacks(menu, "/linux/", "LINUX-DEMO")

	body := s.get("/machines")
	s.has(body, "<title>Machines", `<a href="/machines" aria-current="page">`)
	if n := len(rowHeaders(body)); n != 4 || row(body, "PVE-DEMO") != "" {
		t.Errorf("%d machines", n)
	}
	for name, want := range map[string]string{
		"DHCP-DEMO":  "Debian GNU/Linux 13 (trixie) Aucune Pas de raison connue Aucun 40 % Aucune différence",
		"VPN-DEMO":   "Debian GNU/Linux 13 (trixie) 4, dont 3 de sécurité Oui, pour utiliser un noyau plus récent Aucun 57 % 37 différences",
		"LINUX-DEMO": "Debian GNU/Linux 13 (trixie) 4, dont 3 de sécurité Oui, pour utiliser un noyau plus récent 1 94 % Aucune différence",
	} {
		if got := row(body, name); got != name+" "+want {
			t.Errorf("%s\nwant %s", got, want)
		}
		if row(home, name) != row(body, name) {
			t.Errorf("%s differs on the overview", name)
		}
	}

	body = s.get("/s/dhcp/dhcp/leases")
	s.has(body, `<a class="button plain" href="/s/dhcp/linux/machine">Voir sa machine</a>`)
	s.lacks(body, "Toutes les machines", "Lu sur cette machine")
	s.lacks(s.get("/s/pve/pve/guests"), "Voir sa machine")

	body = s.get("/s/vpn/linux/machine")
	s.has(body, "Toutes les machines", `<a href="/machines" aria-current="true">`, "Lu sur cette machine", "Agent Faraman, version test",
		`<a href="/s/vpn/vpn/sessions">VPN (OpenVPN)</a>, <a href="/s/vpn/wireguard/peers">VPN (WireGuard)</a>`)
	s.lacks(body, "Voir sa machine")
	s.lacks(s.get("/s/linux/linux/machine"), "Lu sur cette machine")
}

// The rights are those of the sources: whoever sees the VPN sees its machine.
func TestMachinesFollowTheRights(t *testing.T) {
	s := open(t).as("guest")
	for _, path := range []string{"/", "/machines"} {
		_, body := s.send("GET", path, nil, "Cookie", "faraman-overview=@machines.linux/linux/machine.dhcp/linux/machine")
		if row(body, "VPN-DEMO") == "" || strings.Count(body, `<th scope="row">`) != 1 {
			t.Errorf("%s: %v", path, rowHeaders(body))
		}
	}
}

func TestMachinesThatCannotBeRead(t *testing.T) {
	s := open(t).signIn()
	situation := func(source, name string) {
		s.send("POST", "/demo", url.Values{"source": {source}, "situation": {name}})
	}
	situation("dhcp", "down")
	situation("linux", "down")
	for _, path := range []string{"/", "/machines"} {
		body := s.get(path)
		if got := row(body, "LINUX-DEMO"); !strings.Contains(got, "Lecture impossible Données anciennes") || !strings.Contains(got, "4, dont 3 de sécurité") {
			t.Errorf("%s: %s", path, got)
		}
		if got := row(body, "VPN-DEMO"); strings.Contains(got, "Données") {
			t.Errorf("%s: %s", path, got)
		}
	}
	s.has(s.get("/s/linux/linux/machine"), "l’agent ne fonctionne pas", "Données anciennes")

	// Without the list, the overview still names the machine that fails. That of
	// the DHCP is told by its service.
	s.arrange("remove", "@machines")
	s.has(s.get("/"), "supprimées de cette page demandent votre attention : LINUX-DEMO.", "2 sources sur 5")
	situation("linux", "ok")
	situation("dhcp", "ok")
	s.has(s.get("/"), "Les 5 sources répondent.")

	// An older agent has its version told once: beside its service, or beside
	// its machine when there is no service.
	situation("dhcp", "other-agent")
	s.lacks(row(s.get("/machines"), "DHCP-DEMO"), "0.0.1")
	s.has(s.get("/s/dhcp/linux/machine"), "L’agent est en version 0.0.1 de Faraman")
}

func TestTheMachinesAreABlock(t *testing.T) {
	s := open(t).signIn()
	is := func(body, want string) {
		t.Helper()
		if got := headings(body); got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
	body := s.arrange("move", "@machines", "to", "0")
	is(body, "Machines, DHCP-DEMO, VPN-DEMO, PVE-DEMO, NTP-DEMO")
	s.has(body, "« Machines » est maintenant en position 1 sur 5")
	body = s.arrange("remove", "@machines")
	is(body, "DHCP-DEMO, VPN-DEMO, PVE-DEMO, NTP-DEMO")
	s.has(body, "« Machines » a été supprimé de cette page", "Annuler", `name="block" value="@machines"`)
	is(s.get("/"), "DHCP-DEMO, VPN-DEMO, PVE-DEMO, NTP-DEMO")
	is(s.arrange("add", "@machines", "to", "1"), "DHCP-DEMO, Machines, VPN-DEMO, PVE-DEMO, NTP-DEMO")
	// A table of a machine is still a block like the others.
	body = s.arrange("add", "linux/linux/disks")
	is(body, "DHCP-DEMO, Machines, VPN-DEMO, PVE-DEMO, NTP-DEMO, Disques LINUX-DEMO")
	s.has(body, "/srv/files")
}

// machine is a source whose agent reads a machine, and perhaps a service.
func machine(id string, tone contract.Tone, more ...string) collector.State {
	st := collector.State{Source: collector.Source{ID: id, Name: strings.ToUpper(id)}, LastTry: time.Now(), LastSuccess: time.Now()}
	add := func(module string, v contract.View) {
		st.Documents = append(st.Documents, collector.Document{Document: contract.Document{ID: module, Module: module,
			Title: contract.Text{"en": module}, Status: contract.StatusOK, ReadAt: time.Now(), Views: []contract.View{v}}})
	}
	for _, module := range more {
		add(module, contract.View{ID: "table", Kind: contract.KindTable})
	}
	add(machineModule, contract.View{ID: "machine", Kind: contract.KindFacts, Rows: [][]string{{"x"}},
		Columns: []contract.Column{{ID: "state", Type: contract.TypeState, Title: contract.Text{"en": "State"},
			States: map[string]contract.State{"x": {Label: contract.Text{"en": "Found"}, Tone: tone}}}}})
	return st
}

func TestLayoutWithMachines(t *testing.T) {
	alone, beside := machine("files", contract.ToneGood), machine("dhcp", contract.ToneGood, "kea")
	states := []collector.State{beside, alone}
	for in, want := range map[string]string{
		"":                               "dhcp.@machines",
		"files.dhcp":                     "dhcp.@machines", // the block of a machine, before they were together
		"-files.dhcp":                    "dhcp.@machines",
		"@machines.dhcp":                 "@machines.dhcp",
		"-@machines.dhcp":                "dhcp.-@machines",
		"@machines/a/b.-@machines/a/b":   "dhcp.@machines",
		"files/linux/machine.-@machines": "files/linux/machine.dhcp.-@machines",
	} {
		got := parseLayout(in, states).String()
		if got != want {
			t.Errorf("%q becomes %q, want %q", in, got, want)
		}
		if again := parseLayout(got, states).String(); again != got {
			t.Errorf("%q is read back as %q", got, again)
		}
	}
	if got := parseLayout("@machines", services("vpn")).String(); got != "vpn" {
		t.Errorf("machines without a machine: %q", got)
	}
}

func TestListOfMachines(t *testing.T) {
	l := locale{Lang: "en", zone: time.UTC, now: time.Now()}
	names := func(list *machineList) string {
		var out []string
		for _, r := range list.Rows {
			out = append(out, r.Name)
		}
		return strings.Join(out, " ")
	}
	var states []collector.State
	for i := range 12 {
		states = append(states, machine(fmt.Sprintf("m%02d", i), contract.ToneGood))
	}
	states[10] = machine("m10", contract.ToneWarning)
	states[11].Failure = collector.ReasonRefused
	// All of them follow the configuration. Some of them, those to look at first.
	if got := l.machines(states, "", 12); names(got) != "M00 M01 M02 M03 M04 M05 M06 M07 M08 M09 M10 M11" {
		t.Errorf("all: %s", names(got))
	}
	if got := l.machines(states, "", 4); names(got) != "M10 M11 M00 M01" || got.Total != 12 {
		t.Errorf("first: %s of %d", names(got), got.Total)
	}
	// An older agent does not have every column, and a machine that was never
	// read has no page.
	older := machine("old", contract.ToneGood)
	older.Documents[0].Views[0].Columns[0].ID = "other"
	never := machine("never", contract.ToneGood)
	never.Documents[0].Status, never.Documents[0].Views = contract.StatusUnavailable, nil
	got := l.machines([]collector.State{states[0], older, never}, "", 9)
	if len(got.Columns) != 2 || slices.ContainsFunc(got.Rows, func(r machineRow) bool { return len(r.Cells) != 2 }) {
		t.Fatalf("columns: %+v", got)
	}
	if !got.Rows[1].Cells[0].Empty || got.Rows[1].Cells[1].Empty || !got.Rows[2].Cells[0].Empty {
		t.Errorf("cells: %+v", got.Rows)
	}
	if got.Rows[2].Link != "" || got.Rows[2].Health == nil || got.Rows[0].Link == "" {
		t.Errorf("links: %+v", got.Rows)
	}
}

func TestNoMachineNoPage(t *testing.T) {
	if hasMachines(services("vpn")) || amongMachines(services("vpn"), "/machines") != "" {
		t.Error("machines without a machine")
	}
	s := open(t).signIn()
	if resp, _ := s.send("GET", "/machines/x", nil); resp.StatusCode != http.StatusNotFound {
		t.Error(resp.StatusCode)
	}
}
