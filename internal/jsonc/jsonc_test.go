package jsonc

import (
	"encoding/json"
	"testing"
)

func TestStrip(t *testing.T) {
	in := `{ // one
	"a": "# not // a /* comment */ \" ,}", # two
	/* three, ] */ "b": [1, 2, /* four */ ], }`
	out, err := Strip([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != len(in) {
		t.Errorf("length changed from %d to %d", len(in), len(out))
	}
	var v struct {
		A string
		B []int
	}
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatalf("%v in %s", err, out)
	}
	if v.A != `# not // a /* comment */ " ,}` || len(v.B) != 2 {
		t.Errorf("got %+v", v)
	}
}

func TestStripErrors(t *testing.T) {
	for _, in := range []string{`{ /* never closed`, `{ <?include "x.json"?> }`, `/*/`} {
		if _, err := Strip([]byte(in)); err == nil {
			t.Errorf("%s is accepted", in)
		}
	}
}

func FuzzStrip(f *testing.F) {
	f.Add([]byte(`{"a": 1, /* b */ }`))
	f.Fuzz(func(t *testing.T, b []byte) {
		if out, err := Strip(b); err == nil && len(out) != len(b) {
			t.Fatal("length changed")
		}
	})
}
