package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/mail"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/MrThomish/faraman/internal/jsonc"
)

// Role is what an account may do.
type Role string

const (
	// RoleAdmin sees every source and manages the accounts.
	RoleAdmin Role = "admin"
	// RoleUser sees the sources of its groups.
	RoleUser Role = "user"
)

// Everything stands for all the sources, also those added later.
const Everything = "*"

// EveryoneGroup is the group of the accounts that saw everything before
// groups existed. Its name is translated as long as nobody changes it.
const EveryoneGroup = "all-agents"

// User is one account.
type User struct {
	Name string `json:"name"`
	Role Role   `json:"role,omitempty"`
	// BuiltIn is the administrator created at installation. It is meant to be
	// blocked in daily use, and comes back when no other one can sign in.
	BuiltIn bool     `json:"built_in,omitempty"`
	Groups  []string `json:"groups,omitempty"`
	Email   string   `json:"email,omitempty"`
	// Password and TOTP are empty until the person has chosen them.
	Password string `json:"password,omitempty"`
	TOTP     string `json:"totp,omitempty"`
	Blocked  bool   `json:"blocked,omitempty"`
	Link     *Link  `json:"link,omitempty"`
	// Recovery is a link that the person asked for by e-mail. Until it is
	// used, nothing changes for the account.
	Recovery *Recovery `json:"recovery,omitempty"`
}

// Lost is the factor that a person does not have any more.
type Lost string

const (
	LostPassword Lost = "password"
	LostCode     Lost = "code"
)

// Recovery lets a person replace one factor by proving the other, once.
type Recovery struct {
	Link
	Lost Lost `json:"lost"`
}

// Link lets a person choose what is missing in the account, once.
type Link struct {
	Hash  string    `json:"hash"`
	Until time.Time `json:"until"`
}

// Group gives sources to the accounts it holds.
type Group struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Sources []string `json:"sources,omitempty"`
}

// Accounts is the content of the accounts file.
type Accounts struct {
	Groups []Group `json:"groups,omitempty"`
	Users  []User  `json:"users"`
}

var (
	namePattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`)
	groupPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	sourcePattern = regexp.MustCompile(`^(\*|[a-z0-9][a-z0-9-]*)$`)
	hashPattern   = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// CheckName refuses names that would be ambiguous.
func CheckName(n string) error {
	if !namePattern.MatchString(n) {
		return errors.New("the name must use lower case letters, digits, dots, hyphens or underscores (32 at most)")
	}
	return nil
}

// CheckEmail accepts an empty address: it is optional.
func CheckEmail(address string) bool {
	if address == "" {
		return true
	}
	a, err := mail.ParseAddress(address)
	return err == nil && a.Address == address && a.Name == "" && len(address) <= 254 && !strings.HasPrefix(address, sealed)
}

// CheckGroupName accepts what fits on one line.
func CheckGroupName(n string) bool {
	return n != "" && n == strings.TrimSpace(n) && utf8.RuneCountInString(n) <= 40 &&
		!strings.ContainsFunc(n, func(r rune) bool { return !unicode.IsPrint(r) })
}

// Ready tells whether the person has chosen a password and a second factor.
func (u *User) Ready() bool { return u.Password != "" && u.TOTP != "" }

// mark changes when the credentials or the role change, which ends the
// sessions of the account.
func (u *User) mark() [32]byte {
	return sha256.Sum256([]byte(u.Name + "\x00" + u.Password + "\x00" + u.TOTP + "\x00" + string(u.Role)))
}

// Seen sums up what an administrator reads in the form of an account. A form
// that was opened earlier could otherwise give back rights taken away since.
func (u *User) Seen() string { return seen(string(u.Role), u.Email, u.Groups) }

// Seen is the same for a group.
func (g *Group) Seen() string { return seen("group", g.Name, g.Sources) }

func seen(a, b string, list []string) string {
	list = slices.Sorted(slices.Values(list))
	sum := sha256.Sum256([]byte(a + "\x00" + b + "\x00" + strings.Join(list, "\x00")))
	return hex.EncodeToString(sum[:16])
}

// User returns an account, or nil.
func (a *Accounts) User(name string) *User {
	i := slices.IndexFunc(a.Users, func(u User) bool { return u.Name == name })
	if i < 0 {
		return nil
	}
	return &a.Users[i]
}

// Group returns a group, or nil.
func (a *Accounts) Group(id string) *Group {
	i := slices.IndexFunc(a.Groups, func(g Group) bool { return g.ID == id })
	if i < 0 {
		return nil
	}
	return &a.Groups[i]
}

// BuiltIn returns the administrator created at installation, or nil.
func (a *Accounts) BuiltIn() *User {
	i := slices.IndexFunc(a.Users, func(u User) bool { return u.BuiltIn })
	if i < 0 {
		return nil
	}
	return &a.Users[i]
}

// Rescued tells whether the built-in administrator is allowed in although it
// is blocked, because no other administrator can sign in. Nothing is written:
// the block applies again as soon as another one can.
func (a *Accounts) Rescued(u *User) bool {
	return u.BuiltIn && u.Blocked && !slices.ContainsFunc(a.Users, func(o User) bool {
		return !o.BuiltIn && o.Role == RoleAdmin && !o.Blocked && o.Ready()
	})
}

// IsBlocked tells whether an account is kept out.
func (a *Accounts) IsBlocked(u *User) bool { return u.Blocked && !a.Rescued(u) }

// Sources returns the sources that an account sees.
func (a *Accounts) Sources(u *User) []string {
	if u.Role == RoleAdmin {
		return []string{Everything}
	}
	var out []string
	for _, id := range u.Groups {
		if g := a.Group(id); g != nil {
			out = append(out, g.Sources...)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// check refuses a file that does not make sense, rather than guess rights.
func (a *Accounts) check() error {
	groups, names := map[string]bool{}, map[string]bool{}
	for _, g := range a.Groups {
		if !groupPattern.MatchString(g.ID) || groups[g.ID] || g.Name != "" && !CheckGroupName(g.Name) || g.Name == "" && g.ID != EveryoneGroup {
			return fmt.Errorf("invalid or duplicate group %q", g.ID)
		}
		groups[g.ID] = true
		for _, s := range g.Sources {
			if !sourcePattern.MatchString(s) {
				return fmt.Errorf("group %s: invalid source %q", g.ID, s)
			}
		}
	}
	builtIn := 0
	for i := range a.Users {
		u := &a.Users[i]
		if CheckName(u.Name) != nil || names[u.Name] {
			return fmt.Errorf("invalid or duplicate account %q", u.Name)
		}
		names[u.Name] = true
		bad := func(what string) error { return fmt.Errorf("account %s: %s", u.Name, what) }
		if u.Role != RoleAdmin && u.Role != RoleUser {
			return bad(fmt.Sprintf("the role %q is neither %q nor %q", u.Role, RoleAdmin, RoleUser))
		}
		if u.BuiltIn {
			builtIn++
			if u.Role != RoleAdmin || builtIn > 1 {
				return bad("there can be only one built-in account, and it must be an administrator")
			}
		}
		for _, id := range u.Groups {
			if !groups[id] {
				return bad("unknown group " + fmt.Sprintf("%q", id))
			}
		}
		if u.Password != "" {
			if _, err := parseHash(u.Password); err != nil {
				return bad(err.Error())
			}
		}
		if u.TOTP != "" {
			if _, err := Code(u.TOTP, time.Unix(0, 0)); err != nil {
				return bad(err.Error())
			}
		}
		if !CheckEmail(u.Email) {
			return bad("invalid e-mail address")
		}
		if u.Link != nil && !hashPattern.MatchString(u.Link.Hash) ||
			u.Recovery != nil && (!hashPattern.MatchString(u.Recovery.Hash) || u.Recovery.Lost != LostPassword && u.Recovery.Lost != LostCode) {
			return bad("invalid link")
		}
	}
	return nil
}

// adopt gives a role to accounts written before roles existed. They keep
// seeing everything, and none becomes an administrator by itself. An account
// that has something newer than a role lost it by mistake: check refuses it.
func (a *Accounts) adopt() {
	for i := range a.Users {
		u := &a.Users[i]
		if u.Role != "" || u.BuiltIn || u.Blocked || u.Groups != nil || u.Email != "" || u.Link != nil || u.Recovery != nil {
			continue
		}
		a.Users[i].Role = RoleUser
		a.Users[i].Groups = []string{EveryoneGroup}
		if a.Group(EveryoneGroup) == nil {
			a.Groups = append(a.Groups, Group{ID: EveryoneGroup, Sources: []string{Everything}})
		}
	}
}

// Users is the accounts file. Changes made by another program are taken into
// account without restart.
type Users struct {
	path string
	key  *Key

	mu   sync.Mutex
	info fs.FileInfo
	last *Accounts
}

// OpenUsers reads the accounts file. The key can be nil: secrets are then in
// clear in the file, and the interface does not change it.
func OpenUsers(path string, key *Key) (*Users, error) {
	u := UsersAt(path, key)
	_, err := u.Read()
	return u, err
}

// UsersAt is OpenUsers for a file that may not exist yet.
func UsersAt(path string, key *Key) *Users { return &Users{path: path, key: key} }

// Path is where the accounts are written.
func (u *Users) Path() string { return u.path }

// Read returns the accounts. The result must not be modified.
func (u *Users) Read() (*Accounts, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	info, err := os.Stat(u.path)
	if err != nil {
		return nil, err
	}
	if u.info != nil && os.SameFile(info, u.info) && info.ModTime().Equal(u.info.ModTime()) && info.Size() == u.info.Size() {
		return u.last, nil
	}
	if err := private(u.path, info); err != nil {
		return nil, err
	}
	a, err := u.load()
	if err != nil {
		return nil, err
	}
	u.last, u.info = a, info
	return a, nil
}

func (u *Users) load() (*Accounts, error) {
	raw, err := os.ReadFile(u.path)
	if err != nil {
		return nil, err
	}
	a := &Accounts{}
	if err := jsonc.Decode(raw, a); err != nil {
		return nil, fmt.Errorf("%s: %w", u.path, err)
	}
	for i := range a.Users {
		one := &a.Users[i]
		for field, value := range one.secrets() {
			if !strings.HasPrefix(*value, sealed) {
				continue
			}
			if u.key == nil {
				return nil, fmt.Errorf("%s is encrypted: users_key must name its key", u.path)
			}
			if *value, err = u.key.open(*value, one.Name+"\x00"+field); err != nil {
				return nil, fmt.Errorf("%s: account %q, %s: %w", u.path, one.Name, field, err)
			}
		}
	}
	a.adopt()
	if err := a.check(); err != nil {
		return nil, fmt.Errorf("%s: %w", u.path, err)
	}
	return a, nil
}

// secrets are the fields to encrypt. The password is a hash already.
func (u *User) secrets() map[string]*string {
	return map[string]*string{"totp": &u.TOTP, "email": &u.Email}
}

// Obstacle says why the interface cannot change the accounts.
type Obstacle string

const (
	Changeable Obstacle = ""
	// NoKey means that secrets would be written in clear.
	NoKey Obstacle = "no-key"
	// ReadOnly means that this program may not write the file.
	ReadOnly Obstacle = "read-only"
)

// Obstacle tells whether this program can change the accounts.
func (u *Users) Obstacle() Obstacle {
	if u.key == nil {
		return NoKey
	}
	if info, err := os.Stat(u.path); err != nil || !writable(filepath.Dir(u.path), info) {
		return ReadOnly
	}
	return Changeable
}

// Change applies a change to the accounts as they are in the file now, and
// writes them if it returns no error. The file is replaced at once, so that a
// power cut cannot damage it.
func (u *Users) Change(change func(*Accounts) error) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	folder := filepath.Dir(u.path)
	unlock, err := lockFolder(folder)
	if err != nil {
		return err
	}
	defer unlock()
	like, err := os.Stat(u.path)
	a := &Accounts{}
	mode := fs.FileMode(0o600)
	switch {
	case err == nil:
		mode = like.Mode().Perm()
		if a, err = u.load(); err != nil {
			return err
		}
	case errors.Is(err, fs.ErrNotExist):
		// A new file gets the owner of its folder: the service can then read it.
		if like, err = os.Stat(folder); err != nil {
			return err
		}
		if os.Geteuid() != 0 {
			like = nil
		}
	default:
		return err
	}
	if err := change(a); err != nil {
		return err
	}
	if err := a.check(); err != nil {
		return err
	}
	if u.key != nil {
		for i := range a.Users {
			one := &a.Users[i]
			for field, value := range one.secrets() {
				if *value != "" {
					*value = u.key.seal(*value, one.Name+"\x00"+field)
				}
			}
		}
	}
	raw, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	// A program that was stopped while writing left its copy. The folder is
	// locked: nobody else is writing now.
	if left, err := filepath.Glob(filepath.Join(folder, ".users-*")); err == nil {
		for _, name := range left {
			_ = os.Remove(name)
		}
	}
	tmp, err := os.CreateTemp(folder, ".users-*") // created with mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if like != nil {
		err = setOwner(tmp, like)
	}
	if err == nil {
		_, err = tmp.Write(append(raw, '\n'))
	}
	if err = errors.Join(err, tmp.Chmod(mode), tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), u.path)
}
