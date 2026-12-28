// Package auth handles accounts, passwords, second factor and sessions.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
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

// Password length limits, in characters.
const (
	MinPassword = 12
	MaxPassword = 256
)

// CheckPassword refuses passwords that are too short or too long.
func CheckPassword(p string) error {
	if n := utf8.RuneCountInString(p); n < MinPassword || n > MaxPassword {
		return fmt.Errorf("the password must have between %d and %d characters", MinPassword, MaxPassword)
	}
	return nil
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
