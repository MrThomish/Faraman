package auth

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/MrThomish/faraman/internal/limit"
)

// Session lifetimes. The person chooses between the two when signing in:
// WCAG 2.2 criterion 2.2.1 asks that a time limit can be extended.
const (
	ShortSession = 2 * time.Hour
	LongSession  = 24 * time.Hour
	// Confirmation is how long a person who has just given the password and a
	// code again can change accounts without giving them once more.
	Confirmation = 10 * time.Minute
)

type session struct {
	id        string // names the session in pages; it gives no access
	user      string
	mark      [32]byte
	address   string
	idle      time.Duration
	last      time.Time
	created   time.Time
	confirmed time.Time
}

// Failure explains a refused sign-in.
type Failure string

const (
	Accepted    Failure = ""
	Wrong       Failure = "wrong"
	TooMany     Failure = "too-many"
	Unavailable Failure = "unavailable"
	// Blocked is only told to someone who gave the right password and code.
	Blocked Failure = "blocked"
)

// Auth checks sign-ins and sessions. Everything but accounts is in memory:
// restarting the interface signs everyone out.
type Auth struct {
	users *Users
	now   func() time.Time

	// hashing lets one password be computed at a time, which bounds the
	// memory that sign-in attempts can use.
	hashing chan struct{}
	dummy   hash
	// queue counts the tries that wait for hashing, for each visitor and, under
	// the empty name, for all of them.
	queue map[string]int
	// forms protects what a form carries between two requests.
	forms *Key

	mu       sync.Mutex
	sessions map[[32]byte]*session
	failures map[string]*failures
	asks     map[string]*failures // messages asked for, see MayAsk
	lastCode map[string]int64
}

type failures struct {
	count int
	until time.Time
	last  time.Time
}

// New uses the accounts given.
func New(users *Users) *Auth {
	dummy, _ := parseHash(HashPassword(rand.Text()))
	raw := make([]byte, keyBytes)
	_, _ = rand.Read(raw)
	forms, err := makeKey(raw)
	if err != nil {
		panic(err) // the size of the key is right
	}
	return &Auth{
		users: users, now: time.Now, dummy: dummy, forms: forms, hashing: make(chan struct{}, 1),
		queue: map[string]int{}, sessions: map[[32]byte]*session{}, failures: map[string]*failures{}, asks: map[string]*failures{}, lastCode: map[string]int64{},
	}
}

const (
	freeTriesPerAddress = 5
	freeTriesPerAccount = 10
	maxTracked          = 10_000
	maxSessions         = 10_000
	// maxQueue is about two seconds of work, and maxQueueEach leaves room for
	// others when someone sends all their tries at once.
	maxQueue     = 60
	maxQueueEach = 10
)

// limits names what is counted, with how many tries each one has. The name is
// what someone typed: it is cut, because only names that no account can have
// are longer.
func limits(name, address string, perAccount, perAddress int) map[string]int {
	return map[string]int{"account " + name[:min(len(name), 40)]: perAccount, "address " + limit.Network(address): perAddress}
}

// count returns what is counted under a name. When there are too many names,
// the one with the fewest tries goes, then the oldest: those who fail again and
// again are not forgotten because of others who tried once.
func count(all map[string]*failures, name string) *failures {
	if f := all[name]; f != nil {
		return f
	}
	if len(all) >= maxTracked {
		var least string
		for k, f := range all {
			if l := all[least]; l == nil || f.count < l.count || f.count == l.count && f.last.Before(l.last) {
				least = k
			}
		}
		delete(all, least)
	}
	f := &failures{}
	all[name] = f
	return f
}

// verify checks a password and a code together, and never says which is wrong.
// When it accepts them, a.mu is held and the caller must release it.
func (a *Auth) verify(name, password, code, address string) (*Accounts, *User, Failure) {
	keys := limits(name, address, freeTriesPerAccount, freeTriesPerAddress)
	if a.waiting(keys) {
		return nil, nil, TooMany
	}
	all, err := a.users.Read()
	if err != nil {
		slog.Error("accounts cannot be read", "error", err)
		return nil, nil, Unavailable
	}
	user := all.User(name)
	known := user != nil && user.Ready()
	h := a.dummy
	if known {
		if h, err = parseHash(user.Password); err != nil {
			slog.Error("accounts cannot be read", "error", err)
			return nil, nil, Unavailable
		}
	}
	right, late := a.matches(h, password, keys)
	if late {
		return nil, nil, TooMany
	}
	a.mu.Lock()
	now := a.now()
	// A code is accepted once, even while it is still valid.
	if !known || !right || !a.useCode(name, user.TOTP, code, now) {
		a.fail(keys, now)
		a.mu.Unlock()
		return nil, nil, Wrong
	}
	for k := range keys {
		delete(a.failures, k)
	}
	return all, user, Accepted
}

// matches computes one password at a time. Tries sent together wait here:
// they are counted one after the other.
func (a *Auth) matches(h hash, password string, keys map[string]int) (right, late bool) {
	if len(password) > 4*MaxPassword {
		password = ""
	}
	leave := a.join(keys)
	if leave == nil {
		return false, true
	}
	defer leave()
	a.hashing <- struct{}{}
	defer func() { <-a.hashing }()
	if a.waiting(keys) {
		return false, true
	}
	return h.matches(password), false
}

// join takes a place in the queue, or returns nil when there is none left:
// nobody has to wait behind hundreds of tries sent by someone else.
func (a *Auth) join(keys map[string]int) (leave func()) {
	places := map[string]int{"": maxQueue}
	for k := range keys {
		places[k] = maxQueueEach
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, most := range places {
		if a.queue[k] >= most {
			return nil
		}
	}
	for k := range places {
		a.queue[k]++
	}
	return func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		for k := range places {
			if a.queue[k]--; a.queue[k] == 0 {
				delete(a.queue, k)
			}
		}
	}
}

// useCode accepts a code once. a.mu must be held.
func (a *Auth) useCode(name, secret, code string, now time.Time) bool {
	step := verifyCode(secret, code, now)
	if step == 0 || step <= a.lastCode[name] {
		return false
	}
	a.lastCode[name] = step
	return true
}

// SignIn opens a session.
func (a *Auth) SignIn(name, password, code, address string, long bool) (token string, f Failure) {
	all, user, f := a.verify(name, password, code, address)
	if f != Accepted {
		return "", f
	}
	defer a.mu.Unlock()
	if all.IsBlocked(user) {
		return "", Blocked
	}
	if all.Rescued(user) {
		slog.Warn("the built-in administrator is let in: no other administrator can sign in", "user", name)
	}
	now := a.now()
	a.clean(now, all)
	if len(a.sessions) >= maxSessions {
		return "", Unavailable
	}
	s := &session{id: rand.Text(), user: name, mark: user.mark(), address: address, idle: ShortSession, last: now, created: now}
	if long {
		s.idle = LongSession
	}
	return a.open(s), Accepted
}

// open gives a new token to a session. a.mu must be held.
func (a *Auth) open(s *session) string {
	token := rand.Text() + rand.Text()
	a.sessions[sha256.Sum256([]byte(token))] = s
	return token
}

// Confirm asks again for the password and a code before a change of accounts.
// The session gets a new token, so that one stolen earlier gains nothing.
func (a *Auth) Confirm(token, password, code, address string) (renewed string, f Failure) {
	v, ok := a.Session(token)
	if !ok {
		return "", Unavailable
	}
	_, _, f = a.verify(v.Name, password, code, address)
	if f != Accepted {
		return "", f
	}
	defer a.mu.Unlock()
	key := sha256.Sum256([]byte(token))
	s := a.sessions[key]
	if s == nil {
		return "", Unavailable
	}
	delete(a.sessions, key)
	s.confirmed = a.now()
	return a.open(s), Accepted
}

func (a *Auth) waiting(keys map[string]int) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k := range keys {
		if f := a.failures[k]; f != nil && a.now().Before(f.until) {
			return true
		}
	}
	return false
}

// fail makes each new try wait longer, up to a quarter of an hour. An account
// is never locked for good: that would let anyone lock its owner out.
func (a *Auth) fail(keys map[string]int, now time.Time) {
	for k, free := range keys {
		f := count(a.failures, k)
		if now.Sub(f.last) > time.Hour {
			*f = failures{}
		}
		f.count++
		f.last = now
		if over := f.count - free; over >= 0 {
			f.until = now.Add(min(15*time.Minute, 30*time.Second<<min(over, 6)))
		}
	}
}

// Start forgets in the background what is no longer needed, until ctx ends.
func (a *Auth) Start(ctx context.Context) {
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				a.forget()
			}
		}
	}()
}

func (a *Auth) forget() {
	all, err := a.users.Read()
	if err != nil {
		all = nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.clean(a.now(), all)
}

// clean drops ended sessions, old failures and what concerns accounts that no
// longer exist. a.mu must be held.
func (a *Auth) clean(now time.Time, all *Accounts) {
	if all != nil {
		for name := range a.lastCode {
			if all.User(name) == nil {
				delete(a.lastCode, name)
			}
		}
	}
	for k, s := range a.sessions {
		if s.over(now) || all != nil && !s.valid(all) {
			delete(a.sessions, k)
		}
	}
	for k, f := range a.asks {
		if now.After(f.until) {
			delete(a.asks, k)
		}
	}
	for k, f := range a.failures {
		if now.Sub(f.last) > time.Hour {
			delete(a.failures, k)
		}
	}
}

func (s *session) end() time.Time {
	if idle, latest := s.last.Add(s.idle), s.created.Add(LongSession); idle.Before(latest) {
		return idle
	}
	return s.created.Add(LongSession)
}

func (s *session) over(now time.Time) bool { return now.After(s.end()) }

// Viewer is the person behind a request, with their rights at this moment.
type Viewer struct {
	Name    string
	Admin   bool
	BuiltIn bool
	Email   string
	Groups  []string
	// Session names the current session, see SessionInfo.
	Session string
	// Confirmed is true shortly after Confirm.
	Confirmed bool

	sources []string
}

// Sees tells whether a source can be shown.
func (v *Viewer) Sees(source string) bool {
	return slices.Contains(v.sources, Everything) || slices.Contains(v.sources, source)
}

// Session returns the person who holds a token. Rights are read again each
// time, so that a change applies at once. When the accounts cannot be read,
// nobody is let in, and the session waits for them.
func (a *Auth) Session(token string) (*Viewer, bool) {
	if token == "" {
		return nil, false
	}
	key := sha256.Sum256([]byte(token))
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.sessions[key]
	if s == nil {
		return nil, false
	}
	now := a.now()
	all, err := a.users.Read()
	if err != nil && !s.over(now) {
		return nil, false
	}
	if s.over(now) || !s.valid(all) {
		delete(a.sessions, key)
		return nil, false
	}
	s.last = now
	user := all.User(s.user)
	return &Viewer{Name: s.user, Admin: user.Role == RoleAdmin, BuiltIn: user.BuiltIn, Email: user.Email,
		Groups: user.Groups, Session: s.id, Confirmed: now.Sub(s.confirmed) < Confirmation, sources: all.Sources(user)}, true
}

// valid tells whether the account still allows the session.
func (s *session) valid(all *Accounts) bool {
	user := all.User(s.user)
	return user != nil && user.mark() == s.mark && !all.IsBlocked(user)
}

// SignOut ends a session.
func (a *Auth) SignOut(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.sessions, sha256.Sum256([]byte(token)))
}

// SessionInfo describes an open session.
type SessionInfo struct {
	ID, User, Address    string
	Created, Last, Until time.Time
}

// Sessions lists the open sessions, the most recent first.
func (a *Auth) Sessions() []SessionInfo {
	all, err := a.users.Read()
	if err != nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	var out []SessionInfo
	for _, s := range a.sessions {
		if !s.over(now) && s.valid(all) {
			out = append(out, SessionInfo{s.id, s.user, s.address, s.created, s.last, s.end()})
		}
	}
	slices.SortFunc(out, func(x, y SessionInfo) int {
		return cmp.Or(y.Created.Compare(x.Created), cmp.Compare(x.ID, y.ID))
	})
	return out
}

// End closes a session named by its ID.
func (a *Auth) End(id string) (user string, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, s := range a.sessions {
		if s.id == id {
			delete(a.sessions, k)
			return s.user, true
		}
	}
	return "", false
}
