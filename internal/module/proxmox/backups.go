package proxmox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/module"
	"github.com/MrThomish/faraman/internal/module/view"
)

// The list of the archives would say more, but Proxmox VE only shows it to who
// may make backups: see check_volume_access in PVE::Storage. The list of the
// tasks asks for Sys.Audit, which only reads.

const (
	// tooOld leaves a day to a backup made every week.
	tooOld = 8 * 24 * time.Hour
	// maxTasks is above what a host keeps, two files of 50,000 bytes.
	maxTasks = 2000
	// logsAtOnce is how many logs are read each time, and logLines and logPages
	// how much of each one. A log never changes, so it is read once.
	logsAtOnce = 8
	logLines   = 10_000
	logPages   = 10
)

// job is a finished task of vzdump, the program that makes the backups of
// Proxmox VE, whether it was started by a schedule, a person or a script.
type job struct {
	UPID   value `json:"upid"`
	ID     value `json:"id"` // of the guest, empty when there are several
	Start  value `json:"starttime"`
	Status value `json:"status"`
}

// succeeded follows status_is_error of PVE::UPID.
func (j *job) succeeded() bool {
	return j.Status == "OK" || strings.HasPrefix(string(j.Status), "WARNINGS: ")
}

func (j *job) time() time.Time { return j.Start.time() }

func (v value) time() time.Time {
	t, _ := module.UnixTime(v.size())
	return t
}

// backup is what the tasks say about a guest.
type backup struct {
	tried, done time.Time
}

// backups is what the tasks of all the hosts say.
type backups struct {
	guests map[string]*backup // by identifier
	// partly is set when some tasks were not read: another backup may exist.
	partly bool
}

func (b *backups) add(vmid string, at time.Time, succeeded bool) {
	g := b.guests[vmid]
	if g == nil {
		g = &backup{}
		b.guests[vmid] = g
	}
	if at.After(g.tried) {
		g.tried = at
	}
	if succeeded && at.After(g.done) {
		g.done = at
	}
}

// outcome is what the log of a task with several guests said.
type outcome struct {
	succeeded map[string]bool // by guest
	// again is when to try once more to read a log that was not read whole.
	again time.Time
}

type logs struct {
	mu   sync.Mutex
	read map[string]*outcome // by task
}

// backups asks each host for its tasks, and also returns the hosts that did not
// give them.
func (r *reader) backups(ctx context.Context, s *session, inv *inventory) (*backups, []string) {
	all := &backups{guests: map[string]*backup{}, partly: len(inv.offline) > 0}
	created := map[string]time.Time{}
	for _, g := range inv.guests {
		created[string(g.VMID)] = g.created
	}
	// The identifier of a guest that was removed can serve again.
	add := func(vmid string, at time.Time, succeeded bool) {
		if !at.Before(created[vmid]) {
			all.add(vmid, at, succeeded)
		}
	}
	var failed []string
	type several struct {
		job
		node string
	}
	var jobs []several
	for _, n := range inv.nodes {
		node := string(n.Node)
		if slices.Contains(inv.offline, node) {
			continue
		}
		var tasks []job
		if err := s.get(ctx, fmt.Sprintf("/nodes/%s/tasks?typefilter=vzdump&limit=%d", url.PathEscape(node), maxTasks), maxAnswer, &tasks); err != nil {
			failed = append(failed, node)
			continue
		}
		for _, j := range tasks {
			switch {
			case j.UPID == "" || j.time().IsZero():
				all.partly = true
			case j.ID != "":
				add(string(j.ID), j.time(), j.succeeded())
			default:
				jobs = append(jobs, several{j, node})
			}
		}
	}
	slices.SortStableFunc(jobs, func(a, b several) int { return b.time().Compare(a.time()) })

	r.logs.mu.Lock()
	defer r.logs.mu.Unlock()
	kept := map[string]*outcome{}
	var wg sync.WaitGroup
	slots, found := make(chan struct{}, parallel), make([]*outcome, logsAtOnce)
	var asked []several
	for _, j := range jobs {
		if said := r.logs.read[string(j.UPID)]; said != nil && (said.again.IsZero() || r.now().Before(said.again)) {
			kept[string(j.UPID)] = said
		} else if len(asked) < logsAtOnce {
			i := len(asked)
			asked = append(asked, j)
			wg.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				said, whole := s.log(ctx, j.node, string(j.UPID))
				if whole {
					found[i] = &outcome{succeeded: said}
				} else if ctx.Err() == nil { // too slow is not a refusal
					found[i] = &outcome{succeeded: said, again: r.now().Add(time.Hour)}
				}
			})
		}
	}
	wg.Wait()
	for i, j := range asked {
		if found[i] != nil {
			kept[string(j.UPID)] = found[i]
		}
	}
	for _, j := range jobs {
		said := kept[string(j.UPID)]
		if said == nil {
			all.partly = true
			continue
		}
		all.partly = all.partly || !said.again.IsZero()
		for vmid, succeeded := range said.succeeded {
			add(vmid, j.time(), succeeded)
		}
	}
	if len(failed) == 0 { // the tasks of a silent host will be back
		r.logs.read = kept
	}
	all.partly = all.partly || len(failed) > 0
	return all, failed
}

// logLine is written by exec_backup_task of PVE::VZDump. The rest of the log,
// which holds paths and settings, is not used.
var logLine = regexp.MustCompile(`^(INFO: Starting|INFO: Finished|ERROR:) Backup of VM ([1-9][0-9]{2,8}) `)

// log says whether the backup of each guest of a task succeeded, and whether
// the log was read whole.
func (s *session) log(ctx context.Context, node, upid string) (said map[string]bool, whole bool) {
	said = map[string]bool{}
	for page := range logPages {
		var lines []struct {
			Text value `json:"t"`
		}
		path := fmt.Sprintf("/nodes/%s/tasks/%s/log?start=%d&limit=%d", url.PathEscape(node), url.PathEscape(upid), page*logLines, logLines)
		if s.get(ctx, path, maxAnswer, &lines) != nil {
			return said, false
		}
		for _, l := range lines {
			if m := logLine.FindStringSubmatch(string(l.Text)); m != nil {
				said[m[2]] = m[1] == "INFO: Finished"
			}
		}
		if len(lines) < logLines {
			return said, true
		}
	}
	return said, false
}

// creation reads the date in the setting "meta" of a virtual machine, such as
// "creation-qemu=10.1.2,ctime=1766000000". A container has none.
func creation(meta json.RawMessage) time.Time {
	for _, part := range strings.Split(text(meta), ",") {
		if at, ok := strings.CutPrefix(part, "ctime="); ok {
			return value(at).time()
		}
	}
	return time.Time{}
}

var backupStates = map[string]contract.State{
	"ok":      view.State(contract.ToneGood, "Successful", "Réussie"),
	"failed":  view.State(contract.ToneBad, "Last try failed", "Dernier essai en échec"),
	"old":     view.State(contract.ToneWarning, "Too old", "Trop ancienne"),
	"none":    view.State(contract.ToneWarning, "None known", "Aucune connue"),
	"unknown": view.State(contract.ToneNeutral, "Not known", "Non connue"),
}

func (b *backups) state(vmid string, now time.Time) string {
	g := b.guests[vmid]
	switch {
	case g != nil && !g.done.Before(g.tried) && now.Sub(g.done) <= tooOld:
		return "ok"
	case b.partly:
		return "unknown"
	case g == nil:
		return "none"
	case g.done.Before(g.tried):
		return "failed"
	}
	return "old"
}

func backupsView(inv *inventory, b *backups, now time.Time) contract.View {
	v := contract.View{ID: "backups",
		Title: contract.Text{"en": "Backups", "fr": "Sauvegardes"},
		Note: contract.Text{
			"en": "From the backup tasks (vzdump) that Proxmox VE remembers: it only keeps its latest tasks. “Successful” means that the backup was made: a copy, an encryption or a check done afterwards is not seen. “Too old” means more than 8 days. The date is that of the start. Templates are not listed.",
			"fr": "D’après les tâches de sauvegarde (vzdump) que Proxmox VE a en mémoire : il ne garde que ses dernières tâches. « Réussie » veut dire que la sauvegarde a été faite : une copie, un chiffrement ou une vérification faits ensuite ne sont pas vus. « Trop ancienne » veut dire plus de 8 jours. La date est celle du début. Les modèles ne sont pas listés.",
		}}
	guests := slices.DeleteFunc(slices.Clone(inv.guests), func(g *guest) bool { return g.Template == "1" })
	view.Fill(&v, guests, []view.Field[*guest]{
		{Column: view.Searched(view.Column("name", contract.TypeText, "Name", "Nom")), Cell: (*guest).label},
		{Column: view.Column("vmid", contract.TypeText, "ID", "ID"), Cell: func(g *guest) string { return string(g.VMID) }},
		{Column: view.States("state", "Backup", "Sauvegarde", backupStates), Cell: func(g *guest) string { return b.state(string(g.VMID), now) }},
		{Column: view.Column("done", contract.TypeTime, "Last successful", "Dernière réussie"), Cell: func(g *guest) string {
			if one := b.guests[string(g.VMID)]; one != nil && !one.done.IsZero() {
				return one.done.UTC().Format(time.RFC3339)
			}
			return ""
		}},
	})
	v.Device = &contract.Device{Name: "name", MACs: macs(guests), Brief: []string{"state", "done"}}
	return v
}
