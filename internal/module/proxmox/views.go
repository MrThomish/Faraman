package proxmox

import (
	"cmp"
	"slices"
	"strings"

	"github.com/MrThomish/planier/internal/contract"
)

func state(tone contract.Tone, en, fr string) contract.State {
	return contract.State{Tone: tone, Label: contract.Text{"en": en, "fr": fr}}
}

var (
	guestStates = map[string]contract.State{
		"running":  state(contract.ToneGood, "Running", "En marche"),
		"stopped":  state(contract.ToneNeutral, "Stopped", "Arrêtée"),
		"template": state(contract.ToneNeutral, "Template", "Modèle"),
		"paused":   state(contract.ToneWarning, "Paused", "En pause"),
		"error":    state(contract.ToneBad, "Halted by an error", "Bloquée par une erreur"),
		"other":    state(contract.ToneWarning, "In transition", "En transition"),
		"unknown":  state(contract.ToneWarning, "No recent measure", "Pas de mesure récente"),
	}
	nodeStates = map[string]contract.State{
		"online":  state(contract.ToneGood, "Online", "En ligne"),
		"offline": state(contract.ToneBad, "Offline", "Hors ligne"),
		"unknown": state(contract.ToneWarning, "No recent measure", "Pas de mesure récente"),
	}
	storageStates = map[string]contract.State{
		"available": state(contract.ToneGood, "Available", "Disponible"),
		"unknown":   state(contract.ToneWarning, "No recent measure", "Pas de mesure récente"),
	}
	kinds = map[string]contract.State{
		"qemu": state(contract.ToneNeutral, "Virtual machine", "Machine virtuelle"),
		"lxc":  state(contract.ToneNeutral, "Container", "Conteneur"),
	}
	locks = map[string]contract.State{
		"backup":    state(contract.ToneNeutral, "Backup", "Sauvegarde"),
		"snapshot":  state(contract.ToneNeutral, "Snapshot", "Instantané"),
		"rollback":  state(contract.ToneNeutral, "Rollback", "Retour à un instantané"),
		"migrate":   state(contract.ToneNeutral, "Migration", "Migration"),
		"clone":     state(contract.ToneNeutral, "Clone", "Clonage"),
		"create":    state(contract.ToneNeutral, "Creation or restore", "Création ou restauration"),
		"suspended": state(contract.ToneNeutral, "Suspended to disk", "Suspendue sur disque"),
		"other":     state(contract.ToneNeutral, "Other", "Autre"),
		"none":      state(contract.ToneNeutral, "None", "Aucune"),
	}
	yesNo = map[string]contract.State{
		"yes": state(contract.ToneNeutral, "Yes", "Oui"),
		"no":  state(contract.ToneNeutral, "No", "Non"),
	}
	links = map[string]contract.State{
		"up":   state(contract.ToneGood, "Connected", "Connectée"),
		"down": state(contract.ToneWarning, "Disconnected", "Déconnectée"),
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

func column(id string, t contract.Type, en, fr string) contract.Column {
	return contract.Column{ID: id, Type: t, Title: contract.Text{"en": en, "fr": fr}}
}

func searched(c contract.Column) contract.Column {
	c.Search = true
	return c
}

func states(id, en, fr string, s map[string]contract.State) contract.Column {
	c := column(id, contract.TypeState, en, fr)
	c.States = s
	return c
}

// field is a column and how to fill it. Columns that would be empty or the
// same everywhere are left out with "when".
type field[T any] struct {
	column contract.Column
	cell   func(T) string
	hidden bool
}

func fill[T any](v *contract.View, items []T, fields []field[T]) {
	v.Kind, v.Rows = contract.KindTable, [][]string{}
	fields = slices.DeleteFunc(fields, func(f field[T]) bool { return f.hidden })
	for _, f := range fields {
		v.Columns = append(v.Columns, f.column)
	}
	for _, item := range items {
		row := make([]string, len(fields))
		for i, f := range fields {
			row[i] = f.cell(item)
		}
		v.Rows = append(v.Rows, row)
	}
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
	fill(&v, inv.guests, []field[*guest]{
		{column: searched(column("name", contract.TypeText, "Name", "Nom")), cell: (*guest).label},
		{column: searched(column("vmid", contract.TypeText, "ID", "ID")), cell: func(g *guest) string { return string(g.VMID) }},
		{column: states("state", "State", "État", guestStates), cell: (*guest).state},
		{column: column("node", contract.TypeText, "Node", "Nœud"), cell: func(g *guest) string { return string(g.Node) },
			hidden: !inv.cluster()},
		{column: column("cpu", contract.TypePercent, "CPU used", "CPU utilisé"),
			cell: live(func(g *guest) string { return share(g.CPU, "1") })},
		{column: column("cpus", contract.TypeNumber, "vCPUs", "vCPU"),
			cell: func(g *guest) string { return g.MaxCPU.size() }},
		{column: column("memory", contract.TypePercent, "Memory used", "Mémoire utilisée"),
			cell: live(func(g *guest) string { return share(g.Mem, g.MaxMem) })},
		{column: column("memory-size", contract.TypeBytes, "Memory", "Mémoire"),
			cell: func(g *guest) string { return g.MaxMem.size() }},
		{column: column("disk-size", contract.TypeBytes, "Boot disk", "Disque de démarrage"),
			cell: func(g *guest) string { return g.MaxDisk.size() }},
		{column: column("uptime", contract.TypeDuration, "Running for", "En marche depuis"),
			cell: live(func(g *guest) string { return g.Uptime.size() })},
		{column: states("on-boot", "Starts with the host", "Démarre avec l’hôte", yesNo),
			cell: func(g *guest) string {
				if !g.read || g.Template == "1" {
					return ""
				}
				return yes(g.onBoot)
			}},
		{column: states("kind", "Type", "Type", kinds), cell: func(g *guest) string { return string(g.Type) },
			hidden: !has(func(g *guest) bool { return g.Type == "lxc" })},
		{column: states("task", "Operation in progress", "Opération en cours", locks),
			cell: func(g *guest) string {
				if g.Lock == "" {
					return "none"
				}
				return known(locks, g.Lock, "other")
			}, hidden: !has(func(g *guest) bool { return g.Lock != "" })},
		{column: searched(column("tags", contract.TypeText, "Tags", "Étiquettes")),
			cell:   func(g *guest) string { return strings.ReplaceAll(string(g.Tags), ";", ", ") },
			hidden: !has(func(g *guest) bool { return g.Tags != "" })},
	})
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
	fill(&v, inv.nodes, []field[resource]{
		{column: searched(column("name", contract.TypeText, "Name", "Nom")), cell: func(n resource) string { return string(n.Node) }},
		{column: states("state", "State", "État", nodeStates), cell: func(n resource) string { return known(nodeStates, n.Status, "unknown") }},
		{column: column("cpu", contract.TypePercent, "CPU used", "CPU utilisé"), cell: live(func(n resource) string {
			if n.MaxCPU.size() == "" {
				return "" // the token may not see it
			}
			return share(n.CPU, "1")
		})},
		{column: column("cpus", contract.TypeNumber, "Threads", "Threads"), cell: func(n resource) string { return n.MaxCPU.size() }},
		{column: column("memory", contract.TypePercent, "Memory used", "Mémoire utilisée"), cell: live(func(n resource) string { return share(n.Mem, n.MaxMem) })},
		{column: column("memory-size", contract.TypeBytes, "Memory", "Mémoire"), cell: func(n resource) string { return n.MaxMem.size() }},
		{column: column("disk", contract.TypePercent, "System disk used", "Disque système utilisé"), cell: live(func(n resource) string { return share(n.Disk, n.MaxDisk) })},
		{column: column("disk-size", contract.TypeBytes, "System disk", "Disque système"), cell: func(n resource) string { return n.MaxDisk.size() }},
		{column: column("uptime", contract.TypeDuration, "Running for", "En marche depuis"), cell: live(func(n resource) string { return n.Uptime.size() })},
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
	fill(&v, inv.storage, []field[resource]{
		{column: searched(column("name", contract.TypeText, "Name", "Nom")), cell: func(s resource) string { return string(s.Storage) }},
		{column: states("state", "State", "État", storageStates), cell: func(s resource) string { return known(storageStates, s.Status, "unknown") }},
		{column: column("node", contract.TypeText, "Node", "Nœud"), cell: func(s resource) string { return string(s.Node) }, hidden: !inv.cluster()},
		{column: column("type", contract.TypeText, "Type", "Type"), cell: func(s resource) string { return string(s.PluginType) }},
		{column: column("used", contract.TypePercent, "Used", "Utilisé"), cell: func(s resource) string { return share(s.Disk, s.MaxDisk) }},
		{column: column("used-size", contract.TypeBytes, "Space used", "Espace utilisé"), cell: func(s resource) string {
			if s.MaxDisk.size() == "" {
				return ""
			}
			return s.Disk.whole()
		}},
		{column: column("size", contract.TypeBytes, "Total space", "Espace total"), cell: func(s resource) string { return s.MaxDisk.size() }},
		{column: states("shared", "Shared between hosts", "Partagé entre hôtes", yesNo), cell: func(s resource) string { return yes(s.Shared == "1") }, hidden: !inv.cluster()},
		{column: column("content", contract.TypeText, "Content allowed", "Contenus autorisés"), cell: func(s resource) string {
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
			"en": "These are the settings of Proxmox VE. The address that a machine really uses is known to the machine, or to the DHCP server: search for its MAC address. The firewall option of a card has an effect only if the firewall is also on for the machine and for the datacenter.",
			"fr": "Ce sont les réglages de Proxmox VE. L’adresse IP réellement utilisée est connue de la machine, ou du serveur DHCP : cherchez son adresse MAC. L’option pare-feu d’une carte n’a d’effet que si le pare-feu est aussi actif pour la machine et pour le centre de données.",
		}}
	type item struct {
		*guest
		card
	}
	var items []item
	// States give the "no tag" case a text, and the reader a filter by VLAN.
	vlans := map[string]contract.State{"none": state(contract.ToneNeutral, "No tag", "Sans étiquette")}
	for _, g := range inv.guests {
		for _, c := range g.cards {
			items = append(items, item{g, c})
			if c.vlan != "" {
				vlans[c.vlan] = state(contract.ToneNeutral, c.vlan, c.vlan)
			}
		}
	}
	fill(&v, items, []field[item]{
		{column: searched(column("machine", contract.TypeText, "Machine", "Machine")), cell: func(i item) string { return i.label() }},
		{column: column("card", contract.TypeText, "Card", "Carte"), cell: func(i item) string { return i.card.name }},
		{column: searched(column("mac", contract.TypeMAC, "MAC address", "Adresse MAC")), cell: func(i item) string { return i.mac }},
		{column: searched(column("ip", contract.TypeIP, "Static IPv4 address", "Adresse IPv4 fixe")), cell: func(i item) string { return i.ip },
			hidden: !slices.ContainsFunc(items, func(i item) bool { return i.ip != "" })},
		{column: column("bridge", contract.TypeText, "Bridge", "Pont"), cell: func(i item) string { return i.bridge }},
		{column: states("vlan", "VLAN", "VLAN", vlans), cell: func(i item) string { return cmp.Or(i.vlan, "none") }},
		{column: states("link", "Link", "Liaison", links), cell: func(i item) string {
			if i.unlinked {
				return "down"
			}
			return "up"
		}},
		{column: states("firewall", "Firewall option", "Option pare-feu", yesNo), cell: func(i item) string { return yes(i.firewall) }},
	})
	return v
}
