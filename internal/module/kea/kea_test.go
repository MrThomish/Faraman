package kea

import (
	"context"
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
)

// Fixtures leases-*.csv were written by real Kea servers of the version in
// their name, with fictional clients. See docs/testing.md.

func load(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func setup(t *testing.T, conf string, files map[string]string) *reader {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if conf != "" {
		write("kea.conf", conf)
	}
	for suffix, content := range files {
		write("kea-leases4.csv"+suffix, content)
	}
	return &reader{
		settings: settings{ConfigFile: filepath.Join(dir, "kea.conf"), LeaseFile: filepath.Join(dir, "kea-leases4.csv")},
		// A few minutes after the fixtures were written.
		now: func() time.Time { return time.Unix(1798466000, 0) },
	}
}

func read(t *testing.T, r *reader) contract.Document {
	t.Helper()
	d := r.Read(context.Background())
	d.Contract, d.ID, d.Module = contract.Version, "dhcp", "kea-dhcp4"
	if err := d.Validate(); err != nil {
		t.Fatalf("invalid document: %v", err)
	}
	return d
}

func view(t *testing.T, d contract.Document, id string) contract.View {
	t.Helper()
	for _, v := range d.Views {
		if v.ID == id {
			return v
		}
	}
	t.Fatalf("view %s is missing", id)
	return contract.View{}
}

// cell returns a cell of the row whose first column is key.
func cell(t *testing.T, v contract.View, key, column string) string {
	t.Helper()
	for i, c := range v.Columns {
		if c.ID != column {
			continue
		}
		for _, row := range v.Rows {
			if row[0] == key {
				return row[i]
			}
		}
	}
	t.Fatalf("view %s: no cell %s/%s", v.ID, key, column)
	return ""
}

func TestRealLeaseFiles(t *testing.T) {
	for _, version := range []string{"2.6.3", "3.0.3"} {
		t.Run(version, func(t *testing.T) {
			d := read(t, setup(t, load(t, "kea-dhcp4.conf"), map[string]string{"": load(t, "leases-"+version+".csv")}))
			if d.Status != contract.StatusOK || len(d.Messages) > 0 {
				t.Fatalf("status %s, messages %v", d.Status, d.Messages)
			}
			leases := view(t, d, "leases")
			if len(leases.Rows) != 7 {
				t.Errorf("%d leases, want 7", len(leases.Rows))
			}
			for _, want := range [][3]string{
				{"192.0.2.100", "name", "laptop"},
				{"192.0.2.100", "mac", "00:00:5e:00:53:01"},
				{"192.0.2.100", "state", "active"},
				{"192.0.2.100", "reserved", "no"},
				{"192.0.2.10", "reserved", "yes"},
				{"192.0.2.106", "state", "declined"},
				{"192.0.2.106", "mac", ""},
			} {
				if got := cell(t, leases, want[0], want[1]); got != want[2] {
					t.Errorf("%s %s = %q, want %q", want[0], want[1], got, want[2])
				}
			}
			for _, row := range leases.Rows {
				if row[0] == "192.0.2.105" {
					t.Error("a released lease is still listed")
				}
			}
			subnets := view(t, d, "subnets")
			if got := cell(t, subnets, "192.0.2.0/24", "used"); got != "6" {
				t.Errorf("used = %s, want 6", got)
			}
			if got := cell(t, view(t, d, "reservations"), "printer", "lease"); got != "yes" {
				t.Errorf("printer lease = %s", got)
			}
			if got := cell(t, view(t, d, "reservations"), "camera", "lease"); got != "no" {
				t.Errorf("camera lease = %s", got)
			}
		})
	}
}

func TestConfigurationInheritance(t *testing.T) {
	d := read(t, setup(t, load(t, "kea-dhcp4.conf"), map[string]string{"": load(t, "leases-3.0.3.csv")}))
	subnets := view(t, d, "subnets")
	for _, want := range [][3]string{
		{"192.0.2.0/24", "gateway", "192.0.2.1"},
		{"192.0.2.0/24", "size", "100"},
		{"192.0.2.0/24", "lifetime", "3600"},
		{"198.51.100.0/24", "gateway", "198.51.100.1"},
		{"198.51.100.0/24", "network", "guests"},
		{"198.51.100.0/24", "lifetime", "1800"},
		{"198.51.100.0/24", "size", "64"},
		{"198.51.100.0/24", "pools", "198.51.100.128 – 198.51.100.191"},
	} {
		if got := cell(t, subnets, want[0], want[1]); got != want[2] {
			t.Errorf("%s %s = %q, want %q", want[0], want[1], got, want[2])
		}
	}
	options := view(t, d, "options")
	if got := cell(t, options, "domain-name", "code"); got != "15" {
		t.Errorf("code = %q", got)
	}
	if len(options.Rows) != 4 || options.Rows[2][0] != "routers" || options.Rows[2][4] != "guests" {
		t.Errorf("options = %v", options.Rows)
	}
}

func TestRawConfigurationStaysOnTheMachine(t *testing.T) {
	conf := strings.Replace(load(t, "kea-dhcp4.conf"), `"type": "memfile"`, `"type": "memfile", "password": "SECRET-MARKER"`, 1)
	d := read(t, setup(t, conf, map[string]string{"": load(t, "leases-3.0.3.csv")}))
	out, _ := json.Marshal(d)
	if strings.Contains(string(out), "SECRET-MARKER") {
		t.Fatal("a field that is not displayed left the module")
	}
	// Nor may it leak through an error message.
	d = read(t, setup(t, `{"Dhcp4": {"valid-lifetime": "SECRET-MARKER"}}`, nil))
	out, _ = json.Marshal(d)
	if strings.Contains(string(out), "SECRET-MARKER") {
		t.Fatal("an error message quotes the configuration")
	}
}

const header = "address,hwaddr,client_id,valid_lifetime,expire,subnet_id,fqdn_fwd,fqdn_rev,hostname,state,user_context,pool_id\n"

func row(ip, name string) string {
	return ip + ",00:00:5e:00:53:01,,3600,1798469000,1,0,0," + name + ",0,,0\n"
}

func TestCleanupFiles(t *testing.T) {
	names := func(files map[string]string) string {
		var out []string
		for _, r := range view(t, read(t, setup(t, load(t, "kea-dhcp4.conf"), files)), "leases").Rows {
			out = append(out, r[0]+"="+r[1])
		}
		return strings.Join(out, " ")
	}
	// Before the cleanup ends: previous file, then input, then current.
	got := names(map[string]string{
		".2": header + row("192.0.2.101", "old") + row("192.0.2.102", "old"),
		".1": header + row("192.0.2.102", "newer") + row("192.0.2.103", "newer"),
		"":   header + row("192.0.2.103", "newest"),
	})
	if want := "192.0.2.101=old 192.0.2.102=newer 192.0.2.103=newest"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	// Once ".completed" exists, Kea ignores the two others.
	got = names(map[string]string{
		".completed": header + row("192.0.2.101", "clean"),
		".2":         header + row("192.0.2.102", "ignored"),
		".1":         header + row("192.0.2.102", "ignored"),
		"":           header,
	})
	if want := "192.0.2.101=clean"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestDoubtfulLeaseFiles(t *testing.T) {
	conf := load(t, "kea-dhcp4.conf")
	short := "address,hwaddr,client_id,valid_lifetime,expire,subnet_id,fqdn_fwd,fqdn_rev,hostname\n"
	for name, c := range map[string]struct {
		file   string
		status contract.Status
		rows   int // -1: the view must be absent
	}{
		"line being written":   {header + row("192.0.2.1", "a") + "192.0.2.2,00:00", contract.StatusOK, 1},
		"damaged line":         {header + row("192.0.2.1", "a") + "garbage\n", contract.StatusPartial, 1},
		"bad number":           {header + "192.0.2.1,,,x,y,1,0,0,a,0,,0\n", contract.StatusPartial, 0},
		"absurd date":          {header + "192.0.2.1,,,3600,99999999999999,1,0,0,a,0,,0\n", contract.StatusPartial, 0},
		"empty file":           {"", contract.StatusOK, 0},
		"header only":          {header, contract.StatusOK, 0},
		"old format":           {short + "192.0.2.1,00:00:5e:00:53:01,,3600,1798469000,1,0,0,a\n", contract.StatusOK, 1},
		"future column":        {strings.TrimSpace(header) + ",colour\n" + strings.TrimSpace(row("192.0.2.1", "a")) + ",blue\n", contract.StatusPartial, 1},
		"renamed column":       {strings.Replace(header, "hostname", "label", 1), contract.StatusPartial, -1},
		"another kind of file": {"hello\nworld\n", contract.StatusPartial, -1},
		"IPv6 leases":          {header + "2001:db8::1,,,3600,1798469000,1,0,0,a,0,,0\n", contract.StatusPartial, 0},
		"binary":               {"\x00\x01\x02\n", contract.StatusPartial, -1},
	} {
		t.Run(name, func(t *testing.T) {
			d := read(t, setup(t, conf, map[string]string{"": c.file}))
			if d.Status != c.status {
				t.Errorf("status %s, want %s", d.Status, c.status)
			}
			if d.Status != contract.StatusOK && len(d.Messages) == 0 {
				t.Error("no explanation")
			}
			rows := -1
			for _, v := range d.Views {
				if v.ID == "leases" {
					rows = len(v.Rows)
				}
			}
			if rows != c.rows {
				t.Errorf("%d rows, want %d", rows, c.rows)
			}
		})
	}
}

func TestLeaseStates(t *testing.T) {
	file := header +
		"192.0.2.1,00:00:5e:00:53:01,,3600,1798465999,1,0,0,late,0,,0\n" +
		"192.0.2.2,00:00:5e:00:53:02,,4294967295,6093432000,1,0,0,forever,0,,0\n" +
		"192.0.2.3,00:00:5e:00:53:03,,3600,1798469000,1,0,0,future,9,,0\n" +
		"192.0.2.4,00:00:5e:00:53:04,,3600,1798469000,1,0,0,a&#x2cb,3,,0\n"
	v := view(t, read(t, setup(t, load(t, "kea-dhcp4.conf"), map[string]string{"": file})), "leases")
	for _, want := range [][3]string{
		{"192.0.2.1", "state", "expired"},
		{"192.0.2.2", "state", "permanent"},
		{"192.0.2.2", "expires", ""},
		{"192.0.2.3", "state", "unknown"},
		{"192.0.2.4", "state", "released"},
		{"192.0.2.4", "name", "a,b"},
	} {
		if got := cell(t, v, want[0], want[1]); got != want[2] {
			t.Errorf("%s %s = %q, want %q", want[0], want[1], got, want[2])
		}
	}
}

func TestSourcesThatCannotBeRead(t *testing.T) {
	good := map[string]string{"": load(t, "leases-3.0.3.csv")}
	conf := load(t, "kea-dhcp4.conf")
	for name, c := range map[string]struct {
		conf   string
		files  map[string]string
		status contract.Status
	}{
		"nothing exists":         {"", nil, contract.StatusUnavailable},
		"configuration missing":  {"", good, contract.StatusPartial},
		"leases missing":         {conf, nil, contract.StatusPartial},
		"include directive":      {`{"Dhcp4": {<?include "subnets.json"?>}}`, good, contract.StatusPartial},
		"DHCPv6 configuration":   {`{"Dhcp6": {}}`, nil, contract.StatusUnsupported},
		"cut short":              {conf[:200], nil, contract.StatusUnsupported},
		"bad pool":               {`{"Dhcp4":{"subnet4":[{"subnet":"192.0.2.0/24","pools":[{"pool":"x"}]}]}}`, good, contract.StatusPartial},
		"leases in a database":   {`{"Dhcp4":{"lease-database":{"type":"mysql"}}}`, good, contract.StatusPartial},
		"hosts in a database":    {`{"Dhcp4":{"hosts-database":{"type":"mysql"}}}`, good, contract.StatusPartial},
		"subnets without number": {`{"Dhcp4":{"subnet4":[{"subnet":"192.0.2.0/24"}]}}`, good, contract.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			d := read(t, setup(t, c.conf, c.files))
			if d.Status != c.status {
				t.Errorf("status %s, want %s (%v)", d.Status, c.status, d.Messages)
			}
			if d.Status != contract.StatusOK && len(d.Messages) == 0 {
				t.Error("no explanation")
			}
		})
	}
}

// labels gives what the reader sees in a column, for each row.
func labels(t *testing.T, v contract.View, column string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for i, c := range v.Columns {
		if c.ID != column {
			continue
		}
		for _, row := range v.Rows {
			out[row[0]] = row[i]
			if s, ok := c.States[row[i]]; ok {
				out[row[0]] = s.Label["en"]
			}
		}
		return out
	}
	t.Fatalf("view %s: no column %s", v.ID, column)
	return nil
}

func same4(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s of %s: %q instead of %q", what, k, got[k], w)
		}
	}
}

// A reservation is for a device, not only for an address.
func TestReservationsAndLeases(t *testing.T) {
	const conf = `{"Dhcp4": {
		"subnet4": [
			{"id": 1, "subnet": "192.0.2.0/24", "reservations": [
				{"hostname": "right", "hw-address": "00005e005301", "ip-address": "192.0.2.10"},
				{"hostname": "stolen", "hw-address": "0x00005E005302", "ip-address": "192.0.2.11"},
				{"hostname": "elsewhere", "hw-address": "00 00 5e 00 53 03", "ip-address": "192.0.2.12"},
				{"hostname": "absent", "hw-address": "00:00:5e:00:53:04", "ip-address": "192.0.2.13"},
				{"hostname": "by client", "client-id": "01:0a:0B:c", "ip-address": "192.0.2.14"},
				{"hostname": "by text", "client-id": "'box'", "ip-address": "192.0.2.15"},
				{"hostname": "by duid", "duid": "00:03:00:01:0a", "ip-address": "192.0.2.16"},
				{"hostname": "by circuit", "circuit-id": "0a", "ip-address": "192.0.2.17"},
				{"hostname": "by circuit, free", "circuit-id": "0b", "ip-address": "192.0.2.18"},
				{"hostname": "conflict", "hw-address": "00:00:5e:00:53:05", "ip-address": "192.0.2.19"},
				{"hostname": "name only", "hw-address": "00:00:5e:00:53:06"},
				{"hostname": "no client id kept", "client-id": "0a0b", "ip-address": "192.0.2.21"}
			]},
			{"id": 2, "subnet": "198.51.100.0/24", "reservations-in-subnet": false, "reservations": [
				{"hostname": "off", "hw-address": "00:00:5e:00:53:07", "ip-address": "198.51.100.10"}
			]}
		],
		"reservations": [{"hostname": "global", "hw-address": "00:00:5e:00:53:08"}]
	}}`
	line := func(ip, mac, client, subnet, state string) string {
		return ip + "," + mac + "," + client + ",3600,1798469000," + subnet + ",0,0,," + state + ",,0\n"
	}
	file := header +
		line("192.0.2.10", "00:00:5e:00:53:01", "", "1", "0") +
		line("192.0.2.11", "00:00:5e:00:53:99", "", "1", "0") +
		line("192.0.2.112", "00:00:5e:00:53:03", "", "1", "0") +
		line("192.0.2.14", "00:00:5e:00:53:20", "01:0a:0b:0c", "1", "0") +
		line("192.0.2.15", "00:00:5e:00:53:21", "62:6f:78", "1", "0") +
		line("192.0.2.16", "00:00:5e:00:53:22", "ff:00:00:00:01:00:03:00:01:0a", "1", "0") +
		line("192.0.2.17", "00:00:5e:00:53:23", "", "1", "0") +
		line("192.0.2.19", "", "", "1", "1") +
		line("192.0.2.120", "00:00:5e:00:53:06", "", "1", "0") +
		line("192.0.2.21", "00:00:5e:00:53:24", "", "1", "0") +
		line("192.0.2.150", "00:00:5e:00:53:08", "", "1", "0") +
		line("198.51.100.10", "00:00:5e:00:53:07", "", "2", "0") +
		line("203.0.113.1", "00:00:5e:00:53:01", "", "9", "0")
	d := read(t, setup(t, conf, map[string]string{"": file}))
	same4(t, "lease", labels(t, view(t, d, "reservations"), "lease"), map[string]string{
		"right": "Active", "stolen": "Address held by another device", "elsewhere": "Active, with another address", "absent": "None",
		"by client": "Active", "by text": "Active", "by duid": "Active", "by circuit": "", "by circuit, free": "", "conflict": "Address conflict",
		"name only": "Active", "no client id kept": "", "off": "Reservation not used by Kea", "global": "Reservation not used by Kea",
	})
	same4(t, "reservation", labels(t, view(t, d, "leases"), "reserved"), map[string]string{
		"192.0.2.10": "Reserved", "192.0.2.11": "Reserved for another device", "192.0.2.112": "Another address is reserved for this device",
		"192.0.2.14": "Reserved", "192.0.2.16": "Reserved", "192.0.2.17": "", "192.0.2.19": "", "192.0.2.21": "",
		"192.0.2.120": "Dynamic, device has a reservation without address", "192.0.2.150": "Dynamic", "198.51.100.10": "Dynamic", "203.0.113.1": "",
	})
	same4(t, "MAC address", labels(t, view(t, d, "reservations"), "mac"), map[string]string{
		"right": "00:00:5e:00:53:01", "stolen": "00:00:5e:00:53:02", "elsewhere": "00:00:5e:00:53:03", "by client": "",
	})

	// Where the reservations of all the networks count, from the least to the
	// most precise place.
	for change, want := range map[string]string{
		`"reservations-global": true, "subnet4"`: "Active", `"reservation-mode": "global", "subnet4"`: "Active", `"reservation-mode": "all", "subnet4"`: "Reservation not used by Kea",
	} {
		d := read(t, setup(t, strings.Replace(conf, `"subnet4"`, change, 1), map[string]string{"": file}))
		same4(t, "lease with "+change, labels(t, view(t, d, "reservations"), "lease"), map[string]string{"global": want})
	}
	d = read(t, setup(t, strings.Replace(conf, `"id": 1,`, `"id": 1, "reservations-global": true,`, 1), map[string]string{"": file}))
	same4(t, "lease", labels(t, view(t, d, "reservations"), "lease"), map[string]string{"global": "Active", "right": "Active"})
}

// A file that Kea would refuse, because of a slip of the keyboard, must not hide
// the rest: Kea reads one separator only.
func TestReservationWithWrongAddress(t *testing.T) {
	d := read(t, setup(t, `{"Dhcp4": {"subnet4": [{"id": 1, "subnet": "192.0.2.0/24", "reservations": [
		{"hostname": "right", "hw-address": "00:00:5e:00:53:01"}, {"hostname": "mixed", "hw-address": "00:00:5e:00-53:02"},
		{"hostname": "long", "hw-address": "000102030405060708090a0b0c0d0e0f1011121314"}, {"hostname": "word", "hw-address": "printer"}
	]}]}}`, map[string]string{"": header}))
	same4(t, "MAC address", labels(t, view(t, d, "reservations"), "mac"), map[string]string{
		"right": "00:00:5e:00:53:01", "mixed": "", "long": "", "word": "",
	})
}

// Kea moves devices between the subnets of a shared network.
func TestReservationInSharedNetwork(t *testing.T) {
	const conf = `{"Dhcp4": {"shared-networks": [{"name": "floor", "subnet4": [
		{"id": 1, "subnet": "192.0.2.0/24", "reservations": [{"hostname": "a", "hw-address": "00:00:5e:00:53:01", "ip-address": "192.0.2.10"}]},
		{"id": 2, "subnet": "198.51.100.0/24"}]}]}}`
	d := read(t, setup(t, conf, map[string]string{"": header + "198.51.100.7,00:00:5e:00:53:01,,3600,1798469000,2,0,0,,0,,0\n"}))
	same4(t, "lease", labels(t, view(t, d, "reservations"), "lease"), map[string]string{"a": "Active, with another address"})
	same4(t, "reservation", labels(t, view(t, d, "leases"), "reserved"), map[string]string{"198.51.100.7": "Another address is reserved for this device"})
}

// The gateway is only given when every device of the subnet receives it.
func TestGateway(t *testing.T) {
	routers := func(more string) string { return `"option-data": [{"name": "routers"` + more + `}]` }
	const own = `, "data": "192.0.2.1"`
	for name, c := range map[string]struct{ global, class, subnet, pool, want string }{
		"subnet":                  {"", "", routers(own), "", "192.0.2.1"},
		"all networks":            {routers(own), "", "", "", "192.0.2.1"},
		"class before networks":   {routers(own), routers(`, "data": "192.0.2.2"`), "", "", ""},
		"subnet before class":     {"", routers(`, "data": "192.0.2.2"`), routers(own), "", "192.0.2.1"},
		"class only":              {"", routers(own), "", "", ""},
		"another one in the pool": {"", "", routers(own), routers(`, "data": "192.0.2.2"`), ""},
		"the same in the pool":    {"", "", routers(own), routers(own), "192.0.2.1"},
		"for some classes":        {"", "", routers(own + `, "client-classes": ["phones"]`), "", ""},
		"never sent, with data":   {"", "", routers(own + `, "never-send": true`), "", "192.0.2.1"},
		"never sent, without":     {routers(own), "", routers(`, "never-send": true`), "", ""},
		"none":                    {"", "", "", "", ""},
	} {
		join := func(s string) string {
			if s != "" {
				s = ", " + s
			}
			return s
		}
		conf := `{"Dhcp4": {"client-classes": [{"name": "phones"` + join(c.class) + `}], "subnet4": [{"id": 1, "subnet": "192.0.2.0/24"` + join(c.subnet) +
			`, "pools": [{"pool": "192.0.2.10-192.0.2.20"` + join(c.pool) + `}]}]` + join(c.global) + `}}`
		d := read(t, setup(t, conf, map[string]string{"": header}))
		if got := cell(t, view(t, d, "subnets"), "192.0.2.0/24", "gateway"); got != c.want {
			t.Errorf("%s: %q instead of %q", name, got, c.want)
		}
	}
}

func TestSubnetDefaults(t *testing.T) {
	const conf = `{"Dhcp4": {"subnet4": [{"id": 0, "subnet": "192.0.2.0/24"}, {"id": 2, "subnet": "198.51.100.0/24", "valid-lifetime": 4294967295}]}}`
	d := read(t, setup(t, conf, map[string]string{"": header + row("192.0.2.30", "a")}))
	v := view(t, d, "subnets")
	if got := cell(t, v, "192.0.2.0/24", "lifetime"); got != "7200" {
		t.Errorf("default lease time: %q", got)
	}
	if got := cell(t, v, "198.51.100.0/24", "lifetime"); got != "" {
		t.Errorf("endless lease time: %q", got)
	}
	// Up to 2.4, Kea numbers the subnets whose number is 0.
	if got := cell(t, v, "192.0.2.0/24", "id") + cell(t, view(t, d, "leases"), "192.0.2.30", "subnet"); got != "192.0.2.0/24" {
		t.Errorf("subnet without a number: %q", got)
	}
}

// One wrong subnet hides them all, rather than those that follow it.
func TestWrongSubnet(t *testing.T) {
	d := read(t, setup(t, `{"Dhcp4": {"subnet4": [{"id": 1, "subnet": "192.0.2.0/24"}, {"id": 2, "subnet": "x"}]}}`, map[string]string{"": header}))
	for _, v := range d.Views {
		if v.ID != "leases" {
			t.Errorf("the view %s is shown", v.ID)
		}
	}
	if d.Status != contract.StatusPartial || !strings.Contains(d.Messages[0]["fr"], "étendue « x » incorrecte") {
		t.Errorf("%s %v", d.Status, d.Messages)
	}
}

func TestOtherLeaseFile(t *testing.T) {
	files := map[string]string{"": header}
	for name, status := range map[string]contract.Status{
		"/var/lib/kea/other.csv": contract.StatusPartial, "other.csv": contract.StatusPartial, "kea-leases4.csv": contract.StatusOK, "": contract.StatusOK,
	} {
		r := setup(t, `{"Dhcp4": {"lease-database": {"type": "memfile", "name": "`+name+`"}}}`, files)
		if d := read(t, r); d.Status != status {
			t.Errorf("%q: %s %v", name, d.Status, d.Messages)
		}
	}
	// The same file by another path.
	r := setup(t, "", files)
	link := filepath.Join(filepath.Dir(r.LeaseFile), "link")
	if err := os.Symlink(filepath.Dir(r.LeaseFile), link); err != nil {
		t.Skip(err)
	}
	if !sameFile(filepath.Join(link, "kea-leases4.csv"), r.LeaseFile) {
		t.Error("a link to the same file is another file")
	}
}

func TestIdentifiers(t *testing.T) {
	for given, want := range map[string]string{
		"01:2:0A": "01020a", "0x1A2": "01a2", "1a2b": "1a2b", "01 02": "0102", "'a b'": "612062", "": "", "xy": "", "001:02": "", "01::02": "", "''": "",
	} {
		if got, ok := identifier(given); got != want || ok != (want != "") {
			t.Errorf("%q: %q %v", given, got, ok)
		}
	}
}

func TestSettings(t *testing.T) {
	if _, err := New(json.RawMessage(`{"lease_fil": "x"}`)); err == nil {
		t.Error("a misspelled setting is accepted")
	}
	if _, err := New(nil); err != nil {
		t.Errorf("default settings: %v", err)
	}
}

func FuzzLeases(f *testing.F) {
	f.Add(header + row("192.0.2.1", "a"))
	f.Fuzz(func(t *testing.T, s string) {
		set := &leaseSet{leases: map[netip.Addr]lease{}}
		if set.parse(strings.NewReader(s)) != nil {
			return
		}
		conf, err := parseConfig([]byte(`{"Dhcp4": {"subnet4": [{"id": 1, "subnet": "192.0.2.0/24", "reservations": [{"duid": "0a", "ip-address": "192.0.2.1"}]}]}}`))
		if err != nil {
			t.Fatal(err)
		}
		now := time.Unix(1798466000, 0)
		reservationsView(conf, set, now)
		v := leasesView(conf, set, now)
		d := contract.Document{Contract: contract.Version, ID: "x", Title: contract.Text{"en": "x"},
			Status: contract.StatusOK, ReadAt: time.Unix(1, 0), Views: []contract.View{v}}
		if err := d.Validate(); err != nil {
			t.Fatal(err)
		}
	})
}

func FuzzConfig(f *testing.F) {
	b, _ := os.ReadFile("testdata/kea-dhcp4.conf")
	f.Add(b)
	f.Fuzz(func(t *testing.T, b []byte) {
		c, err := parseConfig(b)
		if err != nil {
			return
		}
		now := time.Unix(1798466000, 0)
		d := contract.Document{Contract: contract.Version, ID: "x", Title: contract.Text{"en": "x"},
			Status: contract.StatusOK, ReadAt: now, Views: []contract.View{
				subnetsView(c, nil, now), reservationsView(c, &leaseSet{}, now), optionsView(c)}}
		if err := d.Validate(); err != nil {
			t.Fatal(err)
		}
	})
}
