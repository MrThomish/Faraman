package contract

import (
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

func TestFallbackLanguage(t *testing.T) {
	v, lang := Text{"en": "Leases", "fr": "Baux"}.In("de")
	if v != "Leases" || lang != "en" {
		t.Errorf("%s in %s", v, lang)
	}
}
