// Package proxmox reads the state of a Proxmox VE 9 server or cluster through
// its API: guests and their backups, nodes, storage and network cards.
//
// The API can also change everything. Three things keep this module read-only:
// it only sends GET requests, it needs a token limited to the role PVEAuditor,
// and it refuses to work with a token that can do more.
//
// The guest agent is deliberately not used: a request to it is run inside the
// guest.
package proxmox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/module"
)

// longest is a little shorter than the one of module.Runner, so that a slow
// server gives its own message, or an incomplete document, instead of nothing.
const longest = 4 * time.Second

// parallel is how many requests are sent at the same time.
const parallel = 4

type settings struct {
	// URL is the address of the web interface of Proxmox VE.
	URL string `json:"url"`
	// CAFile is the authority that signed its certificate. When it is empty,
	// those of the system are used.
	CAFile string `json:"ca_file"`
	// TokenFile holds USER@REALM!NAME=SECRET.
	TokenFile string `json:"token_file"`
}

type reader struct {
	client client
	now    func() time.Time
	logs   logs
}

// New builds the module from its settings.
func New(raw json.RawMessage) (module.Module, error) {
	var s settings
	if err := module.DecodeSettings(raw, &s); err != nil {
		return nil, err
	}
	u, err := url.Parse(s.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || strings.Trim(u.Path, "/") != "" ||
		u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("url must look like https://host:8006")
	}
	if s.TokenFile == "" {
		return nil, errors.New("token_file is required")
	}
	return &reader{client: client{"https://" + u.Host, s.CAFile, s.TokenFile}, now: time.Now}, nil
}

// Read implements module.Module.
func (r *reader) Read(ctx context.Context) contract.Document {
	doc := contract.Document{
		Title:   contract.Text{"en": "Virtualisation (Proxmox VE)", "fr": "Virtualisation (Proxmox VE)"},
		Service: contract.Service{Name: "Proxmox VE"},
		ReadAt:  r.now().UTC(),
		Status:  contract.StatusOK,
	}
	ctx, cancel := context.WithTimeout(ctx, longest)
	defer cancel()
	if err := r.read(ctx, &doc); err != nil {
		p := errAnswer
		_ = errors.As(err, &p)
		doc.Status, doc.Messages, doc.Views = p.status, []contract.Text{p.text}, nil
	}
	return doc
}

func (r *reader) read(ctx context.Context, doc *contract.Document) error {
	s, err := r.client.open()
	if err != nil {
		return err
	}
	defer s.close()

	var version struct {
		Version string `json:"version"`
	}
	if err := s.get(ctx, "/version", small, &version); err != nil {
		return err
	}
	doc.Service.Version = version.Version
	if !strings.HasPrefix(version.Version, "9.") {
		return unsupported(
			"This version of Proxmox VE is not supported. Faraman knows version 9.",
			"Cette version de Proxmox VE n’est pas prise en charge. Faraman connaît la version 9.")
	}
	var rights map[string]map[string]any
	if err := s.get(ctx, "/access/permissions", maxAnswer, &rights); err != nil {
		return err
	}
	missing, err := checkRights(rights)
	if err != nil {
		return err
	}
	partial := func(en, fr string) {
		doc.Status = contract.StatusPartial
		doc.Messages = append(doc.Messages, contract.Text{"en": en, "fr": fr})
	}
	if len(missing) > 0 {
		en, fr := module.Some(missing, 20)
		partial("The token does not see everything, so that some tables may be incomplete. Give it the role PVEAuditor on the path /. Missing: "+en+".",
			"Le jeton ne voit pas tout, donc des tableaux peuvent être incomplets. Donnez-lui le rôle PVEAuditor sur le chemin /. Il manque : "+fr+".")
	}

	var all []resource
	if err := s.get(ctx, "/cluster/resources", maxAnswer, &all); err != nil {
		return err
	}
	inv, skipped := sortOut(all)
	if skipped > 0 {
		if skipped == 1 {
			partial("One unreadable item was left out.", "Un élément illisible a été écarté.")
		} else {
			partial(fmt.Sprintf("%d unreadable items were left out.", skipped), fmt.Sprintf("%d éléments illisibles ont été écartés.", skipped))
		}
	}
	// Proxmox shows "unknown" for what pvestatd has not measured recently.
	var silent []string
	for _, n := range inv.nodes {
		if n.Status == "unknown" {
			silent = append(silent, string(n.Node))
		}
	}
	if len(silent) > 0 {
		en, fr := module.Some(silent, 20)
		partial("Proxmox VE has no recent measure for: "+en+". Its pvestatd service may be stopped.",
			"Proxmox VE n’a pas de mesure récente pour : "+fr+". Son service pvestatd est peut-être arrêté.")
	}
	if len(inv.offline) > 0 {
		en, fr := module.Some(inv.offline, 20)
		partial("Proxmox VE sees these hosts as offline: "+en+". The state and the network cards of their machines are not known.",
			"Proxmox VE voit ces hôtes hors ligne : "+fr+". L’état et les cartes réseau de leurs machines ne sont pas connus.")
	}
	if failed := s.configs(ctx, inv.guests); len(failed) > 0 {
		en, fr := module.Some(failed, 20)
		partial("The settings of these guests could not be read, so that their network cards are missing: "+en+".",
			"Les réglages de ces machines n’ont pas pu être lus, donc leurs cartes réseau manquent : "+fr+".")
	}
	doc.Views = []contract.View{guestsView(inv)}
	// Without this right, Proxmox VE hides the tasks of others without saying so.
	if !slices.ContainsFunc(missing, func(m string) bool { return strings.HasPrefix(m, "Sys.Audit ") }) {
		made, failed := r.backups(ctx, s, inv)
		if len(failed) > 0 {
			en, fr := module.Some(failed, 20)
			partial("The tasks of these hosts could not be read, so that some backups are not known: "+en+".",
				"Les tâches de ces hôtes n’ont pas pu être lues, donc des sauvegardes ne sont pas connues : "+fr+".")
		}
		doc.Views = append(doc.Views, backupsView(inv, made, r.now()))
	}
	doc.Views = append(doc.Views, nodesView(inv), storageView(inv), networkView(inv))
	return nil
}

// needed are the rights without which a table would be silently incomplete,
// and the path that covers everything they are about. Proxmox VE leaves out of
// its answers what the token cannot see, without saying so.
var needed = []struct{ right, path string }{
	{"Datastore.Audit", "/storage"}, {"Sys.Audit", "/nodes"}, {"VM.Audit", "/vms"},
}

// checkRights refuses a token that can change something. All the rights that
// only allow reading end with ".Audit".
//
// Proxmox VE always lists the paths of needed, with the rights that come from
// above. The value of a right says if it also holds for what is below.
func checkRights(rights map[string]map[string]any) (missing []string, err error) {
	some := false
	for _, list := range rights {
		for right := range list {
			if !strings.HasSuffix(right, ".Audit") {
				return nil, unavailable(
					"The token can change Proxmox VE, so Faraman refuses to use it. Give it the role PVEAuditor only.",
					"Le jeton peut modifier Proxmox VE : Faraman refuse de l’utiliser. Donnez-lui seulement le rôle PVEAuditor.")
			}
			some = true
		}
	}
	if !some {
		return nil, unavailable(
			"The token has no right. The role PVEAuditor must be given to both the user and the token.",
			"Le jeton n’a aucun droit. Le rôle PVEAuditor doit être donné à la fois à l’utilisateur et au jeton.")
	}
	for _, n := range needed {
		if below := fmt.Sprint(rights[n.path][n.right]); below != "1" && below != "true" {
			missing = append(missing, n.right+" ("+n.path+")")
			continue
		}
		// A role given on one machine or one storage replaces the one that comes
		// from above, for example NoAccess. Proxmox VE lists the path, without
		// the right, or leaves it out when no right remains there.
		for _, path := range slices.Sorted(maps.Keys(rights)) {
			if _, has := rights[path][n.right]; !has && strings.HasPrefix(path, n.path+"/") {
				missing = append(missing, n.right+" ("+path+")")
			}
		}
	}
	return missing, nil
}

// configs completes the guests with their settings, and returns the names of
// those that could not be read. Those of an offline node are not asked for:
// Proxmox VE would wait for this node, and the others would not be read in time.
func (s *session) configs(ctx context.Context, guests []*guest) []string {
	var wg sync.WaitGroup
	slots := make(chan struct{}, parallel)
	for _, g := range guests {
		if g.offline {
			continue
		}
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			var raw map[string]json.RawMessage
			// "current" leaves out changes that wait for a restart.
			path := fmt.Sprintf("/nodes/%s/%s/%s/config?current=1", url.PathEscape(string(g.Node)), g.Type, g.VMID)
			if s.get(ctx, path, small, &raw) == nil {
				g.read = true
				g.onBoot = on(text(raw["onboot"]))
				g.created = creation(raw["meta"])
				g.cards = cards(string(g.Type), raw)
			}
		})
	}
	wg.Wait()
	var failed []string
	for _, g := range guests {
		if !g.read && !g.offline {
			failed = append(failed, g.label())
		}
	}
	slices.Sort(failed)
	return failed
}
