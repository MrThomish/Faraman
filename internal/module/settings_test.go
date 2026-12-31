package module

import (
	"slices"
	"testing"
)

func TestSome(t *testing.T) {
	for _, c := range []struct {
		names  int
		en, fr string
	}{
		{1, "x", "x"}, {3, "x, x, x", "x, x, x"},
		{4, "x, x, x, x", "x, x, x, x"}, // never "and 1 others"
		{5, "x, x, x and 2 others", "x, x, x et 2 autres"},
	} {
		if en, fr := Some(slices.Repeat([]string{"x"}, c.names), 3); en != c.en || fr != c.fr {
			t.Errorf("%d names: %q, %q", c.names, en, fr)
		}
	}
}
