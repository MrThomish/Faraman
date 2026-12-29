package web

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type rgb [3]float64 // linear light, from 0 to 1

func parseColour(t *testing.T, s string) rgb {
	t.Helper()
	n, err := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 32)
	if err != nil || len(s) != 7 {
		t.Fatalf("%q is not a colour like #0a5d7c", s)
	}
	var c rgb
	for i := range c {
		v := float64(n>>(16-8*i)&0xff) / 255
		if v <= 0.04045 {
			c[i] = v / 12.92
		} else {
			c[i] = math.Pow((v+0.055)/1.055, 2.4)
		}
	}
	return c
}

// contrast is the contrast ratio of WCAG 2.2.
func contrast(a, b rgb) float64 {
	l := func(c rgb) float64 { return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2] + 0.05 }
	return max(l(a), l(b)) / min(l(a), l(b))
}

// visions simulate how colours are seen, with the matrices that Machado,
// Oliveira and Fernandes give for the strongest degree of each deficiency:
// https://www.inf.ufrgs.br/~oliveira/pubs_files/CVD_Simulation/CVD_Simulation.html
var visions = map[string][3]rgb{
	"usual sight":  {{1, 0, 0}, {0, 1, 0}, {0, 0, 1}},
	"protanopia":   {{0.152286, 1.052583, -0.204868}, {0.114503, 0.786281, 0.099216}, {-0.003882, -0.048116, 1.051998}},
	"deuteranopia": {{0.367322, 0.860646, -0.227968}, {0.280085, 0.672501, 0.047413}, {-0.011820, 0.042940, 0.968881}},
	"tritanopia":   {{1.255528, -0.076749, -0.178779}, {-0.078411, 0.930809, 0.147602}, {0.004733, 0.691367, 0.303900}},
}

// difference is the distance of two colours in Oklab, for one kind of sight.
// CSS Color 4 takes 0.02 as the smallest one that can be noticed.
func difference(a, b rgb, sight [3]rgb) float64 {
	oklab := func(c rgb) rgb {
		var s rgb
		for i, row := range sight {
			s[i] = min(1, max(0, row[0]*c[0]+row[1]*c[1]+row[2]*c[2]))
		}
		l := math.Cbrt(0.4122214708*s[0] + 0.5363325363*s[1] + 0.0514459929*s[2])
		m := math.Cbrt(0.2119034982*s[0] + 0.6806995451*s[1] + 0.1073969566*s[2])
		n := math.Cbrt(0.0883024619*s[0] + 0.2817188376*s[1] + 0.6299787005*s[2])
		return rgb{
			0.2104542553*l + 0.7936177850*m - 0.0040720468*n,
			1.9779984951*l - 2.4285922050*m + 0.4505937099*n,
			0.0259040371*l + 0.7827717662*m - 0.8086757660*n,
		}
	}
	x, y := oklab(a), oklab(b)
	return math.Sqrt((x[0]-y[0])*(x[0]-y[0]) + (x[1]-y[1])*(x[1]-y[1]) + (x[2]-y[2])*(x[2]-y[2]))
}

// colours reads the declarations of a rule of the style sheet: name, then the
// values in light and in dark.
func colours(t *testing.T, css, selector string) map[string][2]string {
	t.Helper()
	_, rule, found := strings.Cut(css, selector+" {\n")
	if !found {
		t.Fatalf("no rule %s in style.css", selector)
	}
	rule, _, _ = strings.Cut(rule, "}")
	set := map[string][2]string{}
	for _, m := range regexp.MustCompile(`--([\w-]+): (?:light-dark\((#\w+), (#\w+)\)|(#\w+));`).FindAllStringSubmatch(rule, -1) {
		set[m[1]] = [2]string{m[2] + m[4], m[3] + m[4]}
	}
	return set
}

func TestColours(t *testing.T) {
	b, err := staticFiles.ReadFile("static/style.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)

	// Text needs 4.5:1, and 7:1 in the set made for it. What must be seen
	// without being read needs 3:1.
	texts := []string{
		"ink on ground", "ink on soft", "quiet on ground", "quiet on soft", "link on ground", "link on soft",
		"on-action on link", "white on sea", "on-current on current", "on-lamp on lamp", "ground on bad",
		"good on ground", "good on soft", "warning on ground", "warning on soft", "bad on ground", "bad on soft",
	}
	shapes := []string{"edge on ground", "edge on soft", "lamp on sea", "ground on good", "ground on warning", "link on line"}
	// The words and the shape of the icon say the status. Colour repeats it, so
	// it must not say something else to a person who is colour-blind.
	apart := []string{
		"good and warning", "good and bad", "warning and bad",
		"link and good", "link and warning", "link and bad",
	}
	const noticed = 2.5 * 0.02

	names := slices.Sorted(maps.Keys(colours(t, css, `:root, [data-palette="lighthouse"]`)))
	for _, name := range palettes {
		selector := `[data-palette="` + name + `"]`
		if name == palettes[0] {
			selector = ":root, " + selector
		}
		set := colours(t, css, selector)
		if got := slices.Sorted(maps.Keys(set)); !slices.Equal(got, names) {
			t.Fatalf("%s sets %v instead of %v", name, got, names)
		}
		set["white"] = [2]string{"#ffffff", "#ffffff"}
		for i, theme := range []string{"light", "dark"} {
			pair := func(words, by string) (rgb, rgb) {
				a, b, _ := strings.Cut(words, by)
				if set[a][i] == "" || set[b][i] == "" {
					t.Fatalf("%s: no colour for %q", name, words)
				}
				return parseColour(t, set[a][i]), parseColour(t, set[b][i])
			}
			check := func(words []string, least float64) {
				for _, w := range words {
					if got := contrast(pair(w, " on ")); got < least {
						t.Errorf("%s, %s: %s has a contrast of %.2f, less than %.1f", name, theme, w, got, least)
					}
				}
			}
			if name == "contrast" {
				check(texts, 7)
			} else {
				check(texts, 4.5)
			}
			check(shapes, 3)
			for _, w := range apart {
				a, b := pair(w, " and ")
				for sight, matrix := range visions {
					if got := difference(a, b, matrix); got < noticed {
						t.Errorf("%s, %s: %s are too close with %s: %.3f, less than %.3f", name, theme, w, sight, got, noticed)
					}
				}
			}
		}
	}

	// A device that asks for more contrast gets the same colours as the choice.
	if got, want := colours(t, css, ":root[data-palette]"), colours(t, css, `[data-palette="contrast"]`); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("prefers-contrast and the set contrast differ:\n%v\n%v", got, want)
	}
	// A colour written elsewhere would escape from these checks.
	_, rest, _ := strings.Cut(css, "* { box-sizing")
	for _, c := range regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`).FindAllString(rest, -1) {
		if c != "#ffffff" && c != "#000000" {
			t.Errorf("style.css uses %s outside the sets of colours", c)
		}
	}
}

func TestColoursAreMeasuredAsPublished(t *testing.T) {
	c := func(s string) rgb { return parseColour(t, s) }
	// Values given by the W3C: 21:1 for black on white, and 4.5 for #767676.
	if got := contrast(c("#000000"), c("#ffffff")); math.Abs(got-21) > 0.001 {
		t.Errorf("black on white: %f", got)
	}
	if got := contrast(c("#767676"), c("#ffffff")); got < 4.5 || got > 4.6 {
		t.Errorf("grey on white: %f", got)
	}
	// White has a lightness of 1 and black of 0 in Oklab, however they are seen.
	for sight, m := range visions {
		if got := difference(c("#000000"), c("#ffffff"), m); math.Abs(got-1) > 0.01 {
			t.Errorf("black and white with %s: %f", sight, got)
		}
	}
	// The former colours of "partial" and "unreachable", which led to this test.
	if got := difference(c("#955400"), c("#b3261e"), visions["deuteranopia"]); got > 0.02 {
		t.Errorf("the former warning and error: %f", got)
	}
}
