package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"sync"
	"time"
)

// Session lifetimes. The person chooses between the two when signing in:
// WCAG 2.2 criterion 2.2.1 asks that a time limit can be extended.
const (
	ShortSession = 2 * time.Hour
	LongSession  = 24 * time.Hour
)

type session struct {
	user    string
	mark    [32]byte
	idle    time.Duration
	last    time.Time
	created time.Time
}

// Failure explains a refused sign-in.
type Failure string

const (
	Accepted    Failure = ""
	Wrong       Failure = "wrong"
	TooMany     Failure = "too-many"
	Unavailable Failure = "unavailable"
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

	mu       sync.Mutex
	sessions map[[32]byte]*session
	failures map[string]*failures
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
	return &Auth{
		users: users, now: time.Now, dummy: dummy, hashing: make(chan struct{}, 1),
		sessions: map[[32]byte]*session{}, failures: map[string]*failures{}, lastCode: map[string]int64{},
	}
}

const (
	freeTriesPerAddress = 5
	freeTriesPerAccount = 10
	maxTracked          = 10_000
	maxSessions         = 1_000
)

// SignIn checks the three elements together and never says which is wrong.
func (a *Auth) SignIn(name, password, code, address string, long bool) (token string, f Failure) {
	keys := map[string]int{"address " + address: freeTriesPerAddress, "account " + name: freeTriesPerAccount}
	if a.blocked(keys) {
		return "", TooMany
	}
	user, known, err := a.users.find(name)
	if err != nil {
		return "", Unavailable
	}
	h := a.dummy
	if known {
		if h, err = parseHash(user.Password); err != nil {
			return "", Unavailable
		}
	}
	if len(password) > 4*MaxPassword {
		password = ""
	}
	a.hashing <- struct{}{}
	defer func() { <-a.hashing }()
	// Tries sent at the same time waited here: count them one after the other.
	if a.blocked(keys) {
		return "", TooMany
	}
	right := h.matches(password)

	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	step := verifyCode(user.TOTP, code, now)
	// A code is accepted once, even while it is still valid.
	if !known || !right || step == 0 || step <= a.lastCode[name] {
		a.fail(keys, now)
		return "", Wrong
	}
	a.lastCode[name] = step
	delete(a.failures, "address "+address)
	delete(a.failures, "account "+name)
	a.clean(now)
	if len(a.sessions) >= maxSessions {
		return "", Unavailable
	}
	token = rand.Text() + rand.Text()
	s := &session{user: name, mark: user.mark(), idle: ShortSession, last: now, created: now}
	if long {
		s.idle = LongSession
	}
	a.sessions[sha256.Sum256([]byte(token))] = s
	return token, Accepted
}

func (a *Auth) blocked(keys map[string]int) bool {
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
	if len(a.failures) > maxTracked {
		clear(a.failures)
	}
	for k, free := range keys {
		f := a.failures[k]
		if f == nil || now.Sub(f.last) > time.Hour {
			f = &failures{}
			a.failures[k] = f
		}
		f.count++
		f.last = now
		if over := f.count - free; over >= 0 {
			f.until = now.Add(min(15*time.Minute, 30*time.Second<<min(over, 6)))
		}
	}
}

func (a *Auth) clean(now time.Time) {
	for k, s := range a.sessions {
		if s.over(now) {
			delete(a.sessions, k)
		}
	}
	for k, f := range a.failures {
		if now.Sub(f.last) > time.Hour {
			delete(a.failures, k)
		}
	}
}

func (s *session) over(now time.Time) bool {
	return now.Sub(s.last) > s.idle || now.Sub(s.created) > LongSession
}

// User returns the account of a session, or an empty string.
func (a *Auth) User(token string) string {
	if token == "" {
		return ""
	}
	key := sha256.Sum256([]byte(token))
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.sessions[key]
	if s == nil {
		return ""
	}
	now := a.now()
	user, known, err := a.users.find(s.user)
	if s.over(now) || err != nil || !known || user.mark() != s.mark {
		delete(a.sessions, key)
		return ""
	}
	s.last = now
	return s.user
}

// SignOut ends a session.
func (a *Auth) SignOut(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.sessions, sha256.Sum256([]byte(token)))
}
