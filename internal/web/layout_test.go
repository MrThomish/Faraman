package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/MrThomish/planier/internal/collector"
)

func services(ids ...string) []collector.State {
	var out []collector.State
	for _, id := range ids {
		out = append(out, collector.State{Source: collector.Source{ID: id, Name: strings.ToUpper(id)}})
	}
	return out
}

func TestLayoutIsReadWithCare(t *testing.T) {
	states := services("dhcp", "vpn", "pve")
	for in, want := range map[string]string{
		"":                                "dhcp.vpn.pve",
		"pve.dhcp.vpn":                    "pve.dhcp.vpn",
		"vpn/vpn/sessions.dhcp":           "vpn/vpn/sessions.dhcp.vpn.pve", // the others are new
		"dhcp.-vpn.-pve":                  "dhcp.-vpn.-pve",
		"-dhcp.-vpn.-pve":                 "-dhcp.-vpn.-pve",
		"dhcp.dhcp.-dhcp.vpn/a/b.vpn/a/b": "dhcp.vpn/a/b.vpn.pve",
		"gone.gone/a/b.-gone":             "dhcp.vpn.pve",
		"vpn/a.vpn/.vpn/a/b/c.-vpn/a/b":   "dhcp.vpn.pve",
		"vpn/<b>/x./..--vpn":              "dhcp.vpn.pve",
	} {
		got := parseLayout(in, states).String()
		if got != want {
			t.Errorf("%q becomes %q, want %q", in, got, want)
		}
		if again := parseLayout(got, states).String(); again != got {
			t.Errorf("%q is read back as %q", got, again)
		}
	}
	if got := parseLayout("vpn.vpn/vpn/sessions", nil).String(); got != "" {
		t.Errorf("shown without any service: %q", got)
	}
}

func TestLayoutChanges(t *testing.T) {
	states := services("dhcp", "vpn", "pve")
	y := parseLayout("pve.dhcp.vpn", states)
	// The blocks that stay keep their order, the new ones come last.
	y = y.choose([]string{"dhcp", "vpn/vpn/sessions", "pve", "evil/a/b", "-pve", "x.y"}, states)
	if got := y.String(); got != "pve.dhcp.vpn/vpn/sessions.-vpn" {
		t.Errorf("chosen: %s", got)
	}
	if !y.move("vpn/vpn/sessions", -1) || y.String() != "pve.vpn/vpn/sessions.dhcp.-vpn" {
		t.Errorf("moved: %s", y)
	}
	for _, c := range []struct {
		id string
		by int
	}{{"pve", -1}, {"dhcp", 1}, {"vpn", 1}, {"nothing", 1}} {
		if y.move(c.id, c.by) {
			t.Errorf("%s moved by %d: %s", c.id, c.by, y)
		}
	}
	if got := y.choose(nil, states).String(); got != "-dhcp.-vpn.-pve" {
		t.Errorf("without any block: %s", got)
	}
}

// headings returns the titles of the blocks, in order.
func headings(body string) string {
	var out []string
	for _, m := range regexp.MustCompile(`<h2 id="b-\d+">(.*?)</h2>`).FindAllStringSubmatch(body, -1) {
		out = append(out, regexp.MustCompile(`<[^>]*>`).ReplaceAllString(m[1], ""))
	}
	return strings.Join(out, ", ")
}

func TestCustomizeTheOverview(t *testing.T) {
	s := open(t).signIn()
	change := func(form url.Values) string {
		t.Helper()
		_, body := s.send("POST", "/customize", form)
		return body
	}
	if got := headings(s.get("/")); got != "DHCP-DEMO, VPN-DEMO, PVE-DEMO" {
		t.Errorf("at first: %s", got)
	}

	// Add two tables, remove a service.
	s.has(change(url.Values{"choose": {"yes"}, "block": {"dhcp", "vpn", "vpn/vpn/sessions", "dhcp/dhcp/leases"}}), "Vos choix sont enregistrés")
	body := s.get("/")
	if got := headings(body); got != "DHCP-DEMO, VPN-DEMO, Sessions VPN-DEMO, Baux DHCP-DEMO" {
		t.Errorf("after the choice: %s", got)
	}
	s.has(body, "phone-bob", "10.77.10.20", "Les 10 premières lignes sur 180", "Les 3 sources répondent")
	if n := len(rowHeaders(body)); n != 14 { // 4 sessions and 10 leases
		t.Errorf("%d rows", n)
	}

	// Change the order.
	s.has(change(url.Values{"up": {"vpn/vpn/sessions"}}), "Sessions (VPN-DEMO) est maintenant en position 2 sur 4")
	s.has(change(url.Values{"up": {"vpn/vpn/sessions"}}), "position 1 sur 4")
	s.has(change(url.Values{"down": {"dhcp"}}), "DHCP-DEMO est maintenant en position 3 sur 4")
	want := "Sessions VPN-DEMO, VPN-DEMO, DHCP-DEMO, Baux DHCP-DEMO"
	if got := headings(s.get("/")); got != want {
		t.Errorf("after the moves: %s", got)
	}
	// What makes no sense changes nothing.
	change(url.Values{"up": {"vpn/vpn/sessions"}})
	change(url.Values{"down": {"nothing"}})
	change(url.Values{})
	if got := headings(s.get("/")); got != want {
		t.Errorf("after useless moves: %s", got)
	}

	// A failure is told for a removed service and for a table.
	if body := s.get("/"); strings.Contains(body, "que vous avez retirés") {
		t.Error("a removed service is mentioned while it works")
	}
	s.send("POST", "/demo", url.Values{"source": {"pve"}, "situation": {"down"}})
	s.has(s.get("/"), "retirés de cette page demandent votre attention : PVE-DEMO", "1 source sur 3")
	s.send("POST", "/demo", url.Values{"source": {"vpn"}, "situation": {"down"}})
	s.has(s.get("/"), "phone-bob", "Données anciennes", "2 sources sur 3")

	// Remove everything, then go back to the original view.
	change(url.Values{"choose": {"yes"}})
	body = s.get("/")
	s.has(body, "Vous avez retiré tous les blocs", "retirés de cette page demandent votre attention : VPN-DEMO, PVE-DEMO")
	if got := headings(body); got != "" {
		t.Errorf("left: %s", got)
	}
	change(url.Values{"reset": {"yes"}})
	if got := headings(s.get("/")); got != "DHCP-DEMO, VPN-DEMO, PVE-DEMO" {
		t.Errorf("after going back: %s", got)
	}
}

func TestTableThatCannotBeRead(t *testing.T) {
	s := open(t).signIn()
	base, _ := url.Parse(s.url)
	s.client.Jar.SetCookies(base, []*http.Cookie{{Name: "planier-overview", Value: "vpn/vpn/gone.dhcp"}})
	body := s.get("/")
	if got := headings(body); got != "gone VPN-DEMO, DHCP-DEMO, VPN-DEMO, PVE-DEMO" {
		t.Errorf("blocks: %s", got)
	}
	s.has(body, "Ce tableau ne peut pas être lu pour le moment")
	// It stays among the choices, so that saving does not lose it.
	if body := s.get("/customize"); !regexp.MustCompile(`value="vpn/vpn/gone" checked`).MatchString(body) {
		t.Error("the table is no longer a choice")
	}
}

func TestLayoutFitsInACookie(t *testing.T) {
	s := open(t).signIn()
	wanted := []string{"dhcp"}
	for i := range 150 {
		wanted = append(wanted, "vpn/vpn/a-table-with-a-long-name-"+strconv.Itoa(i))
	}
	_, body := s.send("POST", "/customize", url.Values{"choose": {"yes"}, "block": wanted})
	s.has(body, "trop nombreux")
	if got := headings(s.get("/")); got != "DHCP-DEMO, VPN-DEMO, PVE-DEMO" {
		t.Errorf("something was saved: %s", got)
	}
}
