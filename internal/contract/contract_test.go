package contract

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func sample(typ Type, cell string) Document {
	return Document{Contract: Version, ID: "d", Title: Text{"en": "D"}, Status: StatusOK, ReadAt: time.Unix(1, 0),
		Views: []View{{ID: "v", Kind: KindTable, Title: Text{"en": "V"}, Rows: [][]string{{cell}},
			Columns: []Column{{ID: "c", Title: Text{"en": "C"}, Type: typ,
				States: map[string]State{"on": {Label: Text{"en": "On"}, Tone: ToneGood}}}}}}}
}

func TestCellsMatchTheirType(t *testing.T) {
	for _, c := range []struct {
		typ  Type
		cell string
		ok   bool
	}{
		{TypeText, "anything", true}, {TypeText, "\xff", false},
		{TypeIP, "192.0.2.1", true}, {TypeIP, "2001:db8::1", true}, {TypeIP, "192.0.2", false},
		{TypeMAC, "00:00:5e:00:53:01", true}, {TypeMAC, "00-00-5E-00-53-01", false},
		{TypeTime, "2026-12-28T13:00:00Z", true}, {TypeTime, "yesterday", false},
		{TypeBytes, "12", true}, {TypeBytes, "-1", false}, {TypeNumber, "1.5", false},
		{TypePercent, "100", true}, {TypePercent, "101", false},
		{TypeState, "on", true}, {TypeState, "off", false},
		{TypeIP, "", true}, {"colour", "red", false},
	} {
		d := sample(c.typ, c.cell)
		if err := d.Validate(); (err == nil) != c.ok {
			t.Errorf("%s %q: %v", c.typ, c.cell, err)
		}
	}
}

// A faulty or hostile agent cannot fill the memory of the interface or its pages.
func TestLimits(t *testing.T) {
	long := strings.Repeat("x", MaxNameBytes)
	many := func(n int) []string { return slices.Repeat([]string{"x"}, n) }
	for name, c := range map[string]struct {
		most   int
		change func(*Document, int)
	}{
		"views": {MaxViews, func(d *Document, n int) {
			v := d.Views[0]
			d.Views = nil
			for i := range n {
				v.ID = fmt.Sprint("v", i)
				d.Views = append(d.Views, v)
			}
		}},
		"columns": {MaxColumns, func(d *Document, n int) {
			v := &d.Views[0]
			c := v.Columns[0]
			v.Columns, v.Rows = nil, [][]string{many(n)}
			for i := range n {
				c.ID = fmt.Sprint("c", i)
				v.Columns = append(v.Columns, c)
			}
		}},
		"rows":     {MaxRows, func(d *Document, n int) { d.Views[0].Rows = slices.Repeat([][]string{{"x"}}, n) }},
		"cell":     {MaxCellBytes, func(d *Document, n int) { d.Views[0].Rows[0][0] = strings.Repeat("x", n) }},
		"messages": {MaxMessages, func(d *Document, n int) { d.Messages = slices.Repeat([]Text{{"en": "x"}}, n) }},
		"message":  {MaxCellBytes, func(d *Document, n int) { d.Messages = []Text{{"en": "x", "fr": strings.Repeat("x", n)}} }},
		"note":     {MaxCellBytes, func(d *Document, n int) { d.Views[0].Note = Text{"en": strings.Repeat("x", n)} }},
		"title":    {MaxNameBytes, func(d *Document, n int) { d.Title["en"] = (long + "x")[:n] }},
		"table":    {MaxNameBytes, func(d *Document, n int) { d.Views[0].Title["en"] = (long + "x")[:n] }},
		"column":   {MaxNameBytes, func(d *Document, n int) { d.Views[0].Columns[0].Title["en"] = (long + "x")[:n] }},
		"service":  {MaxNameBytes, func(d *Document, n int) { d.Service.Version = (long + "x")[:n] }},
		"label": {MaxNameBytes, func(d *Document, n int) {
			d.Views[0].Columns[0].States = map[string]State{"on": {Label: Text{"en": (long + "x")[:n]}, Tone: ToneGood}}
		}},
		"states": {MaxStates, func(d *Document, n int) {
			d.Views[0].Columns[0].States = map[string]State{}
			for i := range n {
				d.Views[0].Columns[0].States[fmt.Sprint("s", i)] = State{Label: Text{"en": "x"}, Tone: ToneGood}
			}
		}},
	} {
		for _, n := range []int{c.most, c.most + 1} {
			d := sample(TypeText, "x")
			c.change(&d, n)
			if err := d.Validate(); (err == nil) != (n == c.most) {
				t.Errorf("%s, %d: %v", name, n, err)
			}
		}
	}
	d := sample(TypeText, "x")
	d.Messages = []Text{{"en": "\xff"}}
	if d.Validate() == nil {
		t.Error("a message that is not UTF-8 is accepted")
	}
}

func TestFallbackLanguage(t *testing.T) {
	v, lang := Text{"en": "Leases", "fr": "Baux"}.In("de")
	if v != "Leases" || lang != "en" {
		t.Errorf("%s in %s", v, lang)
	}
}

// What ties a row to a device is checked as the rest: the interface relies on it
// to find columns.
func TestDevice(t *testing.T) {
	leases := func() Document {
		return Document{Contract: Version, ID: "d", Title: Text{"en": "D"}, Status: StatusOK, ReadAt: time.Unix(1, 0),
			Views: []View{{ID: "v", Kind: KindTable, Title: Text{"en": "V"},
				Columns: []Column{{ID: "ip", Title: Text{"en": "IP"}, Type: TypeIP}, {ID: "name", Title: Text{"en": "Name"}, Type: TypeText},
					{ID: "state", Title: Text{"en": "State"}, Type: TypeState, States: map[string]State{"on": {Label: Text{"en": "On"}, Tone: ToneGood}}},
					{ID: "start", Title: Text{"en": "Start"}, Type: TypeTime}},
				Rows: [][]string{{"192.0.2.1", "a", "on", "2026-12-28T13:00:00Z"}, {"192.0.2.2", "b", "", ""}},
				Device: &Device{MACs: [][]string{{"00:00:5e:00:53:01", "00:00:5e:00:53:02"}, {}}, Name: "name", Brief: []string{"state", "start"},
					Holds: &Holds{Address: "ip", State: "state", While: []string{"on"}, Since: "start"},
					Uses:  &Uses{Address: "ip", Last: "start"}}}}}
	}
	for name, change := range map[string]func(*Device){
		"":                       func(*Device) {},
		"nothing":                func(d *Device) { *d = Device{} },
		"name that is missing":   func(d *Device) { d.Name = "other" },
		"name that is a time":    func(d *Device) { d.Name = "start" },
		"cards of one row":       func(d *Device) { d.MACs = d.MACs[:1] },
		"wrong card":             func(d *Device) { d.MACs[1] = []string{"00-00-5E-00-53-01"} },
		"empty card":             func(d *Device) { d.MACs[1] = []string{""} },
		"too many cards":         func(d *Device) { d.MACs[1] = slices.Repeat([]string{"00:00:5e:00:53:01"}, MaxCards+1) },
		"unknown state":          func(d *Device) { d.Holds.While = []string{"off"} },
		"state that is missing":  func(d *Device) { d.Holds.State = "other" },
		"state that is a text":   func(d *Device) { d.Holds.State = "name" },
		"address that is a text": func(d *Device) { d.Holds.Address = "name" },
		"no start":               func(d *Device) { d.Holds.Since = "" },
		"no last time":           func(d *Device) { d.Uses.Last = "" },
		"no address":             func(d *Device) { d.Uses.Address = "" },
		"brief that is missing":  func(d *Device) { d.Brief = []string{"state", "other"} },
		"brief twice":            func(d *Device) { d.Brief = []string{"state", "state"} },
	} {
		d := leases()
		change(d.Views[0].Device)
		if err, good := d.Validate(), name == "" || name == "nothing"; (err == nil) != good {
			t.Errorf("%q: %v", name, err)
		}
	}
}
