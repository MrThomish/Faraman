package web

import (
	"embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

//go:embed i18n/*.json
var i18nFiles embed.FS

// Languages are the languages of the interface, in menu order. Adding one
// means adding its JSON file and its line here.
var Languages = []Language{{"en", "English"}, {"fr", "Français"}}

// Language is a language of the interface.
type Language struct{ Code, Name string }

var catalogs = func() map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, l := range Languages {
		raw, err := i18nFiles.ReadFile("i18n/" + l.Code + ".json")
		if err != nil {
			panic(err)
		}
		var c map[string]string
		if err := json.Unmarshal(raw, &c); err != nil {
			panic(fmt.Sprintf("%s: %v", l.Code, err))
		}
		if l.Code == "fr" {
			for key, text := range c {
				c[key] = unbroken.Replace(text)
			}
		}
		out[l.Code] = c
	}
	return out
}()

// unbroken keeps the signs that French writes after a space on the line of the
// word before them. Texts are written with ordinary spaces, which are easier to
// read and to type.
var unbroken = strings.NewReplacer("« ", "«\u00a0", " »", "\u00a0»", " :", "\u00a0:", " ;", "\u202f;", " ?", "\u202f?", " !", "\u202f!")

// locale formats texts, numbers and dates for one language and time zone.
type locale struct {
	Lang string
	zone *time.Location
	now  time.Time
}

// T returns a text. Arguments are pairs: a name and a value replacing {name}.
// With an argument named "n", "key.one" is used for the singular.
func (l locale) T(key string, args ...any) string {
	for i := 0; i+1 < len(args); i += 2 {
		if n, ok := args[i+1].(int); ok && args[i] == "n" {
			if one, ok := catalogs[l.Lang][key+".one"]; ok && (n == 1 || n == 0 && l.Lang == "fr") {
				return l.fill(one, args)
			}
		}
	}
	s, ok := catalogs[l.Lang][key]
	if !ok {
		s = key
	}
	return l.fill(s, args)
}

func (l locale) fill(s string, args []any) string {
	for i := 0; i+1 < len(args); i += 2 {
		v := fmt.Sprint(args[i+1])
		if n, ok := args[i+1].(int); ok {
			v = l.number(uint64(max(n, 0))) // #nosec G115 -- not negative
		}
		s = strings.ReplaceAll(s, "{"+fmt.Sprint(args[i])+"}", v)
	}
	return s
}

func (l locale) number(n uint64) string {
	s := strconv.FormatUint(n, 10)
	sep := ","
	if l.Lang == "fr" {
		sep = "\u202f"
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + sep + s[i:]
	}
	return s
}

func (l locale) bytes(n uint64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	if l.Lang == "fr" {
		units = []string{"o", "Kio", "Mio", "Gio", "Tio", "Pio", "Eio"}
	}
	v, u := float64(n), 0
	for v >= 1024 && u < len(units)-1 {
		v /= 1024
		u++
	}
	digits := 1
	if u == 0 || v >= 100 {
		digits = 0
	}
	s := strconv.FormatFloat(v, 'f', digits, 64)
	if l.Lang == "fr" {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s + "\u00a0" + units[u]
}

// dateTime writes a date and time in the configured time zone.
func (l locale) dateTime(t time.Time) string {
	t = t.In(l.zone)
	if l.Lang == "fr" {
		return t.Format("02/01/2006 15:04:05")
	}
	return t.Format("2006-01-02 15:04:05")
}

// ZoneName names the time zone of the pages: that of the configuration, or the
// one of the machine with its distance from UTC.
func (l locale) ZoneName() string {
	name := l.zone.String()
	if name != "Local" {
		return name
	}
	name, offset := l.now.In(l.zone).Zone()
	if offset == 0 {
		return name
	}
	return name + l.now.In(l.zone).Format(" (UTC-07:00)")
}

// minute is dateTime without seconds, for tables.
func (l locale) minute(t time.Time) string {
	s := l.dateTime(t)
	return s[:len(s)-3]
}

func (l locale) clock(t time.Time) string { return t.In(l.zone).Format("15:04:05") }

func (l locale) duration(d time.Duration) string {
	d = d.Abs()
	n, unit := int(d/time.Second), "s"
	switch {
	case d >= 48*time.Hour:
		n, unit = int(d/(24*time.Hour)), "d"
	case d >= 2*time.Hour:
		n, unit = int(d/time.Hour), "h"
	case d >= 2*time.Minute:
		n, unit = int(d/time.Minute), "min"
	}
	return l.T("unit."+unit, "n", n)
}

// exactDuration does not round: 5400 seconds is "1 h 30 min".
func (l locale) exactDuration(seconds uint64) string {
	var parts []string
	for _, u := range []struct {
		size uint64
		name string
	}{{86400, "d"}, {3600, "h"}, {60, "min"}, {1, "s"}} {
		if n := seconds / u.size; n > 0 && n < 1<<31 {
			parts = append(parts, l.T("unit."+u.name, "n", int(n))) // #nosec G115 -- bounded
		}
		seconds %= u.size
	}
	if len(parts) == 0 {
		return l.T("unit.s", "n", 0)
	}
	return strings.Join(parts, " ")
}

func (l locale) relative(t time.Time) string {
	if d := t.Sub(l.now); d > 0 {
		return l.T("time.in", "d", l.duration(d))
	}
	return l.T("time.ago", "d", l.duration(l.now.Sub(t)))
}
