package chrony

import (
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/module/view"
)

var (
	clockStates = map[string]contract.State{
		"yes":   view.State(contract.ToneGood, "Yes", "Oui"),
		"far":   view.State(contract.ToneWarning, "Yes, but its time is still wrong by more than a second", "Oui, mais son heure est encore fausse de plus d’une seconde"),
		"alone": view.State(contract.ToneWarning, "Not any more: no source can be used", "Plus maintenant : aucune source n’est utilisable"),
		"local": view.State(contract.ToneWarning, "No: it gives the time of its own clock", "Non : il donne l’heure de sa propre horloge"),
		"no":    view.State(contract.ToneBad, "No", "Non"),
	}
	// The states of chronyc(1), by their sign.
	stateKeys    = map[string]string{"*": "selected", "+": "combined", "-": "spare", "x": "wrong", "~": "unstable", "?": "unusable"}
	originStates = map[string]contract.State{
		"selected":   view.State(contract.ToneGood, "Followed", "Suivie"),
		"combined":   view.State(contract.ToneGood, "Also used", "Utilisée aussi"),
		"spare":      view.State(contract.ToneNeutral, "In reserve", "En réserve"),
		"wrong":      view.State(contract.ToneBad, "Wrong: it disagrees with the others", "Fausse : elle contredit les autres"),
		"unstable":   view.State(contract.ToneWarning, "Varies too much", "Varie trop"),
		"unusable":   view.State(contract.ToneWarning, "Not used", "Non utilisée"),
		"silent":     view.State(contract.ToneBad, "No answer", "Pas de réponse"),
		"unresolved": view.State(contract.ToneBad, "Name without address", "Nom sans adresse"),
	}
	kindKeys = map[string]string{"^": "server", "=": "peer", "#": "device"}
	kinds    = map[string]contract.State{
		"server": view.State(contract.ToneNeutral, "Server", "Serveur"),
		"peer":   view.State(contract.ToneNeutral, "Peer", "Pair"),
		"device": view.State(contract.ToneNeutral, "Connected clock", "Horloge connectée"),
	}
)

func when(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// micro writes seconds as whole microseconds.
func micro(seconds float64) string {
	n := math.Round(seconds * 1e6)
	if n < 0 || n > 1e15 {
		return ""
	}
	return strconv.FormatUint(uint64(n), 10)
}

func positive(n uint64) string {
	if n == 0 {
		return ""
	}
	return strconv.FormatUint(n, 10)
}

func clockView(c *clock) contract.View {
	v := contract.View{ID: "clock", Kind: contract.KindFacts,
		Title: contract.Text{"en": "Clock", "fr": "Horloge"},
		Note: contract.Text{
			"en": "The offset is what chrony still has to correct on this machine. The largest possible error also counts the way to the reference clock, which is supposed to be right. 1,000 µs are one thousandth of a second. The stratum is the number of steps to that clock.",
			"fr": "L’écart est ce que chrony doit encore corriger sur cette machine. La plus grande erreur possible compte aussi le trajet jusqu’à l’horloge de référence, supposée juste. 1 000 µs font un millième de seconde. La strate est le nombre d’étapes jusqu’à cette horloge.",
		}}
	measured := func(s string) string {
		if c.state != "yes" && c.state != "far" && c.state != "alone" {
			return ""
		}
		return s
	}
	followed := view.Column("reference", contract.TypeText, "Source followed", "Source suivie")
	if c.state == "alone" {
		followed.Title = contract.Text{"en": "Last source followed", "fr": "Dernière source suivie"}
	}
	view.Fill(&v, []*clock{c}, []view.Field[*clock]{
		{Column: view.States("state", "Synchronised", "Synchronisée", clockStates), Cell: func(c *clock) string { return c.state }},
		{Column: followed, Cell: func(c *clock) string { return c.reference }},
		{Column: view.Column("stratum", contract.TypeNumber, "Stratum", "Strate"), Cell: func(c *clock) string { return positive(c.stratum) }},
		{Column: view.Column("offset", contract.TypeNumber, "Offset (µs)", "Écart (µs)"), Cell: func(c *clock) string { return measured(micro(c.offset)) }},
		{Column: view.Column("margin", contract.TypeNumber, "Largest possible error (µs)", "Plus grande erreur possible (µs)"), Cell: func(c *clock) string { return measured(micro(c.margin)) }},
		{Column: view.Column("updated", contract.TypeTime, "Last update", "Dernière mise à l’heure"), Cell: func(c *clock) string { return measured(when(c.updated)) }},
	})
	return v
}

func sourcesView(list []origin) contract.View {
	v := contract.View{ID: "sources",
		Title: contract.Text{"en": "Time sources", "fr": "Sources de l’heure"},
		Note: contract.Text{
			"en": "The servers and clocks from which chrony takes the time. It follows one, and also uses those that agree with it. The answers are those to its last 8 requests: just after a start, it has made fewer. A source is not used while chrony has no good measure from it, or when the setting “noselect” asks to watch it only. The offset and the margin are those of the last measure.",
			"fr": "Les serveurs et les horloges dont chrony prend l’heure. Il en suit une, et utilise aussi celles qui s’accordent avec elle. Les réponses sont celles à ses 8 dernières demandes : juste après un démarrage, il en a fait moins. Une source n’est pas utilisée tant que chrony n’en a pas de bonne mesure, ou quand le réglage « noselect » demande de seulement la surveiller. L’écart et la marge sont ceux de la dernière mesure.",
		}}
	measured := func(o origin, s string) string {
		if o.last.IsZero() {
			return ""
		}
		return s
	}
	servers := !slices.ContainsFunc(list, func(o origin) bool { return o.kind != "server" })
	view.Fill(&v, list, []view.Field[origin]{
		{Column: view.Searched(view.Column("name", contract.TypeText, "Name", "Nom")), Cell: func(o origin) string { return o.name }},
		{Column: view.Searched(view.Column("address", contract.TypeIP, "Address", "Adresse")), Cell: func(o origin) string { return o.address }},
		{Column: view.States("kind", "Kind", "Genre", kinds), Cell: func(o origin) string { return o.kind }, Hidden: servers},
		{Column: view.States("state", "State", "État", originStates), Cell: func(o origin) string { return o.state }},
		{Column: view.Column("answers", contract.TypeNumber, "Answers of 8", "Réponses sur 8"), Cell: func(o origin) string { return strconv.Itoa(o.answers) }},
		{Column: view.Column("last", contract.TypeTime, "Last measure", "Dernière mesure"), Cell: func(o origin) string { return when(o.last) }},
		{Column: view.Column("offset", contract.TypeNumber, "Offset (µs)", "Écart (µs)"), Cell: func(o origin) string { return measured(o, micro(o.offset)) }},
		{Column: view.Column("margin", contract.TypeNumber, "Margin (µs)", "Marge (µs)"), Cell: func(o origin) string { return measured(o, micro(o.margin)) }},
		{Column: view.Column("stratum", contract.TypeNumber, "Stratum", "Strate"), Cell: func(o origin) string {
			if o.kind == "device" && !o.last.IsZero() {
				return strconv.FormatUint(o.stratum, 10) // 0 is right for a clock
			}
			return positive(o.stratum)
		}},
	})
	return v
}

func clientsView(list []client) contract.View {
	v := contract.View{ID: "clients",
		Title: contract.Text{"en": "NTP clients", "fr": "Clients NTP"},
		Note: contract.Text{
			"en": "The machines that asked chrony for the time since it started. It forgets the oldest ones when there are too many, and sees a single address for those behind the same translation of addresses.",
			"fr": "Les machines qui ont demandé l’heure à chrony depuis son démarrage. Il oublie les plus anciennes quand elles sont trop nombreuses, et voit une seule adresse pour celles qui sont derrière une même traduction d’adresses.",
		}}
	dropped := slices.ContainsFunc(list, func(c client) bool { return c.dropped > 0 })
	view.Fill(&v, list, []view.Field[client]{
		{Column: view.Searched(view.Column("address", contract.TypeIP, "Address", "Adresse")), Cell: func(c client) string { return c.address.String() }},
		{Column: view.Column("last", contract.TypeTime, "Last request", "Dernière demande"), Cell: func(c client) string { return when(c.last) }},
		{Column: view.Column("interval", contract.TypeDuration, "Usual interval", "Intervalle habituel"), Cell: func(c client) string { return c.interval }},
		{Column: view.Column("requests", contract.TypeNumber, "Requests", "Demandes"), Cell: func(c client) string { return strconv.FormatUint(c.requests, 10) }},
		{Column: view.Column("dropped", contract.TypeNumber, "Requests refused, too close together", "Demandes refusées, trop rapprochées"),
			Cell: func(c client) string { return strconv.FormatUint(c.dropped, 10) }, Hidden: !dropped},
	})
	v.Device = &contract.Device{Uses: &contract.Uses{Address: "address", Last: "last"}, Brief: []string{"last"}}
	return v
}
