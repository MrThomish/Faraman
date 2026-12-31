package web

import (
	"cmp"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MrThomish/faraman/internal/auth"
	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/qr"
	"github.com/MrThomish/faraman/internal/webcert"
)

// accountPages adds the pages about accounts to those that need a session.
func (s *Server) accountPages(mux *http.ServeMux) {
	mux.HandleFunc("GET /account", s.ownAccount)
	mux.HandleFunc("GET /account/data", s.ownData)
	mux.HandleFunc("GET /account/email", s.ownEmail)
	mux.HandleFunc("POST /account/email", s.ownEmail)
	mux.HandleFunc("GET /account/password", s.ownPassword)
	mux.HandleFunc("POST /account/password", s.ownPassword)
	mux.HandleFunc("GET /account/code", s.ownCode)
	mux.HandleFunc("POST /account/code", s.ownCode)

	for path, page := range map[string]http.HandlerFunc{
		"/admin/users":                  s.users,
		"/admin/groups":                 s.groups,
		"/admin/sessions":               s.sessions,
		"/admin/users/{name}":           s.userDetails,
		"/admin/new-user":               s.editUser,
		"/admin/users/{name}/edit":      s.editUser,
		"/admin/users/{name}/{action}":  s.userAction,
		"/admin/new-group":              s.editGroup,
		"/admin/groups/{group}":         s.editGroup,
		"/admin/groups/{group}/delete":  s.deleteGroup,
		"/admin/sessions/{session}/end": s.endSession,
	} {
		mux.HandleFunc("GET "+path, s.adminOnly(page))
		mux.HandleFunc("POST "+path, s.adminOnly(page))
	}
	s.certificatePages(mux)
}

// adminOnly hides a page from the other accounts: for them, it does not exist.
func (s *Server) adminOnly(page http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !viewer(r).Admin {
			s.message(w, r, http.StatusNotFound, "notfound")
			return
		}
		page(w, r)
	}
}

// adminTabs are the parts of the administration.
func (s *Server) adminTabs(l locale, current string) (tabs []menuLink) {
	parts := []string{"users", "groups", "sessions"}
	if s.Certificate != nil {
		parts = append(parts, "certificate")
	}
	for _, one := range parts {
		tabs = append(tabs, menuLink{Title: l.T(one + ".title"), Link: "/admin/" + one, Current: one == current})
	}
	return tabs
}

// both is a text of the interface in every language, for its own tables.
func both(key string) contract.Text {
	t := contract.Text{}
	for _, l := range Languages {
		t[l.Code] = catalogs[l.Code][key]
	}
	return t
}

// record leaves a trace of each change in the log of the system.
func record(r *http.Request, action, what string) {
	slog.Info("accounts changed", "action", action, "on", what, "by", viewer(r).Name, "address", address(r))
}

func (l locale) refusal(err error) string {
	var refused auth.Refusal
	var weak auth.Weakness
	switch {
	case errors.As(err, &refused):
		return l.T("refused." + string(refused))
	case errors.As(err, &weak):
		return l.T("weak."+string(weak), "max", auth.MaxPassword)
	case auth.IsWrongCode(err):
		return l.T("refused.code")
	}
	slog.Error("accounts cannot be changed", "error", err)
	return l.T("refused.error")
}

// current stands for the password and the code of the person, together: they
// are never told which one is wrong.
const current = "current"

// wrongField names the field that a refusal is about, by its id in form.html,
// or nothing when no field is wrong.
func wrongField(err error) string {
	var refused auth.Refusal
	var weak auth.Weakness
	var certificate webcert.Refusal
	switch {
	case errors.As(err, &refused):
		switch refused {
		case auth.BadName, auth.NameTaken, auth.BadGroup, auth.GroupTaken:
			return "name"
		case auth.BadEmail:
			return "email"
		}
	case errors.As(err, &weak):
		return "new-password"
	case auth.IsWrongCode(err):
		return "code"
	case errors.As(err, &certificate):
		switch certificate {
		case webcert.BadNames:
			return "names"
		case webcert.NoRequest, webcert.TrialIsOver:
			return ""
		}
		return "pasted" // a file that is refused is shown again there
	}
	return ""
}

// --- lists -------------------------------------------------------------------

type accountsPage struct {
	Tabs     []menuLink
	Obstacle auth.Obstacle
	// BuiltIn warns that the account made at installation is still in use.
	BuiltIn string
	Table   table
	Add     string // address of the form that adds a line
	AddText string
	Done    string
	Hint    string
}

func (s *Server) accountsPage(w http.ResponseWriter, r *http.Request, name string, p accountsPage) {
	l := s.locale(r)
	p.Tabs = s.adminTabs(l, name)
	if done := r.URL.Query().Get("done"); done != "" && catalogs["en"]["done."+done] != "" {
		p.Done = l.T("done." + done)
	}
	p.Obstacle = s.Auth.Obstacle()
	p.Hint = l.T(name + ".hint")
	s.render(w, r, http.StatusOK, "accounts", name+".title", p)
}

func (p accountsPage) sheet() (page, pages int) { return p.Table.sheet() }

func (l locale) groupName(g *auth.Group) string {
	if g.Name == "" {
		return l.T("groups.all")
	}
	return g.Name
}

func (l locale) groupNames(all *auth.Accounts, ids []string) string {
	var names []string
	for _, id := range ids {
		if g := all.Group(id); g != nil {
			names = append(names, l.groupName(g))
		}
	}
	slices.SortFunc(names, compareText)
	return strings.Join(names, ", ")
}

// sourceNames writes sources the way the menu does.
func (s *Server) sourceNames(l locale, ids []string) string {
	if slices.Contains(ids, auth.Everything) {
		return l.T("sources.all")
	}
	var names []string
	for _, st := range s.Collector.States() {
		if slices.Contains(ids, st.ID) {
			names = append(names, st.Name)
		}
	}
	return strings.Join(names, ", ")
}

func role(u *auth.User) string {
	if u.BuiltIn {
		return "built-in"
	}
	return string(u.Role)
}

func (s *Server) accountState(all *auth.Accounts, u *auth.User) string {
	switch {
	case all.IsBlocked(u):
		return "blocked"
	case u.Ready():
		return "active"
	case u.Link != nil && time.Now().Before(u.Link.Until):
		return "waiting"
	case u.Link == nil:
		return "no-link"
	}
	return "expired"
}

func states(prefix string, tones map[string]contract.Tone) map[string]contract.State {
	out := map[string]contract.State{}
	for key, tone := range tones {
		out[key] = contract.State{Label: both(prefix + key), Tone: tone}
	}
	return out
}

var (
	roleStates = states("role.", map[string]contract.Tone{
		"admin": contract.ToneNeutral, "user": contract.ToneNeutral, "built-in": contract.ToneNeutral})
	accountStates = states("state.", map[string]contract.Tone{
		"active": contract.ToneGood, "blocked": contract.ToneBad, "waiting": contract.ToneNeutral, "expired": contract.ToneWarning, "no-link": contract.ToneWarning})
)

func (s *Server) users(w http.ResponseWriter, r *http.Request) {
	all, err := s.Auth.Accounts()
	if err != nil {
		s.failed(w, r, err)
		return
	}
	l := s.locale(r)
	open := map[string]int{}
	for _, one := range s.Auth.Sessions() {
		open[one.User]++
	}
	v := contract.View{ID: "users", Kind: contract.KindTable, Title: both("users.title"), Columns: []contract.Column{
		{ID: "name", Title: both("users.name"), Type: contract.TypeText},
		{ID: "role", Title: both("users.role"), Type: contract.TypeState, States: roleStates},
		{ID: "state", Title: both("users.state"), Type: contract.TypeState, States: accountStates},
		{ID: "groups", Title: both("groups.title"), Type: contract.TypeText},
		{ID: "email", Title: both("users.email"), Type: contract.TypeText},
		{ID: "sessions", Title: both("sessions.title"), Type: contract.TypeNumber},
	}}
	others := false
	for i := range all.Users {
		u := &all.Users[i]
		others = others || !u.BuiltIn && u.Role == auth.RoleAdmin && u.Ready() && !u.Blocked
		v.Rows = append(v.Rows, []string{u.Name, role(u), s.accountState(all, u), l.groupNames(all, u.Groups), u.Email,
			strconv.Itoa(open[u.Name]), "/admin/users/" + url.PathEscape(u.Name)})
	}
	p := accountsPage{Add: "/admin/new-user", AddText: l.T("users.add"), Table: l.ownTable(&v, r.URL.Path, r.URL.Query(), l.T("users.open"))}
	if b := all.BuiltIn(); b != nil {
		switch {
		case all.Rescued(b):
			p.BuiltIn = l.T("built-in.rescued", "name", b.Name)
		case !b.Blocked && others:
			p.BuiltIn = l.T("built-in.block", "name", b.Name)
		case !b.Blocked:
			p.BuiltIn = l.T("built-in.replace", "name", b.Name)
		}
	}
	s.accountsPage(w, r, "users", p)
}

func (s *Server) groups(w http.ResponseWriter, r *http.Request) {
	all, err := s.Auth.Accounts()
	if err != nil {
		s.failed(w, r, err)
		return
	}
	l := s.locale(r)
	v := contract.View{ID: "groups", Kind: contract.KindTable, Title: both("groups.title"), Columns: []contract.Column{
		{ID: "name", Title: both("groups.name"), Type: contract.TypeText},
		{ID: "sources", Title: both("groups.sources"), Type: contract.TypeText},
		{ID: "members", Title: both("groups.members"), Type: contract.TypeNumber},
	}}
	for i := range all.Groups {
		g := &all.Groups[i]
		v.Rows = append(v.Rows, []string{l.groupName(g), s.sourceNames(l, g.Sources), strconv.Itoa(len(members(all, g.ID))),
			"/admin/groups/" + g.ID})
	}
	s.accountsPage(w, r, "groups", accountsPage{Add: "/admin/new-group", AddText: l.T("groups.add"),
		Table: l.ownTable(&v, r.URL.Path, r.URL.Query(), l.T("edit"))})
}

func members(all *auth.Accounts, group string) []string {
	var out []string
	for i := range all.Users {
		if slices.Contains(all.Users[i].Groups, group) {
			out = append(out, all.Users[i].Name)
		}
	}
	return out
}

// sessionTable shows open sessions, of one account or of all.
func (s *Server) sessionTable(l locale, r *http.Request, user string, end bool) table {
	v := contract.View{ID: "sessions", Kind: contract.KindTable, Title: both("sessions.title"), Columns: []contract.Column{
		{ID: "name", Title: both("users.name"), Type: contract.TypeText},
		{ID: "address", Title: both("sessions.address"), Type: contract.TypeText},
		{ID: "since", Title: both("sessions.since"), Type: contract.TypeTime},
		{ID: "length", Title: both("sessions.length"), Type: contract.TypeDuration},
		{ID: "last", Title: both("sessions.last"), Type: contract.TypeTime},
		{ID: "until", Title: both("sessions.until"), Type: contract.TypeTime},
	}}
	for _, one := range s.Auth.Sessions() {
		if user != "" && one.User != user {
			continue
		}
		link := "/admin/sessions/" + one.ID + "/end"
		if one.ID == viewer(r).Session {
			link = "" // signing out does it
		}
		length := l.now.Sub(one.Created)
		if length > time.Minute {
			length = length.Truncate(time.Minute)
		}
		v.Rows = append(v.Rows, []string{one.User, one.Address, one.Created.Format(time.RFC3339),
			strconv.FormatInt(int64(max(length, 0)/time.Second), 10), one.Last.Format(time.RFC3339), one.Until.Format(time.RFC3339), link})
	}
	action := ""
	if end {
		action = l.T("sessions.end")
	}
	t := l.ownTable(&v, r.URL.Path, r.URL.Query(), action)
	t.NoLink = l.T("sessions.current")
	return t
}

func (s *Server) sessions(w http.ResponseWriter, r *http.Request) {
	s.accountsPage(w, r, "sessions", accountsPage{Table: s.sessionTable(s.locale(r), r, "", true)})
}

func (s *Server) failed(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("accounts cannot be read", "error", err)
	s.message(w, r, http.StatusServiceUnavailable, "accounts-unreadable")
}

// --- one account ---------------------------------------------------------------

type accountPage struct {
	Heading  string
	Name     string
	Own      bool
	Facts    []fact
	Notes    []string
	Obstacle auth.Obstacle
	Actions  []menuLink
	Sessions table
	Done     string
	Back     string
	BackText string
}

type fact struct {
	Title, Text string
	Tone        contract.Tone
}

func (s *Server) facts(l locale, all *auth.Accounts, u *auth.User) []fact {
	none := func(v string) string { return cmp.Or(v, l.T("none")) }
	state := s.accountState(all, u)
	out := []fact{
		{l.T("users.state"), l.T("state." + state), accountStates[state].Tone},
		{l.T("users.role"), l.T("role." + role(u)), ""},
		{l.T("groups.title"), none(l.groupNames(all, u.Groups)), ""},
		{l.T("groups.sources"), cmp.Or(s.sourceNames(l, all.Sources(u)), l.T("sources.none")), ""},
		{l.T("users.email"), none(u.Email), ""},
	}
	if state == "waiting" {
		out = append(out, fact{l.T("link.until"), l.dateTime(u.Link.Until), ""})
	}
	return out
}

func (s *Server) userDetails(w http.ResponseWriter, r *http.Request) {
	all, err := s.Auth.Accounts()
	if err != nil {
		s.failed(w, r, err)
		return
	}
	u := all.User(r.PathValue("name"))
	if u == nil {
		s.message(w, r, http.StatusNotFound, "notfound")
		return
	}
	l := s.locale(r)
	p := accountPage{Heading: l.T("users.one", "name", u.Name), Name: u.Name, Facts: s.facts(l, all, u), Obstacle: s.Auth.Obstacle(), Sessions: s.sessionTable(l, r, u.Name, true),
		Back: "/admin/users", BackText: l.T("users.back")}
	if done := r.URL.Query().Get("done"); done != "" && catalogs["en"]["done."+done] != "" {
		p.Done = l.T("done." + done)
	}
	if all.Rescued(u) {
		p.Notes = append(p.Notes, l.T("built-in.rescued", "name", u.Name))
	}
	action := func(name string) {
		p.Actions = append(p.Actions, menuLink{Title: l.T(name), Link: "/admin/users/" + url.PathEscape(u.Name) + "/" + name})
	}
	action("edit")
	if u.Name == viewer(r).Name {
		p.Notes = append(p.Notes, l.T("users.yourself"))
	} else {
		action("reset")
		if u.Blocked {
			action("unblock")
		} else {
			action("block")
		}
		if !u.BuiltIn {
			action("delete")
		}
	}
	s.render(w, r, http.StatusOK, "account", "", p)
}

func (p accountPage) title() string { return p.Heading }

func (s *Server) ownAccount(w http.ResponseWriter, r *http.Request) {
	all, err := s.Auth.Accounts()
	if err != nil {
		s.failed(w, r, err)
		return
	}
	l := s.locale(r)
	v := viewer(r)
	u := all.User(v.Name)
	if u == nil { // deleted since the rights were read
		s.message(w, r, http.StatusNotFound, "notfound")
		return
	}
	p := accountPage{Heading: l.T("own.title"), Name: v.Name, Own: true, Facts: s.facts(l, all, u)[1:], Obstacle: s.Auth.Obstacle(),
		Sessions: s.sessionTable(l, r, v.Name, false)}
	if done := r.URL.Query().Get("done"); slices.Contains([]string{"password", "code", "email"}, done) {
		p.Done = l.T("done." + done)
	}
	for _, one := range []string{"password", "code", "email"} {
		p.Actions = append(p.Actions, menuLink{Title: l.T("own." + one), Link: "/account/" + one})
	}
	if v.BuiltIn {
		p.Notes = append(p.Notes, l.T("built-in.you"))
	}
	if s.mailing() && v.Email == "" {
		p.Notes = append(p.Notes, l.T("own.no-email"))
	}
	s.render(w, r, http.StatusOK, "account", "", p)
}

// --- forms ----------------------------------------------------------------------

// formPage is every page that changes accounts or the certificate. A form repeats what was typed
// when it is refused, except passwords and codes.
type formPage struct {
	Name    string // chooses the fields
	Heading string
	Text    string
	Warning string // what to know before going on
	Problem string
	Wrong   string // the field that the problem is about, see wrongField
	Action  string // address that receives the form
	Button  string
	Danger  bool
	Cancel  string
	// Ask is true when the password and a code must be given again.
	Ask bool
	// Demo and DemoCode are what to type in the demonstration.
	Demo     [3]string
	DemoCode string

	User         string
	NewUser      bool
	Email        string
	RoleFixed    string
	Roles, Boxes []choice
	All          bool // a group sees every source
	Members      string
	Delete       string
	Seen         string // what the form was made from, see auth.User.Seen

	Key                    string // of an access link
	NeedPassword, NeedCode bool
	Side                   int
	Path                   string
	Secret, Sealed         string
	Rule                   string
	Mailing                bool // the e-mail address is of use

	Upload bool   // the form holds a file
	Names  string // that a certificate must be valid for
	Pasted string // a certificate, as text
	Signed string // what an authority would answer, in the demonstration
}

func (p formPage) title() string { return p.Heading }
func (p formPage) failed() bool  { return p.Problem != "" }

func (s *Server) form(w http.ResponseWriter, r *http.Request, p formPage) {
	if v := viewer(r); v != nil && p.Key == "" {
		p.Ask = !v.Confirmed
		p.Demo = s.demoAccount(v.Name)
	}
	p.Action = cmp.Or(p.Action, r.URL.Path)
	p.Mailing = s.mailing()
	status := http.StatusOK
	if p.Problem != "" {
		status = http.StatusUnprocessableEntity
	}
	s.render(w, r, status, "form", "", p)
}

func (s *Server) demoAccount(name string) [3]string {
	if s.Demo != nil {
		for _, one := range s.Demo.Accounts() {
			if one[0] == name {
				return one
			}
		}
	}
	return [3]string{}
}

// confirm asks for the password and a code again, unless it was just done. When
// the form cannot go on, it says why.
func (s *Server) confirm(w http.ResponseWriter, r *http.Request, p *formPage) bool {
	v := viewer(r)
	if v.Confirmed {
		return true
	}
	if _ = r.PostFormValue("current-password"); !r.PostForm.Has("current-password") {
		// The page did not ask for them: the last confirmation was still valid
		// when it was made. Nothing was tried, so that nothing is counted.
		p.Problem = s.locale(r).T("confirm.again")
		return false
	}
	token, why := s.Auth.Confirm(who(r).token, r.PostFormValue("current-password"), r.PostFormValue("current-code"), address(r))
	if why != auth.Accepted {
		slog.Warn("confirmation refused", "user", v.Name, "address", address(r), "reason", string(why))
		if why == auth.Wrong {
			p.Problem, p.Wrong = s.locale(r).T("confirm.wrong"), current
		} else {
			p.Problem = s.locale(r).T("login." + string(why))
		}
		return false
	}
	s.setToken(w, token)
	who(r).token, v.Confirmed = token, true // for the rest of this request
	return true
}

// submit runs a change once the person is confirmed. When it is refused, the
// form says why.
func (s *Server) submit(w http.ResponseWriter, r *http.Request, p *formPage, change func() error) {
	if !s.confirm(w, r, p) {
		return
	}
	if err := change(); err != nil {
		p.Problem, p.Wrong = s.locale(r).refusal(err), wrongField(err)
	}
}

func (s *Server) editUser(w http.ResponseWriter, r *http.Request) {
	all, err := s.Auth.Accounts()
	if err != nil {
		s.failed(w, r, err)
		return
	}
	l := s.locale(r)
	name := r.PathValue("name")
	u := &auth.User{Role: auth.RoleUser}
	p := formPage{Name: "user", NewUser: name == "", Heading: l.T("users.new"), Text: l.T("users.new.text"), Button: l.T("users.create"), Cancel: "/admin/users"}
	if name != "" {
		if u = all.User(name); u == nil {
			s.message(w, r, http.StatusNotFound, "notfound")
			return
		}
		p.Heading, p.Text, p.Button, p.Cancel = l.T("edit.title", "name", name), "", l.T("save"), "/admin/users/"+url.PathEscape(name)
		switch {
		case u.BuiltIn:
			p.RoleFixed = l.T("refused.built-in")
		case name == viewer(r).Name:
			p.RoleFixed = l.T("refused.yourself")
		}
	}
	chosenRole, groups, email := u.Role, u.Groups, u.Email
	p.User, p.Seen = u.Name, u.Seen()
	if r.Method == http.MethodPost {
		p.User = cmp.Or(name, strings.ToLower(strings.TrimSpace(r.PostFormValue("name"))))
		email = strings.TrimSpace(r.PostFormValue("email"))
		groups = r.PostForm["group"]
		p.Seen = r.PostFormValue("seen")
		if p.RoleFixed == "" {
			chosenRole = auth.RoleUser
			if r.PostFormValue("role") == string(auth.RoleAdmin) {
				chosenRole = auth.RoleAdmin
			}
		}
		var link string
		changed := false
		s.submit(w, r, &p, func() (err error) {
			if name == "" {
				link, err = s.Auth.Create(viewer(r).Name, p.User, chosenRole, groups, email)
				return err
			}
			err = s.Auth.Update(viewer(r).Name, name, chosenRole, groups, email, p.Seen)
			changed = errors.Is(err, auth.Changed)
			return err
		})
		if p.Problem == "" {
			if name == "" {
				record(r, "create", p.User)
				s.showLink(w, r, p.User, link)
				return
			}
			record(r, "edit", name)
			if email != u.Email {
				s.notify(r, "edited-email", name, u.Email)
			}
			http.Redirect(w, r, p.Cancel+"?done=saved", http.StatusSeeOther)
			return
		}
		if changed {
			// The form shows the account as it is now, to be changed again.
			if all, err = s.Auth.Accounts(); err != nil {
				s.failed(w, r, err)
				return
			}
			if u = all.User(name); u == nil {
				s.message(w, r, http.StatusNotFound, "notfound")
				return
			}
			chosenRole, groups, email, p.Seen = u.Role, u.Groups, u.Email, u.Seen()
		}
	}
	p.Email = email
	for _, one := range []auth.Role{auth.RoleUser, auth.RoleAdmin} {
		p.Roles = append(p.Roles, choice{string(one), l.T("role." + string(one) + ".text"), one == chosenRole})
	}
	for i := range all.Groups {
		g := &all.Groups[i]
		p.Boxes = append(p.Boxes, choice{g.ID, l.groupName(g) + " (" + cmp.Or(s.sourceNames(l, g.Sources), l.T("sources.none")) + ")", slices.Contains(groups, g.ID)})
	}
	s.form(w, r, p)
}

func (s *Server) userAction(w http.ResponseWriter, r *http.Request) {
	all, err := s.Auth.Accounts()
	if err != nil {
		s.failed(w, r, err)
		return
	}
	action, name := r.PathValue("action"), r.PathValue("name")
	u := all.User(name)
	if u == nil || !slices.Contains([]string{"block", "unblock", "reset", "delete"}, action) {
		s.message(w, r, http.StatusNotFound, "notfound")
		return
	}
	l := s.locale(r)
	back := "/admin/users/" + url.PathEscape(name)
	p := formPage{Name: action, User: name, Heading: l.T(action+".title", "name", name), Text: l.T(action + ".text"), Button: l.T(action),
		Danger: action != "unblock", Cancel: back}
	if action == "reset" {
		// What the person has not chosen yet is missing in any case.
		what := cmp.Or(r.PostFormValue("what"), "password")
		choices := []string{"password", "code", "both"}
		if !u.Ready() {
			p.Text, p.Button = l.T("reset.again"), l.T("link.new")
			// The person may lack the other one too: the wrong one was reset.
			switch {
			case u.TOTP != "":
				choices = []string{"password", "both"}
			case u.Password != "":
				choices = []string{"code", "both"}
			default:
				choices = nil
			}
			if choices != nil && !slices.Contains(choices, what) {
				what = choices[0]
			}
		}
		for _, one := range choices {
			p.Roles = append(p.Roles, choice{one, l.T("reset." + one), one == what})
		}
	}
	if r.Method == http.MethodPost {
		var link string
		s.submit(w, r, &p, func() (err error) {
			me := viewer(r).Name
			switch action {
			case "block", "unblock":
				return s.Auth.Block(me, name, action == "block")
			case "delete":
				return s.Auth.Remove(me, name)
			}
			what := r.PostFormValue("what")
			link, err = s.Auth.Reset(me, name, what == "password" || what == "both", what == "code" || what == "both")
			return err
		})
		if p.Problem == "" {
			record(r, action, name)
			switch action {
			case "reset":
				s.notify(r, "reset", name, u.Email)
				s.showLink(w, r, name, link)
			case "delete":
				http.Redirect(w, r, "/admin/users?done=delete", http.StatusSeeOther)
			default:
				http.Redirect(w, r, back+"?done="+action, http.StatusSeeOther)
			}
			return
		}
	}
	s.form(w, r, p)
}

func (s *Server) editGroup(w http.ResponseWriter, r *http.Request) {
	all, err := s.Auth.Accounts()
	if err != nil {
		s.failed(w, r, err)
		return
	}
	l := s.locale(r)
	id := r.PathValue("group")
	g := auth.Group{}
	p := formPage{Name: "group", Heading: l.T("groups.new"), Button: l.T("groups.create"), Cancel: "/admin/groups"}
	if id != "" {
		old := all.Group(id)
		if old == nil {
			s.message(w, r, http.StatusNotFound, "notfound")
			return
		}
		g = *old
		g.Name, p.Seen = l.groupName(old), old.Seen()
		p.Heading, p.Button, p.Delete = l.T("edit.title", "name", g.Name), l.T("save"), "/admin/groups/"+id+"/delete"
		p.Members = cmp.Or(strings.Join(members(all, id), ", "), l.T("none"))
	}
	if r.Method == http.MethodPost {
		g = auth.Group{ID: id, Name: strings.Join(strings.Fields(r.PostFormValue("name")), " "), Sources: nil}
		if r.PostFormValue("all") != "" {
			g.Sources = []string{auth.Everything}
		}
		for _, one := range s.sourceChoices(l, all, g.Sources) {
			if slices.Contains(r.PostForm["source"], one.Value) {
				g.Sources = append(g.Sources, one.Value)
			}
		}
		p.Seen = r.PostFormValue("seen")
		changed := false
		s.submit(w, r, &p, func() error {
			_, err := s.Auth.SaveGroup(viewer(r).Name, g, p.Seen)
			changed = errors.Is(err, auth.Changed)
			return err
		})
		if p.Problem == "" {
			record(r, "save group", g.Name)
			http.Redirect(w, r, "/admin/groups?done=saved", http.StatusSeeOther)
			return
		}
		if changed {
			if all, err = s.Auth.Accounts(); err != nil {
				s.failed(w, r, err)
				return
			}
			now := all.Group(id)
			if now == nil {
				s.message(w, r, http.StatusNotFound, "notfound")
				return
			}
			g = *now
			g.Name, p.Seen = l.groupName(now), now.Seen()
		}
	}
	p.User, p.All = g.Name, slices.Contains(g.Sources, auth.Everything)
	p.Boxes = s.sourceChoices(l, all, g.Sources)
	s.form(w, r, p)
}

// sourceChoices also lists the sources that groups name but that the
// configuration does not hold, so that saving does not drop them silently.
func (s *Server) sourceChoices(l locale, all *auth.Accounts, chosen []string) []choice {
	var out []choice
	known := map[string]bool{auth.Everything: true}
	for _, st := range s.Collector.States() {
		known[st.ID] = true
		out = append(out, choice{st.ID, st.Name, slices.Contains(chosen, st.ID)})
	}
	for _, g := range all.Groups {
		for _, id := range g.Sources {
			if !known[id] {
				known[id] = true
				out = append(out, choice{id, l.T("sources.gone", "id", id), slices.Contains(chosen, id)})
			}
		}
	}
	return out
}

func (s *Server) deleteGroup(w http.ResponseWriter, r *http.Request) {
	all, err := s.Auth.Accounts()
	if err != nil {
		s.failed(w, r, err)
		return
	}
	id := r.PathValue("group")
	g := all.Group(id)
	if g == nil {
		s.message(w, r, http.StatusNotFound, "notfound")
		return
	}
	l := s.locale(r)
	name := l.groupName(g)
	p := formPage{Name: "delete-group", Heading: l.T("delete.title", "name", name), Text: l.T("groups.delete.text.none"),
		Button: l.T("delete"), Danger: true, Cancel: "/admin/groups/" + id}
	if n := len(members(all, id)); n > 0 {
		p.Text = l.T("groups.delete.text", "n", n)
	}
	if r.Method == http.MethodPost {
		s.submit(w, r, &p, func() error { return s.Auth.RemoveGroup(viewer(r).Name, id) })
		if p.Problem == "" {
			record(r, "delete group", name)
			http.Redirect(w, r, "/admin/groups?done=delete-group", http.StatusSeeOther)
			return
		}
	}
	s.form(w, r, p)
}

func (s *Server) endSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("session")
	list := s.Auth.Sessions()
	i := slices.IndexFunc(list, func(one auth.SessionInfo) bool { return one.ID == id })
	if i < 0 || id == viewer(r).Session {
		s.message(w, r, http.StatusNotFound, "session-gone")
		return
	}
	l := s.locale(r)
	p := formPage{Name: "end", Heading: l.T("sessions.end.title", "name", list[i].User), Button: l.T("sessions.end"), Danger: true, Cancel: "/admin/sessions",
		Text: l.T("sessions.end.text", "address", list[i].Address, "at", l.dateTime(list[i].Created))}
	if r.Method == http.MethodPost {
		if s.confirm(w, r, &p) {
			if user, ok := s.Auth.End(id); ok {
				record(r, "end session", user)
			}
			http.Redirect(w, r, "/admin/sessions?done=end", http.StatusSeeOther)
			return
		}
	}
	s.form(w, r, p)
}

// --- access links -----------------------------------------------------------------

type linkPage struct {
	Heading, User, Link, Until string
}

func (p linkPage) title() string { return p.Heading }
func (p linkPage) failed() bool  { return false }

// showLink displays a link once: only its hash is kept.
func (s *Server) showLink(w http.ResponseWriter, r *http.Request, user, token string) {
	l := s.locale(r)
	// The address is the one that the administrator is using now. It goes to
	// their own page only.
	u := url.URL{Scheme: "https", Host: r.Host, Path: "/access", RawQuery: url.Values{"key": {token}}.Encode()}
	if s.Insecure {
		u.Scheme = "http"
	}
	s.render(w, r, http.StatusOK, "link", "", linkPage{l.T("link.title", "name", user), user, u.String(), l.dateTime(l.now.Add(auth.LinkLife))})
}

// access shows what the person must choose. Opening the page uses nothing up:
// some programs open links before people do.
func (s *Server) access(w http.ResponseWriter, r *http.Request) {
	s.showAccess(w, r, r.URL.Query().Get("key"), "", "", "")
}

// badLink does not blame the link when the accounts cannot be read.
func (s *Server) badLink(w http.ResponseWriter, r *http.Request, err error) {
	if !errors.Is(err, auth.BadLink) {
		s.failed(w, r, err)
		return
	}
	s.message(w, r, http.StatusNotFound, "bad-link")
}

func (s *Server) showAccess(w http.ResponseWriter, r *http.Request, key, sealed, problem, wrong string) {
	u, err := s.Auth.Linked(key)
	if err != nil {
		s.badLink(w, r, err)
		return
	}
	l := s.locale(r)
	p := formPage{Name: "access", Key: key, User: u.Name, Heading: l.T("access.title"), Text: l.T("access.text"), Action: "/access",
		Button: l.T("access.button"), NeedPassword: u.Password == "", NeedCode: u.TOTP == "", Problem: problem, Wrong: wrong}
	switch {
	case !p.NeedPassword:
		p.Text = l.T("access.text.code")
	case !p.NeedCode:
		p.Text = l.T("access.text.password")
	}
	p.Rule = l.T("password.rule", "min", u.Minimum())
	s.enrol(&p, u.Link.Hash, sealed)
	s.form(w, r, p)
}

// enrol draws the secret of a new second factor. A form that comes back keeps
// the same one, so that the person does not scan it twice.
func (s *Server) enrol(p *formPage, purpose, sealed string) {
	if !p.NeedCode {
		p.Demo = s.demoAccount(p.User)
		return
	}
	secret, ok := s.Auth.Enrolled(sealed, purpose)
	if !ok {
		secret, sealed = s.Auth.Enrol(purpose)
	}
	p.Sealed = sealed
	if s.Demo != nil {
		p.DemoCode, _ = auth.Code(secret, time.Now())
	}
	for i := 0; i < len(secret); i += 4 {
		p.Secret += secret[i:min(i+4, len(secret))] + " "
	}
	p.Secret = strings.TrimSpace(p.Secret)
	var err error
	if p.Side, p.Path, err = qr.Path(auth.SecretURL(p.User, secret)); err != nil {
		slog.Error("no QR code", "error", err) // the key is still shown
	}
}

func (s *Server) useAccess(w http.ResponseWriter, r *http.Request) {
	l := s.locale(r)
	key, sealed := r.PostFormValue("key"), r.PostFormValue("sealed")
	u, err := s.Auth.Linked(key)
	if err != nil {
		s.badLink(w, r, err)
		return
	}
	password := r.PostFormValue("new-password")
	if u.Password != "" {
		password = r.PostFormValue("current-password")
	} else if password != r.PostFormValue("again") {
		s.showAccess(w, r, key, sealed, l.T("refused.differ"), "again")
		return
	}
	var secret string
	if u.TOTP == "" {
		var ok bool
		if secret, ok = s.Auth.Enrolled(sealed, u.Link.Hash); !ok {
			s.showAccess(w, r, key, "", l.T("refused.restarted"), "")
			return
		}
	}
	name, why, err := s.Auth.UseLink(key, password, secret, r.PostFormValue("code"), address(r))
	switch {
	case errors.Is(err, auth.BadLink):
		s.message(w, r, http.StatusNotFound, "bad-link")
	case err != nil:
		s.showAccess(w, r, key, sealed, l.refusal(err), wrongField(err))
	case why == auth.Wrong && u.Password == "" && u.TOTP == "":
		s.showAccess(w, r, key, sealed, l.T("refused.code"), "code")
	case why == auth.Wrong:
		slog.Warn("access link refused", "user", name, "address", address(r))
		s.showAccess(w, r, key, sealed, l.T("confirm.wrong"), current)
	case why != auth.Accepted:
		s.showAccess(w, r, key, sealed, l.T("login."+string(why)), "")
	default:
		slog.Info("access link used", "user", name, "address", address(r))
		switch {
		case u.Password != "":
			s.notify(r, "changed-code", name, u.Email)
		case u.TOTP != "":
			s.notify(r, "changed-password", name, u.Email)
		}
		http.Redirect(w, r, "/login?ready", http.StatusSeeOther)
	}
}

// --- own account ---------------------------------------------------------------------

// ownData gives a person what Faraman keeps about them, in a file that another
// program can read (articles 15 and 20 of the GDPR).
func (s *Server) ownData(w http.ResponseWriter, r *http.Request) {
	all, err := s.Auth.Accounts()
	if err != nil {
		s.failed(w, r, err)
		return
	}
	type session struct {
		Address string    `json:"address"`
		Opened  time.Time `json:"opened"`
		Last    time.Time `json:"last_activity"`
		Until   time.Time `json:"ends_without_activity"`
		Current bool      `json:"current"`
	}
	l, v := s.locale(r), viewer(r)
	u := all.User(v.Name)
	if u == nil {
		s.message(w, r, http.StatusNotFound, "notfound")
		return
	}
	data := struct {
		Made     time.Time `json:"made"`
		Name     string    `json:"name"`
		Role     auth.Role `json:"role"`
		BuiltIn  bool      `json:"built_in"`
		Email    string    `json:"email"`
		Groups   []string  `json:"groups"`
		Sources  string    `json:"visible_sources"`
		Blocked  bool      `json:"blocked"`
		Sessions []session `json:"open_sessions"`
		Notes    []string  `json:"notes"`
	}{Made: l.now.UTC().Truncate(time.Second), Name: u.Name, Role: u.Role, BuiltIn: u.BuiltIn, Email: u.Email, Groups: []string{},
		Sources: s.sourceNames(l, all.Sources(u)), Blocked: u.Blocked, Sessions: []session{},
		Notes: []string{l.T("own.data.secrets"), l.T("own.data.log")}}
	for _, id := range u.Groups {
		if g := all.Group(id); g != nil {
			data.Groups = append(data.Groups, l.groupName(g))
		}
	}
	for _, one := range s.Auth.Sessions() {
		if one.User == u.Name {
			data.Sessions = append(data.Sessions, session{one.Address, one.Created.UTC().Truncate(time.Second),
				one.Last.UTC().Truncate(time.Second), one.Until.UTC().Truncate(time.Second), one.ID == v.Session})
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="faraman-account-`+u.Name+`.json"`)
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	if err := e.Encode(data); err != nil {
		slog.Debug("account data not sent", "error", err)
	}
}

func (s *Server) ownEmail(w http.ResponseWriter, r *http.Request) {
	l := s.locale(r)
	p := formPage{Name: "own-email", User: viewer(r).Name, Email: viewer(r).Email, Heading: l.T("own.email"), Button: l.T("save"), Cancel: "/account"}
	if r.Method == http.MethodPost {
		p.Email = strings.TrimSpace(r.PostFormValue("email"))
		if s.submit(w, r, &p, func() error { return s.Auth.SetOwnEmail(who(r).token, p.Email) }); p.Problem == "" {
			record(r, "own email", viewer(r).Name)
			if p.Email != viewer(r).Email {
				s.notify(r, "changed-email", viewer(r).Name, viewer(r).Email)
			}
			http.Redirect(w, r, "/account?done=email", http.StatusSeeOther)
			return
		}
	}
	s.form(w, r, p)
}

func (s *Server) ownPassword(w http.ResponseWriter, r *http.Request) {
	l := s.locale(r)
	least := auth.MinPassword
	if viewer(r).Admin {
		least = auth.MinAdminPassword
	}
	p := formPage{Name: "own-password", User: viewer(r).Name, Rule: l.T("password.rule", "min", least), Heading: l.T("own.password"), Text: l.T("own.password.text"), Button: l.T("save"),
		NeedPassword: true, Cancel: "/account"}
	if r.Method == http.MethodPost {
		s.changeOwn(w, r, &p, "password", func() (string, error) {
			return s.Auth.SetOwn(who(r).token, r.PostFormValue("new-password"), "", "")
		})
		if p.Problem == "" {
			return
		}
	}
	s.form(w, r, p)
}

func (s *Server) ownCode(w http.ResponseWriter, r *http.Request) {
	l := s.locale(r)
	p := formPage{Name: "own-code", User: viewer(r).Name, Heading: l.T("own.code"), Text: l.T("own.code.text"), Button: l.T("save"),
		NeedCode: true, Cancel: "/account"}
	purpose := "own " + viewer(r).Session
	sealed := r.PostFormValue("sealed")
	if r.Method == http.MethodPost {
		secret, ok := s.Auth.Enrolled(sealed, purpose)
		if !ok {
			p.Problem = l.T("refused.restarted")
		} else {
			s.changeOwn(w, r, &p, "code", func() (string, error) {
				return s.Auth.SetOwn(who(r).token, "", secret, r.PostFormValue("code"))
			})
		}
		if p.Problem == "" {
			return
		}
	}
	s.enrol(&p, purpose, sealed)
	s.form(w, r, p)
}

func (s *Server) changeOwn(w http.ResponseWriter, r *http.Request, p *formPage, what string, change func() (string, error)) {
	if what == "password" {
		switch {
		case r.PostFormValue("new-password") == "":
			p.Problem, p.Wrong = s.locale(r).refusal(auth.TooShort), "new-password"
			return
		case r.PostFormValue("new-password") != r.PostFormValue("again"):
			p.Problem, p.Wrong = s.locale(r).T("refused.differ"), "again"
			return
		}
	}
	var token string
	s.submit(w, r, p, func() (err error) {
		token, err = change()
		return err
	})
	if p.Problem == "" {
		s.setToken(w, token)
		record(r, "own "+what, viewer(r).Name)
		s.notify(r, "changed-"+what, viewer(r).Name, viewer(r).Email)
		http.Redirect(w, r, "/account?done="+what, http.StatusSeeOther)
	}
}
