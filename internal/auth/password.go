// Package auth handles accounts, passwords, second factor and sessions.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Argon2id with the first choice of the OWASP Password Storage Cheat Sheet:
// 19 MiB of memory, 2 iterations, 1 thread.
const (
	argonMemory  = 19 * 1024
	argonTime    = 2
	argonThreads = 1
	argonKey     = 32
	argonSalt    = 16
)

// Password limits, in characters. The minimums are those that ANSSI-PG-078
// (table 3) gives for a sensitivity "medium to strong" and "strong".
const (
	MinPassword      = 12
	MinAdminPassword = 15
	MaxPassword      = 256
	// A shorter password must mix at least three kinds of characters.
	longPassword = 20
)

// Weakness says why a password is refused. The interface translates it.
type Weakness string

const (
	// TooShort also covers a password that is long but easy to guess.
	TooShort Weakness = "short"
	TooLong  Weakness = "long"
	TooPlain Weakness = "plain"
)

func (w Weakness) Error() string {
	switch w {
	case TooShort:
		return fmt.Sprintf("the password is too short: at least %d characters, or %d for an administrator. "+
			"Repeated characters, sequences such as 12345 and the name of the account do not count", MinPassword, MinAdminPassword)
	case TooLong:
		return fmt.Sprintf("the password must have at most %d characters", MaxPassword)
	}
	return fmt.Sprintf("under %d characters, the password must mix at least three kinds of characters: "+
		"lower case, upper case, digits, others", longPassword)
}

// Minimum is the length asked of an account.
func (u *User) Minimum() int {
	if u.Role == RoleAdmin {
		return MinAdminPassword
	}
	return MinPassword
}

// CheckPassword refuses a password that is too weak for an account.
func (u *User) CheckPassword(p string) error {
	n := utf8.RuneCountInString(p)
	if n > MaxPassword {
		return TooLong
	}
	if solid(p, u.Name) < u.Minimum() {
		return TooShort
	}
	if n < longPassword && kinds(p) < 3 {
		return TooPlain
	}
	return nil
}

// rows are the sequences that people type without thinking.
var rows = []string{"01234567890", "abcdefghijklmnopqrstuvwxyz", "azertyuiop", "qsdfghjklm", "wxcvbn", "qwertyuiop", "asdfghjkl", "zxcvbnm"}

// solid counts the characters, except those that anybody would guess: the
// names, and what continues a repetition or a sequence.
func solid(p, name string) int {
	p = strings.ToLower(p)
	for _, known := range []string{name, "planier"} {
		if len(known) > 2 {
			p = strings.ReplaceAll(p, known, "")
		}
	}
	runes := []rune(p)
	n := 0
	for i := range runes {
		if i < 2 || !follows(string(runes[i-2:i+1])) {
			n++
		}
	}
	return n
}

func follows(three string) bool {
	r := []rune(three)
	if r[0] == r[1] && r[1] == r[2] {
		return true
	}
	back := string([]rune{r[2], r[1], r[0]})
	for _, row := range rows {
		if strings.Contains(row, three) || strings.Contains(row, back) {
			return true
		}
	}
	return false
}

func kinds(p string) int {
	var found [4]int
	for _, r := range p {
		switch {
		case unicode.IsLower(r):
			found[0] = 1
		case unicode.IsUpper(r):
			found[1] = 1
		case unicode.IsDigit(r):
			found[2] = 1
		default:
			found[3] = 1
		}
	}
	return found[0] + found[1] + found[2] + found[3]
}

// HashPassword returns the PHC string to store.
func HashPassword(p string) string {
	salt := make([]byte, argonSalt)
	_, _ = rand.Read(salt) // never fails, see crypto/rand
	key := argon2.IDKey([]byte(p), salt, argonTime, argonMemory, argonThreads, argonKey)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version,
		argonMemory, argonTime, argonThreads, b64.EncodeToString(salt), b64.EncodeToString(key))
}

type hash struct {
	memory, time uint32
	threads      uint8
	salt, key    []byte
}

func parseHash(s string) (h hash, err error) {
	bad := errors.New("unknown password format")
	parts := strings.Split(s, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return h, bad
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &h.memory, &h.time, &h.threads); err != nil {
		return h, bad
	}
	// Bounds stop a damaged file from exhausting the memory.
	if h.memory < 8 || h.memory > 256*1024 || h.time < 1 || h.time > 16 || h.threads < 1 {
		return h, bad
	}
	var err1, err2 error
	h.salt, err1 = base64.RawStdEncoding.DecodeString(parts[4])
	h.key, err2 = base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(h.salt) < 8 || len(h.key) < 16 || len(h.key) > 64 {
		return h, bad
	}
	return h, nil
}

func (h hash) matches(p string) bool {
	key := argon2.IDKey([]byte(p), h.salt, h.time, h.memory, h.threads, uint32(len(h.key))) // #nosec G115 -- bounded above
	return subtle.ConstantTimeCompare(key, h.key) == 1
}
