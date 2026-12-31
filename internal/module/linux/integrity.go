package linux

import (
	"context"
	"errors"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/module"
	"github.com/MrThomish/faraman/internal/module/view"
)

// integrity is the result of the daily check of AIDE, which the package of
// Debian and Ubuntu starts. What each file is stays on the machine: see
// packaging/faraman-aide@.service.
type integrity struct {
	state string // key of integrityStates, or "some"
	// checked is the end of the last check, reference the date of the state to
	// which AIDE compares the files. Zero when there is none.
	checked, reference time.Time
	// packages is when packages last changed, which explains many differences.
	packages time.Time
	// The numbers are nil when the report does not give them.
	entries, added, removed, changed *int
}

const (
	// keepIntegrity is how long an answer serves again: the check is daily.
	keepIntegrity = 15 * time.Minute
	// oldCheck leaves a day of delay to a daily check, which the package starts
	// up to two hours after its time.
	oldCheck = 48 * time.Hour
)

var (
	errCut     = errors.New("the answer stops too early")
	errUnknown = errors.New("the answer is not recognised")
)

// integrity asks the socket for the last result. It gives nil when it is not
// known, after saying why.
func (r *reader) integrity(ctx context.Context, now time.Time, missing func(en, fr string)) *integrity {
	raw, _, err := r.report.Ask(now, keepIntegrity, func() ([]byte, error) { return r.Socket(ctx, r.aide) })
	if err != nil {
		en, fr := module.SocketError("AIDE", r.aide, err)
		missing(en, fr)
		return nil
	}
	i, err := parseIntegrity(string(raw), now)
	switch {
	case errors.Is(err, errCut):
		r.report.Doubt()
		missing("The result of AIDE cannot be read. The log of the services faraman-aide@ of this machine says why.",
			"Le résultat d’AIDE ne peut pas être lu. Le journal des services faraman-aide@ de cette machine dit pourquoi.")
		return nil
	case err != nil:
		r.report.Doubt()
		missing("The report of AIDE is not recognised.", "Le rapport d’AIDE n’est pas reconnu.")
		return nil
	case i.state == "failed":
		r.report.Doubt() // the report may be on its way
	}
	if info, err := os.Stat(r.path("/var/lib/dpkg/status")); err == nil {
		i.packages = info.ModTime()
	}
	return i
}

var (
	// aideResult is a line of the script dailyaidecheck of Debian, whose codes are
	// those of the section "EXIT STATUS" of aide(1).
	aideResult = regexp.MustCompile(`^AIDE returned with (?:a (zero) exit code|exit code (\d{1,3}))$`)
	aideCount  = regexp.MustCompile(`^ *(Number of|Total number of|Added|Removed|Changed) entries:\s*(\d{1,9})$`)
)

const aideEnd = "End of AIDE daily aide check"

// parseIntegrity reads the answer of packaging/faraman-aide@.service.
func parseIntegrity(raw string, now time.Time) (*integrity, error) {
	if !strings.HasSuffix(raw, "\n[end]\n") {
		return nil, errCut
	}
	lines := strings.Split(strings.TrimSuffix(raw, "\n[end]\n"), "\n")
	cut := slices.Index(lines, "[reference]")
	if lines[0] != "[report]" || cut < 1 {
		return nil, errUnknown
	}
	report, reference := lines[1:cut], lines[cut+1:]
	i := &integrity{state: "never"}
	switch len(reference) {
	case 0:
	case 1:
		t, ok := module.UnixTime(reference[0])
		if !ok {
			return nil, errUnknown
		}
		i.reference = t
	default:
		return nil, errUnknown
	}
	if len(report) == 0 {
		return i, nil
	}
	t, ok := module.UnixTime(report[0])
	if !ok {
		return nil, errUnknown
	}
	i.checked, i.state = t, "failed"

	code, ended := -1, false
	counts := map[string]*int{}
	for _, line := range report[1:] {
		if line == aideEnd && !ended {
			ended = true
		} else if m := aideResult.FindStringSubmatch(line); m != nil && code < 0 {
			code = 0
			if m[1] == "" {
				code, _ = strconv.Atoi(m[2])
			}
		} else if m := aideCount.FindStringSubmatch(line); m != nil && counts[m[1]] == nil {
			n, _ := strconv.Atoi(m[2])
			counts[m[1]] = &n
		} else {
			return nil, errUnknown // or the same thing twice
		}
	}
	// Without a result, the check stopped before AIDE answered. The report then
	// also says, wrongly, that there is no difference. From 14 on, the code is
	// that of an error.
	if !ended || code < 0 || code > 7 {
		return i, nil
	}
	if code == 0 {
		if counts["Added"] != nil || counts["Removed"] != nil || counts["Changed"] != nil {
			return nil, errUnknown
		}
		zero := 0
		i.state, i.entries, i.added, i.removed, i.changed = "none", counts["Number of"], &zero, &zero, &zero
	} else {
		i.state, i.entries, i.added, i.removed, i.changed = "some", counts["Total number of"], counts["Added"], counts["Removed"], counts["Changed"]
		// The code says which of the three there are.
		for bit, n := range []*int{i.added, i.removed, i.changed} {
			if n != nil && (*n > 0) != (code&(1<<bit) != 0) {
				return nil, errUnknown
			}
		}
	}
	if now.Sub(i.checked) > oldCheck {
		i.state = "old"
	}
	return i, nil
}

// states gives the meaning of the state, with the number of differences.
func (i *integrity) states() map[string]contract.State {
	states := map[string]contract.State{
		"none":   view.State(contract.ToneGood, "No difference", "Aucune différence"),
		"some":   view.State(contract.ToneWarning, "Differences", "Des différences"),
		"old":    view.State(contract.ToneWarning, "Last check too old", "Dernier contrôle trop ancien"),
		"never":  view.State(contract.ToneWarning, "No report", "Aucun rapport"),
		"failed": view.State(contract.ToneBad, "Check not completed", "Contrôle non abouti"),
	}
	if i != nil && i.state == "some" && i.added != nil && i.removed != nil && i.changed != nil {
		n := *i.added + *i.removed + *i.changed
		en, fr := strconv.Itoa(n)+" differences", strconv.Itoa(n)+" différences"
		if n == 1 {
			en, fr = "1 difference", "1 différence"
		}
		states["some"] = view.State(contract.ToneWarning, en, fr)
	}
	return states
}

func integrityView(i *integrity) contract.View {
	v := contract.View{ID: "integrity", Kind: contract.KindFacts,
		Title: contract.Text{"en": "Integrity", "fr": "Intégrité"},
		Note: contract.Text{
			"en": "Each night, AIDE compares the files of the machine with a reference. Packages that changed after this reference often explain differences. A difference that you accepted is counted until the check that follows a new reference. Faraman only receives these numbers and dates, never the name of a file. To see the files, on the machine: sudo less /var/log/aide/aide.log",
			"fr": "Chaque nuit, AIDE compare les fichiers de la machine à une référence. Des paquets changés après cette référence expliquent souvent des différences. Une différence que vous avez acceptée reste comptée jusqu’au contrôle qui suit une nouvelle référence. Faraman ne reçoit que ces nombres et ces dates, jamais le nom d’un fichier. Pour voir les fichiers, sur la machine : sudo less /var/log/aide/aide.log",
		}}
	number := func(n *int) string {
		if n == nil {
			return ""
		}
		return strconv.Itoa(*n)
	}
	view.Fill(&v, []*integrity{i}, []view.Field[*integrity]{
		{Column: view.States("result", "Result", "Résultat", i.states()), Cell: func(i *integrity) string { return i.state }},
		{Column: view.Column("checked", contract.TypeTime, "Last check", "Dernier contrôle"), Cell: func(i *integrity) string { return when(i.checked) }},
		{Column: view.Column("entries", contract.TypeNumber, "Files checked", "Fichiers contrôlés"), Cell: func(i *integrity) string { return number(i.entries) }},
		{Column: view.Column("added", contract.TypeNumber, "Added", "Ajoutés"), Cell: func(i *integrity) string { return number(i.added) }},
		{Column: view.Column("removed", contract.TypeNumber, "Removed", "Supprimés"), Cell: func(i *integrity) string { return number(i.removed) }},
		{Column: view.Column("changed", contract.TypeNumber, "Changed", "Modifiés"), Cell: func(i *integrity) string { return number(i.changed) }},
		{Column: view.Column("reference", contract.TypeTime, "Reference made", "Référence créée"), Cell: func(i *integrity) string { return when(i.reference) }},
		{Column: view.Column("packages", contract.TypeTime, "Packages last changed", "Dernier changement de paquets"), Cell: func(i *integrity) string { return when(i.packages) }},
	})
	return v
}
