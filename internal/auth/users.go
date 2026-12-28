package auth

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sync"
	"time"
)

// User is one account.
type User struct {
	Name     string `json:"name"`
	Password string `json:"password"`
	TOTP     string `json:"totp"`
}

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`)

// CheckName refuses names that would be ambiguous.
func CheckName(n string) error {
	if !namePattern.MatchString(n) {
		return errors.New("the name must use lower case letters, digits, dots, hyphens or underscores (32 at most)")
	}
	return nil
}

// mark changes when anything in the account changes, which ends its sessions.
func (u User) mark() [32]byte {
	return sha256.Sum256([]byte(u.Name + "\x00" + u.Password + "\x00" + u.TOTP))
}

// Users is the accounts file. Changes are taken into account without restart.
type Users struct {
	path string
	mu   sync.Mutex
	info fs.FileInfo
	list map[string]User
}

// OpenUsers reads the accounts file.
func OpenUsers(path string) (*Users, error) {
	u := &Users{path: path}
	u.mu.Lock()
	defer u.mu.Unlock()
	return u, u.reload()
}

func (u *Users) reload() error {
	info, err := os.Stat(u.path)
	if err != nil {
		return err
	}
	if u.info != nil && os.SameFile(info, u.info) && info.ModTime().Equal(u.info.ModTime()) && info.Size() == u.info.Size() {
		return nil
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o007 != 0 {
		return fmt.Errorf("%s holds secrets and must not be accessible to everyone (chmod 640)", u.path)
	}
	list, err := readUsers(u.path)
	if err != nil {
		return err
	}
	u.list = map[string]User{}
	for _, one := range list {
		u.list[one.Name] = one
	}
	u.info = info
	return nil
}

func (u *Users) find(name string) (User, bool, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if err := u.reload(); err != nil {
		return User{}, false, err
	}
	one, ok := u.list[name]
	return one, ok, nil
}

type usersFile struct {
	Users []User `json:"users"`
}

func readUsers(path string) ([]User, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- path given by the administrator
	if err != nil {
		return nil, err
	}
	var f usersFile
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	seen := map[string]bool{}
	for _, one := range f.Users {
		if err := CheckName(one.Name); err != nil || seen[one.Name] {
			return nil, fmt.Errorf("%s: invalid or duplicate account %q", path, one.Name)
		}
		seen[one.Name] = true
		if _, err := parseHash(one.Password); err != nil {
			return nil, fmt.Errorf("%s: account %s: %w", path, one.Name, err)
		}
		if _, err := Code(one.TOTP, time.Unix(0, 0)); err != nil {
			return nil, fmt.Errorf("%s: account %s: %w", path, one.Name, err)
		}
	}
	return f.Users, nil
}

// SetUser adds an account, or replaces the one with the same name.
func SetUser(path string, user User) error {
	return edit(path, func(list []User) ([]User, error) {
		for i := range list {
			if list[i].Name == user.Name {
				list[i] = user
				return list, nil
			}
		}
		return append(list, user), nil
	})
}

// RemoveUser deletes an account.
func RemoveUser(path, name string) error {
	return edit(path, func(list []User) ([]User, error) {
		for i := range list {
			if list[i].Name == name {
				return append(list[:i], list[i+1:]...), nil
			}
		}
		return nil, fmt.Errorf("there is no account named %q", name)
	})
}

// ListUsers returns the names of the accounts.
func ListUsers(path string) ([]string, error) {
	list, err := readUsers(path)
	var names []string
	for _, one := range list {
		names = append(names, one.Name)
	}
	return names, err
}

// edit replaces the file at once, so that a power cut cannot damage it. The
// owner and permissions of an existing file are kept.
func edit(path string, change func([]User) ([]User, error)) error {
	list, err := readUsers(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if list, err = change(list); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(usersFile{list}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".users-*") // created with mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if info, err := os.Stat(path); err == nil {
		if err := keepOwner(tmp, info); err != nil {
			_ = tmp.Close()
			return err
		}
	}
	_, err = tmp.Write(append(raw, '\n'))
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
