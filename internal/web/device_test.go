package web

import (
	"html"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/MrThomish/faraman/internal/collector"
	"github.com/MrThomish/faraman/internal/contract"
)

const (
	cardA = "00:00:5e:00:53:0a"
	cardB = "00:00:5e:00:53:0b"
	cardC = "00:00:5e:00:53:0c"
)

var at = time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)

func clock(hour int) string {
	return at.Add(time.Duration(hour-12) * time.Hour).Format(time.RFC3339)
}

// reads is a source that was read and that has one table. Columns are written
// with their type: "ip:ip".
func reads(name, view, columns string, device *contract.Device, rows ...string) collector.State {
	v := contract.View{ID: view, Kind: contract.KindTable, Title: contract.Text{"en": view}, Device: device, Rows: [][]string{}}
	for one := range strings.FieldsSeq(columns) {
		id, kind, _ := strings.Cut(one, ":")
		c := contract.Column{ID: id, Title: contract.Text{"en": id}, Type: contract.Type(kind)}
		if c.Type == contract.TypeState {
			c.States = map[string]contract.State{"on": {Label: contract.Text{"en": "on"}, Tone: contract.ToneGood}, "off": {Label: contract.Text{"en": "off"}, Tone: contract.ToneNeutral}}
		}
		v.Columns = append(v.Columns, c)
	}
	for _, row := range rows {
		v.Rows = append(v.Rows, strings.Split(row, "|"))
	}
	return collector.State{Source: collector.Source{ID: strings.ToLower(name), Name: name}, LastTry: at, LastSuccess: at,
		Documents: []collector.Document{{Document: contract.Document{Contract: contract.Version, ID: "d", Title: contract.Text{"en": "D"}, Status: contract.StatusOK, ReadAt: at, Views: []contract.View{v}}}}}
}

func leases(name string, rows ...string) collector.State {
	return reads(name, "leases", "ip:ip name:text mac:mac state:state start:time", &contract.Device{Name: "name", Brief: []string{"state"},
		Holds: &contract.Holds{Address: "ip", State: "state", While: []string{"on"}, Since: "start"}}, rows...)
}

func clients(rows ...string) collector.State {
	return reads("NTP", "clients", "address:ip last:time", &contract.Device{Brief: []string{"last"}, Uses: &contract.Uses{Address: "address", Last: "last"}}, rows...)
}

func guests(macs [][]string, rows ...string) collector.State {
	return reads("PVE", "guests", "name:text id:text state:state", &contract.Device{Name: "name", MACs: macs, Brief: []string{"id", "state"}}, rows...)
}

func sessions(rows ...string) collector.State {
	return reads("VPN", "sessions", "device:text tunnel:ip", &contract.Device{Name: "device"}, rows...)
}

// summary writes a page on one line: what is certain, then what is not.
func summary(t *testing.T, mac string, states ...collector.State) string {
	t.Helper()
	for _, st := range states {
		for i := range st.Documents {
			if err := st.Documents[i].Validate(); err != nil {
				t.Fatal(err)
			}
		}
	}
	p := locale{Lang: "en", zone: time.UTC, now: at}.gather(states, mac)
	out := []string{strings.TrimSpace(p.Name + " " + strings.Join(p.IPs, "+"))}
	write := func(mark string, blocks []deviceBlock) {
		for _, b := range blocks {
			var parts []string
			for _, part := range b.Parts {
				var cells []string
				for _, one := range part {
					cells = append(cells, one.Title+"="+one.Cell.Text)
				}
				parts = append(parts, strings.Join(cells, " "))
			}
			if b.Before {
				mark += "before "
			}
			if b.Kept != "" {
				mark += "old "
			}
			out = append(out, mark+b.Source+" "+strings.Join(parts, " / "))
		}
	}
	write("", p.Blocks)
	write("? ", p.Unsure)
	return strings.Join(out, "; ")
}

func TestWhatIsTiedToADevice(t *testing.T) {
	failing := func(st collector.State) collector.State {
		st.Failure = collector.ReasonRefused
		return st
	}
	kept := func(st collector.State) collector.State {
		st.Documents[0].Kept, st.Documents[0].KeptFrom = true, at
		return st
	}
	older := func(st collector.State) collector.State {
		st.Documents[0].Views[0].Device = nil
		return st
	}
	lease := "192.0.2.1|box|" + cardA + "|on|" + clock(9)
	for name, c := range map[string]struct {
		states []collector.State
		want   string
	}{
		"nothing": {[]collector.State{leases("DHCP", "192.0.2.2|other|"+cardB+"|on|"+clock(9))}, ""},
		"a lease": {[]collector.State{leases("DHCP", lease, "192.0.2.2|other|"+cardB+"|on|"+clock(9))}, "box 192.0.2.1; DHCP state=on"},
		// Its address may belong to another device now.
		"an expired lease": {[]collector.State{leases("DHCP", "192.0.2.1|box|"+cardA+"|off|"+clock(9)), clients("192.0.2.1|" + clock(11))},
			"box; DHCP ip=192.0.2.1 state=off"},
		"a request":          {[]collector.State{leases("DHCP", lease), clients("192.0.2.9|"+clock(11), "192.0.2.1|"+clock(11))}, "box 192.0.2.1; DHCP state=on; NTP last=2027-01-02 11:00"},
		"an older request":   {[]collector.State{leases("DHCP", lease), clients("192.0.2.1|" + clock(8))}, "box 192.0.2.1; DHCP state=on; before NTP last=2027-01-02 08:00"},
		"a request, undated": {[]collector.State{leases("DHCP", lease), clients("192.0.2.1|")}, "box 192.0.2.1; DHCP state=on"},
		// Two networks can use the same addresses.
		"the same address twice": {[]collector.State{leases("DHCP", lease), leases("SITE", "192.0.2.1|other|"+cardB+"|on|"+clock(9)), clients("192.0.2.1|" + clock(11))},
			"box 192.0.2.1; DHCP state=on"},
		// Two servers that share their leases say the same thing.
		"the same lease twice": {[]collector.State{leases("DHCP", lease), leases("DHCP2", "192.0.2.1|box|"+cardA+"|on|"+clock(7)), clients("192.0.2.1|" + clock(8))},
			"box 192.0.2.1; DHCP state=on; DHCP2 state=on; NTP last=2027-01-02 08:00"},
		"a server that fails": {[]collector.State{failing(leases("DHCP", lease)), clients("192.0.2.1|" + clock(11))}, "box; old DHCP ip=192.0.2.1 state=on"},
		"data that was kept":  {[]collector.State{kept(leases("DHCP", lease)), clients("192.0.2.1|" + clock(11))}, "box; old DHCP ip=192.0.2.1 state=on"},
		"two leases": {[]collector.State{leases("DHCP", lease, "198.51.100.1|box|"+cardA+"|off|"+clock(2))},
			"box 192.0.2.1; DHCP ip=192.0.2.1 state=on / ip=198.51.100.1 state=off"},
		// A machine with two cards is one device, with the leases of both.
		"two cards": {[]collector.State{leases("DHCP", lease, "198.51.100.1||"+cardB+"|on|"+clock(9)), guests([][]string{{cardB, cardA}, {cardC}}, "box|100|on", "other|101|on")},
			"box 192.0.2.1+198.51.100.1; DHCP ip=192.0.2.1 name=box mac=" + cardA + " state=on / ip=198.51.100.1 mac=" + cardB + " state=on; PVE id=100 state=on"},
		// A restored machine can have the card of the first one. Its other card is
		// not one of this device.
		"one card twice": {[]collector.State{leases("DHCP", lease, "192.0.2.3|third|"+cardC+"|on|"+clock(9)), guests([][]string{{cardA}, {cardA}}, "box|100|on", "copy|101|off")},
			"box 192.0.2.1; DHCP state=on; PVE name=box id=100 state=on / name=copy id=101 state=off"},
		"no card": {[]collector.State{guests([][]string{{}}, "box|100|on")}, ""},
		// An older agent does not say which columns matter, nor what the name is.
		"an older agent": {[]collector.State{older(leases("DHCP", lease)), clients("192.0.2.1|" + clock(11))},
			"; DHCP ip=192.0.2.1 name=box state=on start=2027-01-02 09:00"},
		"the same name": {[]collector.State{sessions("BOX|192.0.2.200", "box2|192.0.2.201", "|192.0.2.202"), leases("DHCP", lease)},
			"box 192.0.2.1; DHCP state=on; ? VPN device=BOX tunnel=192.0.2.200"},
		"no name": {[]collector.State{sessions("|192.0.2.200"), leases("DHCP", "192.0.2.1||"+cardA+"|on|"+clock(9))}, "192.0.2.1; DHCP state=on"},
		"two names": {[]collector.State{leases("DHCP", "192.0.2.1|box.example|"+cardA+"|on|"+clock(9)), guests([][]string{{cardA}}, "vm|100|on"), sessions("vm|192.0.2.200", "box|192.0.2.201")},
			"box.example 192.0.2.1; DHCP state=on; PVE name=vm id=100 state=on; ? VPN device=vm tunnel=192.0.2.200 / device=box tunnel=192.0.2.201"},
	} {
		if got := summary(t, cardA, c.states...); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
	}
}

// Whichever card is asked, only what is known for certain is added to it.
func TestCardsOfAnotherMachine(t *testing.T) {
	states := []collector.State{guests([][]string{{cardA, cardB}, {cardB, cardC}}, "one|100|on", "two|101|on")}
	for mac, want := range map[string]string{
		cardA: "one; PVE id=100 state=on",
		cardB: "one; PVE name=one id=100 state=on / name=two id=101 state=on",
		cardC: "two; PVE id=101 state=on",
	} {
		if got := summary(t, mac, states...); got != want {
			t.Errorf("%s: %s, want %s", mac, got, want)
		}
	}
}

func TestSameName(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"box", "Box", true}, {"box", "box.example", true}, {"box.example", "box", true}, {"box.example", "box.example", true},
		{"box.example", "box.example.org", false}, {"box", "box2", false}, {"", "", false}, {"", ".example", false}, {"box", "", false},
	} {
		if got := sameName(c.a, c.b); got != c.want {
			t.Errorf("%q and %q: %v", c.a, c.b, got)
		}
	}
}

func TestLinksToADevice(t *testing.T) {
	l := locale{Lang: "en", zone: time.UTC, now: at}
	links := func(states []collector.State, i int) string {
		v := &states[i].Documents[0].Views[0]
		table := l.table(v, "/", map[string][]string{"sort": {v.Columns[0].ID}, "dir": {"desc"}})
		linkDevices(&table, v, states)
		var out []string
		for _, row := range table.Rows {
			link := ""
			for n, c := range row {
				if c.Link != "" {
					link += v.Columns[n].ID + ">" + strings.TrimPrefix(strings.ReplaceAll(c.Link, "%3A", ":"), "/device?mac=00:00:5e:00:53:")
				}
			}
			out = append(out, link)
		}
		return strings.Join(out, " ")
	}
	states := []collector.State{
		leases("DHCP", "192.0.2.1|box|"+cardA+"|on|"+clock(9), "192.0.2.2|no card||on|"+clock(9), "192.0.2.3|old|"+cardC+"|off|"+clock(1)),
		guests([][]string{{cardA, cardB}, {}, {cardC}}, "a|100|on", "b|101|on", "|102|on"),
		clients("192.0.2.1|"+clock(11), "192.0.2.3|"+clock(11), "192.0.2.4|"+clock(11), "192.0.2.1|"),
		sessions("box|192.0.2.200"),
	}
	for i, want := range []string{"ip>0c  ip>0a", "  name>0a", "  address>0a ", ""} {
		if got := links(states, i); i == 1 {
			if got != " name>0a id>0c" { // the name that is missing stays last
				t.Errorf("guests: %q", got)
			}
		} else if got != want {
			t.Errorf("%s: %q, want %q", states[i].Name, got, want)
		}
	}
}

// text is the content of a page without its tags.
func text(body string) string {
	_, body, _ = strings.Cut(body, `<main`)
	body, _, _ = strings.Cut(body, `</main>`)
	return plain.Replace(html.UnescapeString(strings.Join(strings.Fields(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(body, " ")), " ")))
}

func TestDevicePage(t *testing.T) {
	s := open(t).signIn()
	body := s.get("/device?mac=02-00-5E-00-00-0D")
	s.has(body, "<title>nas – Appareil – Faraman", `<a href="/s/dhcp/dhcp/leases?q=02%3A00%3A5e%3A00%3A00%3A0d">Baux</a>`,
		`<a href="/s/pve/pve/guests?q=nas">Machines virtuelles</a>`, `<a href="/s/linux/linux/machine">Machine</a>`)
	s.has(text(body), "nas Appareil Actualiser Adresse IP 198.18.10.21 Adresse MAC 02:00:5e:00:00:0d État : Données à jour",
		"Baux DHCP-DEMO État Actif Réservation Réservée Expiration", "Machines virtuelles PVE-DEMO ID 100 État En marche", "Sauvegarde Réussie", "Carte net0 Pont vmbr0",
		"Machine LINUX-DEMO Système Debian GNU/Linux 13 (trixie) Mises à jour en attente 4, dont 3 de sécurité")
	s.lacks(body, "sans certitude")

	s.has(text(s.get("/device?mac=02:00:5e:00:00:00")), "laptop-alice Appareil", "Clients NTP NTP-DEMO Dernière demande",
		"Sous le même nom, sans certitude Un VPN ne donne pas l’adresse MAC de ses appareils.", "Sessions VPN-DEMO Appareil laptop-alice État Connecté")
	s.has(text(s.get("/device?mac=02:00:5e:00:00:01")), "laptop-bob.home.example Appareil", "Pairs WireGuard VPN-DEMO Nom laptop-bob")
	s.has(text(s.get("/device?mac=02:00:5e:00:01:02")), "media Appareil", "Adresses MAC 02:00:5e:00:01:01 02:00:5e:00:01:02", "Adresse MAC 02:00:5e:00:01:02 Carte net1 Pont vmbr1")

	// The way there: the cell that names a row.
	for path, name := range map[string]string{
		"/s/dhcp/dhcp/leases": "198.18.10.21", "/search?q=nas": "198.18.10.21", "/s/dhcp/dhcp/reservations": "nas", "/s/pve/pve/guests": "nas",
		"/s/pve/pve/backups": "nas", "/s/pve/pve/network": "nas", "/s/linux/linux/machine": "nas",
	} {
		if !regexp.MustCompile(`<a class="device" href="/device\?mac=02%3A00%3A5e%3A00%3A00%3A0d"><span class="\w+">` + regexp.QuoteMeta(name) + `</span></a>`).MatchString(s.get(path)) {
			t.Errorf("%s does not lead to the device", path)
		}
	}
	s.has(s.get("/s/ntp/time/clients"), `<a class="device" href="/device?mac=02%3A00%3A5e%3A00%3A00%3A00"><span class="address">198.18.10.100</span></a>`)
	s.has(s.arrange("add", "dhcp/dhcp/leases"), `<a class="device" href="/device?mac=`)
	s.lacks(s.get("/s/vpn/vpn/sessions"), "/device")

	for _, mac := range []string{"", "x", "nas", "02:00:5e:00:00:0"} {
		if resp, body := s.send("GET", "/device?mac="+mac, nil); resp.StatusCode != http.StatusNotFound || !strings.Contains(body, "Page introuvable") {
			t.Errorf("%q: %d", mac, resp.StatusCode)
		}
	}
	resp, body := s.send("GET", "/device?mac=02:00:5e:ff:ff:ff", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Error(resp.StatusCode)
	}
	s.has(body, "<title>Appareil 02:00:5e:ff:ff:ff – Faraman", "Aucun service ne connaît cet appareil")
	s.lacks(body, "Données à jour")

	// What is missing is said, and what is old is not shown as good.
	if err := s.demo.Apply("dhcp", "down"); err != nil {
		t.Fatal(err)
	}
	s.demo.Collector.ReadAll(t.Context())
	body = text(s.get("/device?mac=02:00:5e:00:00:00"))
	s.has(body, "certaines sources ne sont pas entièrement lues : DHCP-DEMO.", "Baux DHCP-DEMO Données anciennes", "Adresse 198.18.10.100 État Actif")
	s.lacks(body, "Données à jour", "Clients NTP")
}

// A device is made of what its reader may see, and nothing says that there is more.
func TestDeviceFollowsTheRights(t *testing.T) {
	s := open(t).as("guest")
	_, known := s.send("GET", "/device?mac=02:00:5e:00:00:00", nil)
	resp, unknown := s.send("GET", "/device?mac=02:00:5e:ff:ff:ff", nil)
	if resp.StatusCode != http.StatusNotFound || text(known) != strings.ReplaceAll(text(unknown), "ff:ff:ff", "00:00:00") {
		t.Errorf("a device that may not be seen: %s", text(known))
	}
	s.lacks(known, "laptop-alice", "198.18.")
}
