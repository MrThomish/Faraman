package linux

import (
	"fmt"
	"strconv"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/module/view"
)

var (
	restartStates = map[string]contract.State{
		"kernel": view.State(contract.ToneWarning, "Yes, to use a newer kernel", "Oui, pour utiliser un noyau plus récent"),
		"asked":  view.State(contract.ToneWarning, "Yes, an update asks for it", "Oui, une mise à jour le demande"),
		"no":     view.State(contract.ToneNeutral, "No known reason", "Pas de raison connue"),
	}
	securityStates = map[string]contract.State{
		"yes": view.State(contract.ToneWarning, "Yes", "Oui"),
		"no":  view.State(contract.ToneNeutral, "Not marked as such", "Pas signalée comme telle"),
	}
	// reasons are those of $SERVICE_RESULT in systemd.exec(5).
	reasons = map[string]contract.State{
		"exit-code":       view.State(contract.ToneBad, "Ended with an error", "Terminé avec une erreur"),
		"signal":          view.State(contract.ToneBad, "Stopped by a signal", "Arrêté par un signal"),
		"core-dump":       view.State(contract.ToneBad, "Crashed", "Plantage"),
		"timeout":         view.State(contract.ToneBad, "Took too long", "Délai dépassé"),
		"watchdog":        view.State(contract.ToneBad, "Stopped answering", "Ne répondait plus"),
		"oom-kill":        view.State(contract.ToneBad, "Out of memory", "Mémoire insuffisante"),
		"start-limit-hit": view.State(contract.ToneBad, "Restarted too often", "Redémarré trop souvent"),
		"resources":       view.State(contract.ToneBad, "systemd could not prepare it", "systemd n’a pas pu le préparer"),
		"protocol":        view.State(contract.ToneBad, "Did not start as expected", "N’a pas démarré comme prévu"),
		"other":           view.State(contract.ToneBad, "Other reason", "Autre raison"),
	}
	certificateStates = map[string]contract.State{
		"valid":   view.State(contract.ToneGood, "Valid", "Valide"),
		"soon":    view.State(contract.ToneWarning, "Expires soon", "Expire bientôt"),
		"expired": view.State(contract.ToneBad, "Expired", "Expiré"),
		"early":   view.State(contract.ToneWarning, "Not valid yet", "Pas encore valide"),
		"unread":  view.State(contract.ToneWarning, "Could not be read", "N’a pas pu être lu"),
	}
)

func when(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// machineView is a summary: its states hold the numbers, so that an icon and
// words say at once whether there is something to do. The line of AIDE is only
// there when the agent reads it.
func machineView(m *machine, waiting *count, aide *integrity, withAIDE bool, now time.Time) contract.View {
	v := contract.View{ID: "machine", Kind: contract.KindFacts,
		Title: contract.Text{"en": "Machine", "fr": "Machine"},
		Note: contract.Text{
			"en": "The need to restart is known in two cases: a newer kernel is installed, or a package of Debian or Ubuntu asks for it. A service that still uses an old library is not seen. The date of the lists says how recent the updates can be: with apt it is when the repository of the security updates published its list, with dnf when the machine last checked the lists that hold them.",
			"fr": "Le besoin de redémarrer est connu dans deux cas : un noyau plus récent est installé, ou un paquet de Debian ou d’Ubuntu le demande. Un service qui utilise encore une ancienne bibliothèque n’est pas vu. La date des listes dit jusqu’où vont les mises à jour connues : avec apt, c’est celle où le dépôt des mises à jour de sécurité a publié sa liste, avec dnf, celle où la machine a vérifié pour la dernière fois les listes qui les contiennent.",
		}}
	updates, updatesKey := map[string]contract.State{"none": view.State(contract.ToneGood, "None", "Aucune")}, ""
	var lists, held string
	if waiting != nil {
		updatesKey, lists, held = "none", when(waiting.lists), strconv.Itoa(waiting.held)
		security := 0
		for _, u := range waiting.list {
			if u.security {
				security++
			}
		}
		if n := len(waiting.list); security > 0 {
			updatesKey = "security"
			updates[updatesKey] = view.State(contract.ToneWarning, fmt.Sprintf("%d, of which %d for security", n, security), fmt.Sprintf("%d, dont %d de sécurité", n, security))
		} else if n > 0 {
			updatesKey = "some"
			updates[updatesKey] = view.State(contract.ToneNeutral, strconv.Itoa(n), strconv.Itoa(n))
		} else if waiting.held > 0 { // which may be security updates
			updates[updatesKey] = view.State(contract.ToneNeutral, fmt.Sprintf("None to install, %d held back", waiting.held), fmt.Sprintf("Aucune à installer, %d retenues", waiting.held))
			if waiting.held == 1 {
				updates[updatesKey].Label["fr"] = "Aucune à installer, 1 retenue"
			}
		} else if waiting.old(now) { // none that these lists know
			updates[updatesKey] = view.State(contract.ToneNeutral, "None", "Aucune")
		}
	}
	services, servicesKey := map[string]contract.State{"none": view.State(contract.ToneGood, "None", "Aucun")}, ""
	if m.failed != nil {
		servicesKey = "none"
		if n := strconv.Itoa(len(m.failed)); n != "0" {
			servicesKey = "some"
			services[servicesKey] = view.State(contract.ToneBad, n, n)
		}
	}
	files := ""
	if aide != nil {
		files = aide.state
	}
	fixed := func(s string) func(*machine) string { return func(*machine) string { return s } }
	view.Fill(&v, []*machine{m}, []view.Field[*machine]{
		{Column: view.Searched(view.Column("name", contract.TypeText, "Name", "Nom")), Cell: fixed(m.name)},
		{Column: view.Column("system", contract.TypeText, "System", "Système"), Cell: fixed(m.system)},
		{Column: view.Column("kernel", contract.TypeText, "Kernel", "Noyau"), Cell: fixed(m.kernel)},
		{Column: view.Column("started", contract.TypeTime, "Started", "Démarrée"), Cell: fixed(when(m.started))},
		{Column: view.States("updates", "Updates waiting", "Mises à jour en attente", updates), Cell: fixed(updatesKey)},
		{Column: view.States("restart", "Restart needed", "Redémarrage nécessaire", restartStates), Cell: fixed(m.restart)},
		{Column: view.States("services", "Failed services", "Services en échec", services), Cell: fixed(servicesKey)},
		{Column: view.Column("held", contract.TypeNumber, "Updates held back", "Mises à jour retenues"), Cell: fixed(held), Hidden: held == "" || held == "0"},
		{Column: view.Column("fullest", contract.TypePercent, "Fullest disk", "Disque le plus rempli"), Cell: fixed(m.fullest)},
		{Column: view.Column("lists", contract.TypeTime, "Lists of packages", "Listes de paquets"), Cell: fixed(lists)},
		{Column: view.States("integrity", "File integrity (AIDE)", "Intégrité des fichiers (AIDE)", aide.states()), Cell: fixed(files), Hidden: !withAIDE},
	})
	v.Device = &contract.Device{Name: "name", MACs: [][]string{m.cards}, Brief: []string{"system", "updates", "restart", "services", "fullest"}}
	if withAIDE {
		v.Device.Brief = append(v.Device.Brief, "integrity")
	}
	return v
}

func updatesView(list []update) contract.View {
	v := contract.View{ID: "updates",
		Title: contract.Text{"en": "Updates waiting", "fr": "Mises à jour en attente"},
		Note: contract.Text{
			"en": "What an update would install now, according to the lists already on the machine. Packages held back or excluded by a setting are only counted, on the page “Machine”. A security update is one that the system marks as such, or that includes one.",
			"fr": "Ce qu’une mise à jour installerait maintenant, d’après les listes déjà présentes sur la machine. Les paquets retenus ou exclus par un réglage sont seulement comptés, sur la page « Machine ». Une mise à jour de sécurité est signalée comme telle par le système, ou en contient une.",
		}}
	view.Fill(&v, list, []view.Field[update]{
		{Column: view.Searched(view.Column("package", contract.TypeText, "Package", "Paquet")), Cell: func(u update) string { return u.name }},
		{Column: view.States("security", "Security update", "Mise à jour de sécurité", securityStates), Cell: func(u update) string {
			if u.security {
				return "yes"
			}
			return "no"
		}},
		{Column: view.Column("installed", contract.TypeText, "Installed", "Installée"), Cell: func(u update) string { return u.installed }},
		{Column: view.Column("available", contract.TypeText, "Available", "Disponible"), Cell: func(u update) string { return u.available }},
		{Column: view.Column("origin", contract.TypeText, "Repository", "Dépôt"), Cell: func(u update) string { return u.origin }},
	})
	return v
}

func servicesView(failed []service) contract.View {
	v := contract.View{ID: "services",
		Title: contract.Text{"en": "Failed services", "fr": "Services en échec"},
		Note: contract.Text{
			"en": "These are the units that systemd calls “failed”. To know more, on the machine: systemctl status, then the name.",
			"fr": "Ce sont les unités que systemd appelle « failed ». Pour en savoir plus, sur la machine : systemctl status, suivi du nom.",
		}}
	view.Fill(&v, failed, []view.Field[service]{
		{Column: view.Searched(view.Column("name", contract.TypeText, "Name", "Nom")), Cell: func(s service) string { return s.name }},
		{Column: view.Column("description", contract.TypeText, "Description", "Description"), Cell: func(s service) string { return s.description }},
		{Column: view.States("reason", "Reason", "Raison", reasons), Cell: func(s service) string { return s.reason }},
		{Column: view.Column("since", contract.TypeTime, "Since", "Depuis"), Cell: func(s service) string { return when(s.since) }},
	})
	return v
}

func disksView(disks []disk) contract.View {
	v := contract.View{ID: "disks",
		Title: contract.Text{"en": "Disks", "fr": "Disques"},
		Note: contract.Text{
			"en": "Each file system of the machine is listed once. Those on the network or in memory are left out. The share is the one that the command df gives: the free space leaves out what is kept for root. Sizes are rounded to the nearest value, where df -h always rounds them up. Inodes are the places for files: when none is left, no file can be created, even with space left. No space is shown for a folder that the agent is not allowed to reach, such as /boot/efi on a hardened machine.",
			"fr": "Chaque système de fichiers de la machine est listé une fois. Ceux du réseau ou en mémoire sont laissés de côté. La part est celle que donne la commande df : l’espace libre ne compte pas ce qui est réservé à root. Les tailles sont arrondies au plus proche, alors que df -h arrondit toujours au-dessus. Les inodes sont les emplacements de fichiers : quand il n’en reste plus, aucun fichier ne peut être créé, même s’il reste de l’espace. Aucun espace n’est affiché pour un dossier que l’agent n’a pas le droit d’atteindre, comme /boot/efi sur une machine durcie.",
		}}
	size := func(d disk, n uint64) string {
		if d.closed || d.broken {
			return ""
		}
		return strconv.FormatUint(n, 10)
	}
	view.Fill(&v, disks, []view.Field[disk]{
		{Column: view.Searched(view.Column("folder", contract.TypeText, "Folder", "Dossier")), Cell: func(d disk) string { return d.mount }},
		{Column: view.Column("used", contract.TypePercent, "Used", "Utilisé"), Cell: func(d disk) string { return d.used() }},
		{Column: view.Column("free", contract.TypeBytes, "Free space", "Espace libre"), Cell: func(d disk) string { return size(d, d.Available) }},
		{Column: view.Column("size", contract.TypeBytes, "Total space", "Espace total"), Cell: func(d disk) string { return size(d, d.Size) }},
		{Column: view.Column("inodes", contract.TypePercent, "Inodes used", "Inodes utilisés"), Cell: func(d disk) string { return d.slots() }},
		{Column: view.Column("type", contract.TypeText, "Type", "Type"), Cell: func(d disk) string { return d.kind }},
	})
	return v
}

func certificatesView(list []certificate, now time.Time) contract.View {
	v := contract.View{ID: "certificates",
		Title: contract.Text{"en": "Certificates", "fr": "Certificats"},
		Note: contract.Text{
			"en": "Only the files and addresses given to the agent are read. When a file or a service gives several certificates, the first one is shown, that of the service: the date of the authorities that follow is not checked. “Expires soon” means under 30 days, or under a quarter of its life for a shorter certificate.",
			"fr": "Seuls les fichiers et les adresses donnés à l’agent sont lus. Quand un fichier ou un service donne plusieurs certificats, c’est le premier qui est affiché, celui du service : la date des autorités qui suivent n’est pas vérifiée. « Expire bientôt » veut dire moins de 30 jours, ou moins d’un quart de sa durée de vie pour un certificat plus court.",
		}}
	view.Fill(&v, list, []view.Field[certificate]{
		{Column: view.Searched(view.Column("place", contract.TypeText, "File or address", "Fichier ou adresse")), Cell: func(c certificate) string { return c.place }},
		{Column: view.States("state", "State", "État", certificateStates), Cell: func(c certificate) string { return c.state(now) }},
		{Column: view.Column("until", contract.TypeTime, "Expires", "Expire"), Cell: func(c certificate) string { return when(c.until) }},
		{Column: view.Searched(view.Column("names", contract.TypeText, "Names", "Noms")), Cell: func(c certificate) string { return c.name }},
	})
	return v
}
