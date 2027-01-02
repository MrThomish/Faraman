package wireguard

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/module/view"
)

var states = map[string]contract.State{
	"open":   view.State(contract.ToneGood, "Session open", "Session ouverte"),
	"closed": view.State(contract.ToneNeutral, "No session", "Pas de session"),
	"never":  view.State(contract.ToneNeutral, "Not seen yet", "Pas encore vu"),
}

func peersView(list []*peer, several bool) contract.View {
	v := contract.View{ID: "peers",
		Title: contract.Text{"en": "WireGuard peers", "fr": "Pairs WireGuard"},
		Note: contract.Text{
			"en": "WireGuard does not say who is connected. A session lasts 3 minutes, and is opened again only if there is something to send: a quiet device has none, even if it can be reached. The real address is the last one known. The tunnel address is the first single address that the peer may use, in its setting “AllowedIPs”. WireGuard forgets sessions and volumes when its interface is created again, for example when the machine restarts: “Not seen yet” means since then. Volumes are seen from this machine: “Received” is what the peer sent.",
			"fr": "WireGuard ne dit pas qui est connecté. Une session dure 3 minutes, et ne s’ouvre à nouveau que s’il y a quelque chose à envoyer : un appareil silencieux n’en a pas, même s’il est joignable. L’adresse réelle est la dernière connue. L’adresse du tunnel est la première adresse seule que le pair peut utiliser, dans son réglage « AllowedIPs ». WireGuard oublie les sessions et les volumes quand son interface est créée à nouveau, par exemple au redémarrage de la machine : « Pas encore vu » veut dire depuis ce moment. Les volumes sont vus de cette machine : « Reçu » est ce que le pair a envoyé.",
		}}
	named := slices.ContainsFunc(list, func(p *peer) bool { return p.name != "" })
	networks := slices.ContainsFunc(list, func(p *peer) bool { return len(p.networks) > 0 })
	view.Fill(&v, list, []view.Field[*peer]{
		{Column: view.Searched(view.Column("name", contract.TypeText, "Name", "Nom")), Cell: func(p *peer) string { return p.name }, Hidden: !named},
		{Column: view.Searched(view.Column("tunnel-ip", contract.TypeIP, "Tunnel address", "Adresse du tunnel")), Cell: func(p *peer) string {
			if !p.tunnel.IsValid() {
				return ""
			}
			return p.tunnel.String()
		}},
		{Column: view.States("state", "State", "État", states), Cell: func(p *peer) string { return p.state }},
		{Column: view.Searched(view.Column("real-ip", contract.TypeIP, "Real address", "Adresse réelle")), Cell: func(p *peer) string { return p.real }},
		{Column: view.Column("last", contract.TypeTime, "Last session", "Dernière session"), Cell: func(p *peer) string {
			if p.last.IsZero() {
				return ""
			}
			return p.last.Format(time.RFC3339)
		}},
		{Column: view.Column("received", contract.TypeBytes, "Received", "Reçu"), Cell: func(p *peer) string { return p.received }},
		{Column: view.Column("sent", contract.TypeBytes, "Sent", "Envoyé"), Cell: func(p *peer) string { return p.sent }},
		{Column: view.Searched(view.Column("networks", contract.TypeText, "Other addresses and networks", "Autres adresses et réseaux")),
			Cell: func(p *peer) string { return strings.Join(p.networks, ", ") }, Hidden: !networks},
		{Column: view.Column("interface", contract.TypeText, "Interface", "Interface"), Cell: func(p *peer) string { return p.device }, Hidden: !several},
		{Column: view.Searched(view.Column("key", contract.TypeText, "Public key", "Clé publique")), Cell: func(p *peer) string { return p.key }},
	})
	if named { // a peer has no address of a network card, and no name of its own
		v.Device = &contract.Device{Name: "name", Brief: []string{"state", "last", "tunnel-ip", "real-ip"}}
	}
	return v
}

func devicesView(list []*device) contract.View {
	v := contract.View{ID: "interfaces", Title: contract.Text{"en": "WireGuard interfaces", "fr": "Interfaces WireGuard"}}
	count := func(d *device, n int) string {
		if !d.read {
			return ""
		}
		return strconv.Itoa(n)
	}
	view.Fill(&v, list, []view.Field[*device]{
		{Column: view.Searched(view.Column("name", contract.TypeText, "Name", "Nom")), Cell: func(d *device) string { return d.name }},
		{Column: view.Column("peers", contract.TypeNumber, "Peers", "Pairs"), Cell: func(d *device) string { return count(d, d.peers) }},
		{Column: view.Column("open", contract.TypeNumber, "Sessions open", "Sessions ouvertes"), Cell: func(d *device) string { return count(d, d.open) }},
		{Column: view.Column("port", contract.TypeText, "UDP port", "Port UDP"), Cell: func(d *device) string { return d.port }},
		{Column: view.Column("key", contract.TypeText, "Public key", "Clé publique"), Cell: func(d *device) string { return d.key }},
	})
	return v
}
