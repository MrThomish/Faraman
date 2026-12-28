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

	"github.com/MrThomish/planier/internal/contract"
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
		write("leases.csv"+suffix, content)
	}
	return &reader{
		settings: settings{ConfigFile: filepath.Join(dir, "kea.conf"), LeaseFile: filepath.Join(dir, "leases.csv")},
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
		v := leasesView(nil, set, time.Unix(1798466000, 0))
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
				subnetsView(c, nil, now), reservationsView(c, nil, now), optionsView(c)}}
		if err := d.Validate(); err != nil {
			t.Fatal(err)
		}
	})
}
