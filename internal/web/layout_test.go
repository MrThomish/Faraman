package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/MrThomish/faraman/internal/collector"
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
	for _, c := range []struct {
		change func()
		want   string
	}{
		{func() { y.place("vpn/vpn/sessions", 0) }, "vpn/vpn/sessions.pve.dhcp.vpn"},
		{func() { y.place("vpn/vpn/sessions", 2) }, "pve.dhcp.vpn/vpn/sessions.vpn"},
		{func() { y.place("vpn", -5) }, "vpn.pve.dhcp.vpn/vpn/sessions"},
		{func() { y.place("vpn", 99) }, "pve.dhcp.vpn/vpn/sessions.vpn"},
		{func() { y.remove("pve") }, "dhcp.vpn/vpn/sessions.vpn.-pve"},
		{func() { y.remove("vpn/vpn/sessions") }, "dhcp.vpn.-pve"},
		{func() { y.place("pve", 1) }, "dhcp.pve.vpn"},
		{func() { y.remove("dhcp"); y.remove("pve"); y.remove("vpn") }, "-dhcp.-pve.-vpn"},
	} {
		c.change()
		if got := y.String(); got != c.want {
			t.Errorf("%s, want %s", got, c.want)
		}
		if got := parseLayout(y.String(), states).String(); got != c.want {
			t.Errorf("read back as %s, want %s", got, c.want)
		}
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

func (s *site) arrange(do, block string, more ...string) string {
	s.Helper()
	form := url.Values{"do": {do}, "block": {block}}
	for i := 0; i < len(more); i += 2 {
		form.Set(more[i], more[i+1])
	}
	resp, body := s.send("POST", "/layout", form)
	if resp.StatusCode != http.StatusOK {
		s.Fatalf("%s %s: %d", do, block, resp.StatusCode)
	}
	return body
}

func TestArrangeTheOverview(t *testing.T) {
	s := open(t).signIn()
	is := func(body, want string) {
		t.Helper()
		if got := headings(body); got != want {
			t.Errorf("%s, want %s", got, want)
		}
		if got := headings(s.get("/")); got != want {
			t.Errorf("not kept: %s, want %s", got, want)
		}
	}
	first := s.get("/")
	is(first, "DHCP-DEMO, VPN-DEMO, PVE-DEMO, NTP-DEMO, Machines")
	if strings.Contains(first, "Rétablir la vue") || strings.Contains(first, `id="notice"`) {
		t.Error("the original view speaks of changes")
	}
	// What is offered is what is missing.
	s.has(first, `name="block" value="vpn/vpn/sessions"><svg`)
	if strings.Contains(first, `name="block" value="vpn"><svg`) {
		t.Error("a service that is shown is offered")
	}

	body := s.arrange("add", "vpn/vpn/sessions")
	is(body, "DHCP-DEMO, VPN-DEMO, PVE-DEMO, NTP-DEMO, Machines, Sessions VPN-DEMO")
	s.has(body, "« Sessions (VPN-DEMO) » a été ajouté, en position 6 sur 6", "phone-bob", "Rétablir la vue")
	if strings.Contains(body, `name="block" value="vpn/vpn/sessions"><svg`) {
		t.Error("a table that is shown is offered")
	}
	body = s.arrange("add", "dhcp/dhcp/leases", "to", "1")
	is(body, "DHCP-DEMO, Baux DHCP-DEMO, VPN-DEMO, PVE-DEMO, NTP-DEMO, Machines, Sessions VPN-DEMO")
	s.has(body, "198.18.10.20", "Les 10 premières lignes sur 180", "Les 5 sources répondent")
	if n := len(rowHeaders(body)); n != 18 { // 4 sessions, 10 leases and 4 machines
		t.Errorf("%d rows", n)
	}

	body = s.arrange("move", "vpn/vpn/sessions", "to", "0", "y", "350")
	is(body, "Sessions VPN-DEMO, DHCP-DEMO, Baux DHCP-DEMO, VPN-DEMO, PVE-DEMO, NTP-DEMO, Machines")
	s.has(body, "« Sessions (VPN-DEMO) » est maintenant en position 1 sur 7")
	is(s.arrange("after", "vpn/vpn/sessions"), "DHCP-DEMO, Sessions VPN-DEMO, Baux DHCP-DEMO, VPN-DEMO, PVE-DEMO, NTP-DEMO, Machines")
	is(s.arrange("before", "pve"), "DHCP-DEMO, Sessions VPN-DEMO, Baux DHCP-DEMO, PVE-DEMO, VPN-DEMO, NTP-DEMO, Machines")
	is(s.arrange("remove", "dhcp/dhcp/leases"), "DHCP-DEMO, Sessions VPN-DEMO, PVE-DEMO, VPN-DEMO, NTP-DEMO, Machines")

	// Removing says so, and can be undone at the same place.
	body = s.arrange("remove", "dhcp")
	is(body, "Sessions VPN-DEMO, PVE-DEMO, VPN-DEMO, NTP-DEMO, Machines")
	s.has(body, "« DHCP-DEMO » a été supprimé de cette page", "Annuler", `name="to" value="0"`)
	is(s.arrange("add", "dhcp", "to", "0"), "DHCP-DEMO, Sessions VPN-DEMO, PVE-DEMO, VPN-DEMO, NTP-DEMO, Machines")

	// What makes no sense changes nothing, and says nothing.
	for _, c := range [][]string{{"move", "nothing", "to", "0"}, {"add", "nothing"}, {"add", "linux"}, {"add", "vpn"}, {"add", "vpn/<b>/x"}, {"remove", "dhcp/dhcp/leases"}, {"explode", "vpn"}, {"", ""}} {
		if body := s.arrange(c[0], c[1], c[2:]...); strings.Contains(body, `id="notice"`) {
			t.Errorf("%v is told as done", c)
		}
	}
	for _, q := range []string{"did=add&block=nothing", "did=remove&block=vpn&at=0", "did=remove&block=gone&at=0", "did=remove&block=dhcp/dhcp/leases", "did=move&block=pve/pve/guests", "did=x&block=vpn"} {
		if strings.Contains(s.get("/?"+q), `id="notice"`) {
			t.Errorf("%s is told as done", q)
		}
	}
	is(s.get("/"), "DHCP-DEMO, Sessions VPN-DEMO, PVE-DEMO, VPN-DEMO, NTP-DEMO, Machines")

	// A failure is told for a removed service and for a table.
	s.arrange("remove", "pve")
	if body := s.get("/"); strings.Contains(body, "que vous avez supprimées") {
		t.Error("a removed service is mentioned while it works")
	}
	s.send("POST", "/demo", url.Values{"source": {"pve"}, "situation": {"down"}})
	s.has(s.get("/"), "supprimées de cette page demandent votre attention : PVE-DEMO", "1 source sur 5")
	s.send("POST", "/demo", url.Values{"source": {"vpn"}, "situation": {"down"}})
	s.has(s.get("/"), "phone-bob", "Données anciennes", "2 sources sur 5")

	// Remove everything, then go back to the original view.
	s.arrange("remove", "vpn")
	s.arrange("remove", "vpn/vpn/sessions")
	s.arrange("remove", "ntp")
	s.arrange("remove", "@machines")
	body = s.arrange("remove", "dhcp")
	is(body, "")
	s.has(body, "Vous avez tout supprimé de cette page", "supprimées de cette page demandent votre attention : VPN-DEMO, PVE-DEMO")
	body = s.arrange("reset", "")
	is(body, "DHCP-DEMO, VPN-DEMO, PVE-DEMO, NTP-DEMO, Machines")
	s.has(body, "La vue d’origine est rétablie")
}

func TestFocusFollowsTheBlock(t *testing.T) {
	for _, c := range []struct {
		did      string
		at, last int
		want     string
	}{
		{"before", 1, 3, "before"}, {"before", 0, 3, "after"}, {"after", 1, 3, "after"}, {"after", 3, 3, "before"},
		{"move", 2, 3, "handle"}, {"add", 3, 3, "handle"}, {"before", 0, 0, "handle"}, {"remove", 1, 3, ""}, {"", 1, 3, ""},
	} {
		if got := focus(c.did, c.at, c.last); got != c.want {
			t.Errorf("%s at %d of %d: %q, want %q", c.did, c.at, c.last, got, c.want)
		}
	}
}

func TestTableThatCannotBeRead(t *testing.T) {
	s := open(t).signIn()
	base, _ := url.Parse(s.url)
	s.client.Jar.SetCookies(base, []*http.Cookie{{Name: "faraman-overview", Value: "vpn/vpn/gone.dhcp"}})
	body := s.get("/")
	if got := headings(body); got != "gone VPN-DEMO, DHCP-DEMO, VPN-DEMO, PVE-DEMO, NTP-DEMO, Machines" {
		t.Errorf("blocks: %s", got)
	}
	s.has(body, "Ce tableau ne peut pas être lu pour le moment")
	// It can be moved and removed like the others.
	s.has(s.arrange("after", "vpn/vpn/gone"), "« gone (VPN-DEMO) » est maintenant en position 2 sur 6")
	s.has(s.arrange("remove", "vpn/vpn/gone"), "« gone (VPN-DEMO) » a été supprimé")
}

func TestLayoutFitsInACookie(t *testing.T) {
	s := open(t).signIn()
	long := "dhcp.vpn.pve"
	for i := 0; len(long) < maxLayout-20; i++ {
		long += ".vpn/vpn/a-table-with-a-long-name-" + strconv.Itoa(i)
	}
	base, _ := url.Parse(s.url)
	s.client.Jar.SetCookies(base, []*http.Cookie{{Name: "faraman-overview", Value: long, Path: "/"}})
	before := headings(s.get("/"))
	s.has(s.arrange("add", "vpn/vpn/another-table-with-a-long-name-that-does-not-fit"), "trop nombreux")
	if got := headings(s.get("/")); got != before {
		t.Error("something was saved")
	}
}
