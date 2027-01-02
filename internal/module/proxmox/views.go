package proxmox

import (
	"cmp"
	"slices"
	"strings"

	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/module/view"
)

var (
	guestStates = map[string]contract.State{
		"running":  view.State(contract.ToneGood, "Running", "En marche"),
		"stopped":  view.State(contract.ToneNeutral, "Stopped", "Arrêtée"),
		"template": view.State(contract.ToneNeutral, "Template", "Modèle"),
		"paused":   view.State(contract.ToneWarning, "Paused", "En pause"),
		"error":    view.State(contract.ToneBad, "Halted by an error", "Bloquée par une erreur"),
		"other":    view.State(contract.ToneWarning, "In transition", "En transition"),
		"unknown":  view.State(contract.ToneWarning, "No recent measure", "Pas de mesure récente"),
	}
	nodeStates = map[string]contract.State{
		"online":  view.State(contract.ToneGood, "Online", "En ligne"),
		"offline": view.State(contract.ToneBad, "Offline", "Hors ligne"),
		"unknown": view.State(contract.ToneWarning, "No recent measure", "Pas de mesure récente"),
	}
	storageStates = map[string]contract.State{
		"available": view.State(contract.ToneGood, "Available", "Disponible"),
		"unknown":   view.State(contract.ToneWarning, "No recent measure", "Pas de mesure récente"),
	}
	kinds = map[string]contract.State{
		"qemu": view.State(contract.ToneNeutral, "Virtual machine", "Machine virtuelle"),
		"lxc":  view.State(contract.ToneNeutral, "Container", "Conteneur"),
	}
	locks = map[string]contract.State{
		"backup":    view.State(contract.ToneNeutral, "Backup", "Sauvegarde"),
		"snapshot":  view.State(contract.ToneNeutral, "Snapshot", "Instantané"),
		"rollback":  view.State(contract.ToneNeutral, "Rollback", "Retour à un instantané"),
		"migrate":   view.State(contract.ToneNeutral, "Migration", "Migration"),
		"clone":     view.State(contract.ToneNeutral, "Clone", "Clonage"),
		"create":    view.State(contract.ToneNeutral, "Creation or restore", "Création ou restauration"),
		"suspended": view.State(contract.ToneNeutral, "Suspended to disk", "Suspendue sur disque"),
		"other":     view.State(contract.ToneNeutral, "Other", "Autre"),
		"none":      view.State(contract.ToneNeutral, "None", "Aucune"),
	}
	yesNo = map[string]contract.State{
		"yes": view.State(contract.ToneNeutral, "Yes", "Oui"),
		"no":  view.State(contract.ToneNeutral, "No", "Non"),
	}
	starts = map[string]contract.State{
		"yes": yesNo["yes"],
		"no":  yesNo["no"],
		"ha":  view.State(contract.ToneNeutral, "Managed by HA", "Géré par la haute disponibilité"),
	}
	links = map[string]contract.State{
		"up":   view.State(contract.ToneGood, "Connected", "Connectée"),
		"down": view.State(contract.ToneWarning, "Disconnected", "Déconnectée"),
	}
)

func (g *guest) state() string {
	switch g.Status {
	case "running", "stopped":
		if g.Template == "1" {
			return "template"
		}
		return string(g.Status)
	case "paused", "suspended":
		return "paused"
	// The states that QEMU itself reports as failures.
	case "io-error", "internal-error", "guest-panicked", "watchdog":
		return "error"
	case "", "unknown":
		return "unknown"
	}
	return "other"
}

func known(states map[string]contract.State, v value, otherwise string) string {
	if _, ok := states[string(v)]; ok {
		return string(v)
	}
	return otherwise
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// macs are the addresses of the cards of each guest. They are not known for one
// whose settings could not be read.
func macs(guests []*guest) [][]string {
	out := make([][]string, len(guests))
	for i, g := range guests {
		out[i] = []string{}
		for _, c := range g.cards {
			if c.mac != "" {
				out[i] = append(out[i], c.mac)
			}
		}
	}
	return out
}

func guestsView(inv *inventory) contract.View {
	v := contract.View{ID: "guests",
		Title: contract.Text{"en": "Virtual machines", "fr": "Machines virtuelles"},
		Note: contract.Text{
			"en": "CPU and memory used are shares of what the machine was given. Memory may include what its system uses as a cache. The size is that of the boot disk only. “Running for” counts from when Proxmox VE started the machine on its current host: restarting the system from inside a virtual machine does not reset it.",
			"fr": "Le CPU et la mémoire utilisés sont des parts de ce que la machine a reçu. La mémoire peut inclure ce que son système utilise comme cache. La taille est celle du disque de démarrage seulement. « En marche depuis » compte à partir du lancement de la machine par Proxmox VE sur son hôte actuel : redémarrer le système de l’intérieur d’une machine virtuelle ne remet pas ce temps à zéro.",
		}}
	has := func(f func(*guest) bool) bool { return slices.ContainsFunc(inv.guests, f) }
	// A stopped machine uses nothing: its figures are left empty.
	live := func(f func(*guest) string) func(*guest) string {
		return func(g *guest) string {
			if s := g.state(); s == "stopped" || s == "template" || s == "unknown" {
				return ""
			}
			return f(g)
		}
	}
	view.Fill(&v, inv.guests, []view.Field[*guest]{
		{Column: view.Searched(view.Column("name", contract.TypeText, "Name", "Nom")), Cell: (*guest).label},
		{Column: view.Searched(view.Column("vmid", contract.TypeText, "ID", "ID")), Cell: func(g *guest) string { return string(g.VMID) }},
		{Column: view.States("state", "State", "État", guestStates), Cell: (*guest).state},
		{Column: view.Column("node", contract.TypeText, "Node", "Nœud"), Cell: func(g *guest) string { return string(g.Node) },
			Hidden: !inv.cluster()},
		{Column: view.Column("cpu", contract.TypePercent, "CPU used", "CPU utilisé"),
			Cell: live(func(g *guest) string { return share(g.CPU, "1") })},
		{Column: view.Column("cpus", contract.TypeNumber, "vCPUs", "vCPU"),
			Cell: func(g *guest) string { return g.MaxCPU.size() }},
		{Column: view.Column("memory", contract.TypePercent, "Memory used", "Mémoire utilisée"),
			Cell: live(func(g *guest) string { return share(g.Mem, g.MaxMem) })},
		{Column: view.Column("memory-size", contract.TypeBytes, "Memory", "Mémoire"),
			Cell: func(g *guest) string { return g.MaxMem.size() }},
		{Column: view.Column("disk-size", contract.TypeBytes, "Boot disk", "Disque de démarrage"),
			Cell: func(g *guest) string { return g.MaxDisk.size() }},
		{Column: view.Column("uptime", contract.TypeDuration, "Running for", "En marche depuis"),
			Cell: live(func(g *guest) string { return g.Uptime.size() })},
		{Column: view.States("on-boot", "Starts with the host", "Démarre avec l’hôte", starts),
			Cell: func(g *guest) string {
				if g.highlyAvailable() {
					return "ha"
				}
				if !g.read || g.Template == "1" {
					return ""
				}
				return yes(g.onBoot)
			}},
		{Column: view.States("kind", "Type", "Type", kinds), Cell: func(g *guest) string { return string(g.Type) },
			Hidden: !has(func(g *guest) bool { return g.Type == "lxc" })},
		{Column: view.States("task", "Operation in progress", "Opération en cours", locks),
			Cell: func(g *guest) string {
				if g.Lock == "" {
					return "none"
				}
				return known(locks, g.Lock, "other")
			}, Hidden: !has(func(g *guest) bool { return g.Lock != "" })},
		{Column: view.Searched(view.Column("tags", contract.TypeText, "Tags", "Étiquettes")),
			Cell:   func(g *guest) string { return strings.ReplaceAll(string(g.Tags), ";", ", ") },
			Hidden: !has(func(g *guest) bool { return g.Tags != "" })},
	})
	v.Device = &contract.Device{Name: "name", MACs: macs(inv.guests), Brief: []string{"vmid", "state", "uptime", "cpu", "memory"}}
	return v
}

func nodesView(inv *inventory) contract.View {
	v := contract.View{ID: "nodes", Title: contract.Text{"en": "Hosts", "fr": "Hôtes"}}
	live := func(f func(resource) string) func(resource) string {
		return func(n resource) string {
			if n.Status != "online" {
				return ""
			}
			return f(n)
		}
	}
	view.Fill(&v, inv.nodes, []view.Field[resource]{
		{Column: view.Searched(view.Column("name", contract.TypeText, "Name", "Nom")), Cell: func(n resource) string { return string(n.Node) }},
		{Column: view.States("state", "State", "État", nodeStates), Cell: func(n resource) string { return known(nodeStates, n.Status, "unknown") }},
		{Column: view.Column("cpu", contract.TypePercent, "CPU used", "CPU utilisé"), Cell: live(func(n resource) string {
			if n.MaxCPU.size() == "" {
				return "" // the token may not see it
			}
			return share(n.CPU, "1")
		})},
		{Column: view.Column("cpus", contract.TypeNumber, "Threads", "Threads"), Cell: func(n resource) string { return n.MaxCPU.size() }},
		{Column: view.Column("memory", contract.TypePercent, "Memory used", "Mémoire utilisée"), Cell: live(func(n resource) string { return share(n.Mem, n.MaxMem) })},
		{Column: view.Column("memory-size", contract.TypeBytes, "Memory", "Mémoire"), Cell: func(n resource) string { return n.MaxMem.size() }},
		{Column: view.Column("disk", contract.TypePercent, "System disk used", "Disque système utilisé"), Cell: live(func(n resource) string { return share(n.Disk, n.MaxDisk) })},
		{Column: view.Column("disk-size", contract.TypeBytes, "System disk", "Disque système"), Cell: func(n resource) string { return n.MaxDisk.size() }},
		{Column: view.Column("uptime", contract.TypeDuration, "Running for", "En marche depuis"), Cell: live(func(n resource) string { return n.Uptime.size() })},
	})
	return v
}

func storageView(inv *inventory) contract.View {
	v := contract.View{ID: "storage",
		Title: contract.Text{"en": "Storage", "fr": "Stockages"},
		Note: contract.Text{
			"en": "Disabled storage is not listed. “No recent measure” often means that the storage cannot be reached.",
			"fr": "Les stockages désactivés ne sont pas listés. « Pas de mesure récente » veut souvent dire que le stockage est injoignable.",
		}}
	view.Fill(&v, inv.storage, []view.Field[resource]{
		{Column: view.Searched(view.Column("name", contract.TypeText, "Name", "Nom")), Cell: func(s resource) string { return string(s.Storage) }},
		{Column: view.States("state", "State", "État", storageStates), Cell: func(s resource) string { return known(storageStates, s.Status, "unknown") }},
		{Column: view.Column("node", contract.TypeText, "Node", "Nœud"), Cell: func(s resource) string { return string(s.Node) }, Hidden: !inv.cluster()},
		{Column: view.Column("type", contract.TypeText, "Type", "Type"), Cell: func(s resource) string { return string(s.PluginType) }},
		{Column: view.Column("used", contract.TypePercent, "Used", "Utilisé"), Cell: func(s resource) string { return share(s.Disk, s.MaxDisk) }},
		{Column: view.Column("used-size", contract.TypeBytes, "Space used", "Espace utilisé"), Cell: func(s resource) string {
			if s.MaxDisk.size() == "" {
				return ""
			}
			return s.Disk.whole()
		}},
		{Column: view.Column("size", contract.TypeBytes, "Total space", "Espace total"), Cell: func(s resource) string { return s.MaxDisk.size() }},
		{Column: view.States("shared", "Shared between hosts", "Partagé entre hôtes", yesNo), Cell: func(s resource) string { return yes(s.Shared == "1") }, Hidden: !inv.cluster()},
		{Column: view.Column("content", contract.TypeText, "Content allowed", "Contenus autorisés"), Cell: func(s resource) string {
			list := strings.Split(string(s.Content), ",")
			slices.Sort(list)
			return strings.Join(list, ", ")
		}},
	})
	return v
}

func networkView(inv *inventory) contract.View {
	v := contract.View{ID: "network",
		Title: contract.Text{"en": "Network cards", "fr": "Cartes réseau"},
		Note: contract.Text{
			"en": "These are the settings of Proxmox VE. The address that a machine really uses is known to the machine, or to the DHCP server: search for its MAC address. A bridge can also be a virtual network (VNet) of the cluster: its VLAN is then set there, and not shown here. The firewall option of a card has an effect only if the firewall is also on for the machine and for the datacenter.",
			"fr": "Ce sont les réglages de Proxmox VE. L’adresse IP réellement utilisée est connue de la machine, ou du serveur DHCP : cherchez son adresse MAC. Un pont peut aussi être un réseau virtuel (VNet) du cluster : son VLAN y est alors réglé, et n’est pas affiché ici. L’option pare-feu d’une carte n’a d’effet que si le pare-feu est aussi actif pour la machine et pour le centre de données.",
		}}
	type item struct {
		*guest
		card
	}
	var items []item
	// States give the "no tag" case a text, and the reader a filter by VLAN.
	vlans := map[string]contract.State{"none": view.State(contract.ToneNeutral, "No tag", "Sans étiquette")}
	for _, g := range inv.guests {
		for _, c := range g.cards {
			items = append(items, item{g, c})
			if c.vlan != "" {
				vlans[c.vlan] = view.State(contract.ToneNeutral, c.vlan, c.vlan)
			}
		}
	}
	view.Fill(&v, items, []view.Field[item]{
		{Column: view.Searched(view.Column("machine", contract.TypeText, "Machine", "Machine")), Cell: func(i item) string { return i.label() }},
		{Column: view.Column("card", contract.TypeText, "Card", "Carte"), Cell: func(i item) string { return i.card.name }},
		{Column: view.Searched(view.Column("mac", contract.TypeMAC, "MAC address", "Adresse MAC")), Cell: func(i item) string { return i.mac }},
		{Column: view.Searched(view.Column("ip", contract.TypeIP, "Static IPv4 address", "Adresse IPv4 fixe")), Cell: func(i item) string { return i.ip },
			Hidden: !slices.ContainsFunc(items, func(i item) bool { return i.ip != "" })},
		{Column: view.Column("bridge", contract.TypeText, "Bridge", "Pont"), Cell: func(i item) string { return i.bridge }},
		{Column: view.States("vlan", "VLAN", "VLAN", vlans), Cell: func(i item) string { return cmp.Or(i.vlan, "none") }},
		{Column: view.Column("trunks", contract.TypeText, "Other VLANs let through", "Autres VLAN transmis"), Cell: func(i item) string { return i.trunks },
			Hidden: !slices.ContainsFunc(items, func(i item) bool { return i.trunks != "" })},
		{Column: view.States("link", "Link", "Liaison", links), Cell: func(i item) string {
			if i.unlinked {
				return "down"
			}
			return "up"
		}},
		{Column: view.States("firewall", "Firewall option", "Option pare-feu", yesNo), Cell: func(i item) string { return yes(i.firewall) }},
	})
	v.Device = &contract.Device{Name: "machine", Brief: []string{"card", "bridge"}}
	if v.Find("ip") >= 0 {
		v.Device.Brief = []string{"card", "ip", "bridge"}
	}
	return v
}
