package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"
)

// LinkLife is how long an access link can be used.
const LinkLife = 24 * time.Hour

// RecoveryLife is shorter: the person is waiting for the message.
const RecoveryLife = time.Hour

// Refusal says why a change of accounts is refused. The interface translates it.
type Refusal string

const (
	BadName     Refusal = "name"
	NameTaken   Refusal = "taken"
	BadEmail    Refusal = "email"
	BadGroup    Refusal = "group"
	GroupTaken  Refusal = "group-taken"
	UnknownName Refusal = "unknown"
	Yourself    Refusal = "yourself"
	NotAllowed  Refusal = "not-allowed"
	KeepBuiltIn Refusal = "built-in"
	NothingSet  Refusal = "nothing"
	CannotWrite Refusal = "cannot-write"
	// Changed means that someone changed it since the form was opened.
	Changed Refusal = "changed"
	// BadLink covers a link that is wrong, used, replaced or too old.
	BadLink Refusal = "link"
)

func (r Refusal) Error() string { return "refused: " + string(r) }

// Accounts returns the accounts as they are now.
func (a *Auth) Accounts() (*Accounts, error) { return a.users.Read() }

// Obstacle tells whether accounts can be changed here.
func (a *Auth) Obstacle() Obstacle { return a.users.Obstacle() }

// manage applies a change asked by an administrator. The rights are checked
// again on the file itself: they may have been taken away in the meantime.
func (a *Auth) manage(actor string, change func(*Accounts) error) error {
	if a.users.Obstacle() != Changeable {
		return CannotWrite
	}
	return a.users.Change(func(all *Accounts) error {
		if u := all.User(actor); u == nil || u.Role != RoleAdmin || all.IsBlocked(u) || !u.Ready() {
			return NotAllowed
		}
		return change(all)
	})
}

func newLink(now time.Time, life time.Duration) (token string, link *Link) {
	token = rand.Text()
	return token, &Link{Hash: linkHash(token), Until: now.Add(life).UTC().Truncate(time.Second)}
}

func linkHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// keepKnown drops the groups that do not exist.
func keepKnown(all *Accounts, groups []string) []string {
	var out []string
	for _, g := range all.Groups {
		if slices.Contains(groups, g.ID) {
			out = append(out, g.ID)
		}
	}
	return out
}

// Create adds an account and returns the link that activates it. Whoever
// creates it never knows its password nor its second factor.
func (a *Auth) Create(actor, name string, role Role, groups []string, email string) (token string, err error) {
	if CheckName(name) != nil {
		return "", BadName
	}
	if !CheckEmail(email) {
		return "", BadEmail
	}
	token, link := newLink(a.now(), LinkLife)
	return token, a.manage(actor, func(all *Accounts) error {
		if all.User(name) != nil {
			return NameTaken
		}
		all.Users = append(all.Users, User{Name: name, Role: role, Groups: keepKnown(all, groups), Email: email, Link: link})
		return nil
	})
}

// Update changes the rights and the address of an account. seen is what
// User.Seen gave when the person read them.
func (a *Auth) Update(actor, name string, role Role, groups []string, email, seen string) error {
	if !CheckEmail(email) {
		return BadEmail
	}
	return a.manage(actor, func(all *Accounts) error {
		u := all.User(name)
		switch {
		case u == nil:
			return UnknownName
		case seen != u.Seen():
			return Changed
		case role != u.Role && u.BuiltIn:
			return KeepBuiltIn
		case role != u.Role && name == actor:
			return Yourself
		}
		if u.Email != email {
			u.Recovery = nil // sent to the previous address
		}
		u.Role, u.Groups, u.Email = role, keepKnown(all, groups), email
		return nil
	})
}

// other finds an account that is not the one of the person who asks. An
// administrator can thus never leave Faraman without any.
func other(all *Accounts, actor, name string) (*User, error) {
	u := all.User(name)
	if u == nil {
		return nil, UnknownName
	}
	if name == actor {
		return nil, Yourself
	}
	return u, nil
}

// Block keeps an account out, or lets it in again.
func (a *Auth) Block(actor, name string, blocked bool) error {
	return a.manage(actor, func(all *Accounts) error {
		u, err := other(all, actor, name)
		if err == nil {
			u.Blocked = blocked
		}
		return err
	})
}

// Remove deletes an account and all that concerns it.
func (a *Auth) Remove(actor, name string) error {
	defer a.forget()
	return a.manage(actor, func(all *Accounts) error {
		u, err := other(all, actor, name)
		if err != nil {
			return err
		}
		if u.BuiltIn {
			return KeepBuiltIn
		}
		all.Users = slices.DeleteFunc(all.Users, func(u User) bool { return u.Name == name })
		return nil
	})
}

// Reset forgets the password, the second factor, or both. They stop working at
// once. The link that is returned lets the person choose new ones.
func (a *Auth) Reset(actor, name string, password, totp bool) (token string, err error) {
	token, link := newLink(a.now(), LinkLife)
	return token, a.manage(actor, func(all *Accounts) error {
		u, err := other(all, actor, name)
		if err != nil {
			return err
		}
		if password {
			u.Password = ""
		}
		if totp {
			u.TOTP = ""
		}
		if u.Ready() {
			return NothingSet
		}
		u.Link, u.Recovery = link, nil
		return nil
	})
}

// SaveGroup creates a group when it has no ID, or changes it. seen is what
// Group.Seen gave when the person read it.
func (a *Auth) SaveGroup(actor string, g Group, seen string) (id string, err error) {
	if !CheckGroupName(g.Name) {
		return "", BadGroup
	}
	g.Sources = slices.Compact(slices.Sorted(slices.Values(g.Sources)))
	if slices.Contains(g.Sources, Everything) {
		g.Sources = []string{Everything}
	}
	err = a.manage(actor, func(all *Accounts) error {
		if g.ID != "" {
			switch old := all.Group(g.ID); {
			case old == nil:
				return UnknownName
			case seen != old.Seen():
				return Changed
			}
		}
		for _, o := range all.Groups {
			if o.ID != g.ID && strings.EqualFold(o.Name, g.Name) {
				return GroupTaken
			}
		}
		if g.ID == "" {
			g.ID = strings.ToLower(rand.Text()[:12])
			all.Groups = append(all.Groups, g)
			return nil
		}
		*all.Group(g.ID) = g
		return nil
	})
	return g.ID, err
}

// RemoveGroup deletes a group. Its members lose the sources it gave.
func (a *Auth) RemoveGroup(actor, id string) error {
	return a.manage(actor, func(all *Accounts) error {
		if all.Group(id) == nil {
			return UnknownName
		}
		all.Groups = slices.DeleteFunc(all.Groups, func(g Group) bool { return g.ID == id })
		for i := range all.Users {
			all.Users[i].Groups = slices.DeleteFunc(all.Users[i].Groups, func(g string) bool { return g == id })
		}
		return nil
	})
}

// --- what a person does with their own account -------------------------------

// Linked returns the account that a link gives access to.
func (a *Auth) Linked(token string) (*User, error) {
	all, err := a.users.Read()
	if err != nil {
		return nil, err
	}
	return linked(all, token, a.now())
}

// linked returns the account without what the link replaces.
func linked(all *Accounts, token string, now time.Time) (*User, error) {
	hash := linkHash(token)
	for _, u := range all.Users { // a copy, so that nothing changes by reading
		switch {
		case all.IsBlocked(&u):
		case u.Link != nil && u.Link.Hash == hash && now.Before(u.Link.Until) && !u.Ready():
			return &u, nil
		case u.Recovery != nil && u.Recovery.Hash == hash && now.Before(u.Recovery.Until) && u.Ready():
			if u.Link = &u.Recovery.Link; u.Recovery.Lost == LostPassword {
				u.Password = ""
			} else {
				u.TOTP = ""
			}
			return &u, nil
		}
	}
	return nil, BadLink
}

// Recover prepares a link for a person who lost their password or their second
// factor, and says where to send it. It tells whether there is one to send:
// whoever asked must not learn it.
func (a *Auth) Recover(name string, lost Lost) (token, email string, ok bool, err error) {
	if a.users.Obstacle() != Changeable {
		return "", "", false, CannotWrite
	}
	able := func(all *Accounts) *User {
		if u := all.User(name); u != nil && u.Ready() && u.Email != "" && !all.IsBlocked(u) {
			return u
		}
		return nil
	}
	all, err := a.users.Read()
	if err != nil || able(all) == nil {
		return "", "", false, err
	}
	token, link := newLink(a.now(), RecoveryLife)
	err = a.users.Change(func(all *Accounts) error {
		u := able(all)
		if u == nil {
			return UnknownName
		}
		email, u.Recovery = u.Email, &Recovery{*link, lost}
		return nil
	})
	return token, email, err == nil, err
}

const (
	asksPerAddress = 10
	asksPerAccount = 3
)

// MayAsk counts the messages asked for, in one hour, from an address and for a
// name. It counts names that do not exist too, and so tells nothing about them.
func (a *Auth) MayAsk(name, address string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if len(a.asks) > maxTracked {
		clear(a.asks)
	}
	keys := limits(name, address, asksPerAccount, asksPerAddress)
	for k, most := range keys {
		if f := a.asks[k]; f != nil && now.Before(f.until) && f.count >= most {
			return false // nothing is written, so that refused requests take no memory
		}
	}
	for k := range keys {
		f := a.asks[k]
		if f == nil || !now.Before(f.until) {
			f = &failures{until: now.Add(time.Hour)}
			a.asks[k] = f
		}
		f.count++
	}
	return true
}

// Enrol prepares a second factor. The secret travels in the form, encrypted
// for this use only, so that nothing is kept for forms that are never sent
// and nobody who opened the page earlier knows the secret that is saved.
func (a *Auth) Enrol(purpose string) (secret, form string) {
	secret = NewSecret()
	return secret, a.forms.seal(secret, purpose)
}

// Enrolled reads back what Enrol prepared. It fails after a restart.
func (a *Auth) Enrolled(form, purpose string) (secret string, ok bool) {
	secret, err := a.forms.open(form, purpose)
	return secret, err == nil
}

// UseLink gives an account what it lacks. What it still has must be proved:
// a stolen link does not suffice to take over an account that was reset by
// half. Nothing says which part is wrong.
func (a *Auth) UseLink(token, password, secret, code, address string) (name string, f Failure, err error) {
	u, err := a.Linked(token)
	if err != nil {
		return "", Wrong, err
	}
	hasPassword, hasCode := u.Password != "", u.TOTP != ""
	hash := u.Password
	if !hasPassword {
		if err := u.CheckPassword(password); err != nil {
			return u.Name, Wrong, err
		}
	}
	keys := limits(u.Name, address, freeTriesPerAccount, freeTriesPerAddress)
	if a.waiting(keys) {
		return u.Name, TooMany, nil
	}
	right := true
	if hasPassword {
		h, err := parseHash(hash)
		if err != nil {
			return u.Name, Unavailable, err
		}
		var late bool
		if right, late = a.matches(h, password, keys); late {
			return u.Name, TooMany, nil
		}
	} else {
		hash = a.hash(password)
	}
	if hasCode {
		secret = u.TOTP
	}
	a.mu.Lock()
	if now := a.now(); !right || !a.useCode(u.Name, secret, code, now) {
		if hasPassword || hasCode { // nothing can be guessed in a new account
			a.fail(keys, now)
		}
		a.mu.Unlock()
		return u.Name, Wrong, nil
	}
	a.mu.Unlock()
	err = a.users.Change(func(all *Accounts) error {
		now, err := linked(all, token, a.now())
		if err != nil {
			return err // used by someone else in the meantime
		}
		if now.Password != u.Password || now.TOTP != u.TOTP {
			return BadLink
		}
		one := all.User(now.Name)
		one.Password, one.TOTP, one.Link, one.Recovery = hash, secret, nil, nil
		return nil
	})
	if err != nil {
		return u.Name, Unavailable, err
	}
	return u.Name, Accepted, nil
}

// hash computes one password at a time, like every other use of Argon2id.
func (a *Auth) hash(password string) string {
	a.hashing <- struct{}{}
	defer func() { <-a.hashing }()
	return HashPassword(password)
}

// SetOwn changes the password or the second factor of the person who has just
// confirmed their session. It ends their other sessions, and renews this one.
func (a *Auth) SetOwn(token, password, secret, code string) (renewed string, err error) {
	v, ok := a.Session(token)
	if !ok || !v.Confirmed {
		return "", NotAllowed
	}
	if a.users.Obstacle() != Changeable {
		return "", CannotWrite
	}
	hash := ""
	if password != "" {
		all, err := a.users.Read()
		if err != nil {
			return "", err
		}
		u := all.User(v.Name)
		if u == nil { // deleted since the session was read
			return "", NotAllowed
		}
		if err := u.CheckPassword(password); err != nil {
			return "", err
		}
		hash = a.hash(password)
	}
	if secret != "" && !CheckCode(secret, code, a.now()) {
		return "", errWrongCode
	}
	// The accounts and the session change together: another tab that asks for a
	// page in between would find its session no longer valid, and end it.
	a.mu.Lock()
	defer a.mu.Unlock()
	key := sha256.Sum256([]byte(token))
	s := a.sessions[key]
	if s == nil {
		return "", NotAllowed
	}
	var mark [32]byte
	err = a.users.Change(func(all *Accounts) error {
		u := all.User(v.Name)
		if u == nil || all.IsBlocked(u) {
			return NotAllowed
		}
		if hash != "" {
			u.Password = hash
		}
		if secret != "" {
			u.TOTP = secret
		}
		u.Recovery = nil
		mark = u.mark()
		return nil
	})
	if err != nil {
		return "", err
	}
	if secret != "" {
		a.lastCode[v.Name] = max(a.lastCode[v.Name], verifyCode(secret, code, a.now()))
	}
	delete(a.sessions, key)
	s.mark = mark
	return a.open(s), nil
}

// SetOwnEmail changes the address of the person who has just confirmed their
// session.
func (a *Auth) SetOwnEmail(token, email string) error {
	v, ok := a.Session(token)
	switch {
	case !ok || !v.Confirmed:
		return NotAllowed
	case !CheckEmail(email):
		return BadEmail
	case a.users.Obstacle() != Changeable:
		return CannotWrite
	}
	return a.users.Change(func(all *Accounts) error {
		u := all.User(v.Name)
		if u == nil || all.IsBlocked(u) {
			return NotAllowed
		}
		u.Email, u.Recovery = email, nil
		return nil
	})
}

var errWrongCode = errors.New("wrong code")

// IsWrongCode tells whether SetOwn refused the code of the new second factor.
func IsWrongCode(err error) bool { return errors.Is(err, errWrongCode) }

// --- command line -------------------------------------------------------------

// Install creates the built-in administrator, or gives it a new password and a
// new second factor and lets it in again. It is the way back when nobody can
// sign in, so it needs access to the files of the machine.
func (u *Users) Install(name, password, secret string) error {
	return u.Change(func(all *Accounts) error {
		admin := all.BuiltIn()
		if admin == nil {
			if all.User(name) != nil {
				return errors.New("this name is already used by an ordinary account: choose another one with -name")
			}
			all.Users = append(all.Users, User{Name: name, Role: RoleAdmin, BuiltIn: true})
			admin = &all.Users[len(all.Users)-1]
		}
		admin.Password, admin.TOTP, admin.Blocked, admin.Link, admin.Recovery = password, secret, false, nil, nil
		return nil
	})
}

// Set gives an account a password and a second factor. A new account sees the
// sources of its groups; an existing one keeps its rights.
func (u *Users) Set(name, password, secret string, groups []string) error {
	return u.Change(func(all *Accounts) error {
		one := all.User(name)
		if one == nil {
			all.Users = append(all.Users, User{Name: name, Role: RoleUser})
			one = &all.Users[len(all.Users)-1]
		}
		for _, id := range groups {
			if all.Group(id) == nil {
				if id != EveryoneGroup {
					return errors.New("there is no group " + id)
				}
				all.Groups = append(all.Groups, Group{ID: EveryoneGroup, Sources: []string{Everything}})
			}
			if !slices.Contains(one.Groups, id) {
				one.Groups = append(one.Groups, id)
			}
		}
		one.Password, one.TOTP, one.Link, one.Recovery = password, secret, nil, nil
		return nil
	})
}

// Delete removes an account from the command line.
func (u *Users) Delete(name string) error {
	return u.Change(func(all *Accounts) error {
		one := all.User(name)
		if one == nil {
			return errors.New("there is no account named " + name)
		}
		if one.BuiltIn {
			return errors.New("the built-in administrator cannot be removed: block it in the interface instead")
		}
		all.Users = slices.DeleteFunc(all.Users, func(u User) bool { return u.Name == name })
		return nil
	})
}
