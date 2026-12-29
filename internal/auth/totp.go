package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" // #nosec G505 -- HMAC-SHA1 is what RFC 6238 applications support
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	totpPeriod = 30
	totpSecret = 20
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewSecret returns a random second factor secret, in base 32.
func NewSecret() string {
	b := make([]byte, totpSecret)
	_, _ = rand.Read(b)
	return b32.EncodeToString(b)
}

// SecretURL is what an authenticator application reads.
func SecretURL(user, secret string) string {
	return "otpauth://totp/" + url.PathEscape("Faraman:"+user) + "?" +
		url.Values{"secret": {secret}, "issuer": {"Faraman"}}.Encode()
}

// Code computes the six digits for one period (RFC 6238).
func Code(secret string, at time.Time) (string, error) {
	return code(secret, step(at))
}

func step(at time.Time) int64 { return at.Unix() / totpPeriod }

func code(secret string, step int64) (string, error) {
	key, err := b32.DecodeString(strings.ToUpper(strings.TrimRight(secret, "=")))
	if err != nil || len(key) < 16 {
		return "", fmt.Errorf("invalid second factor secret")
	}
	mac := hmac.New(sha1.New, key)
	_ = binary.Write(mac, binary.BigEndian, step)
	sum := mac.Sum(nil)
	at := sum[len(sum)-1] & 0x0f
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[at:])&0x7fffffff)%1_000_000), nil
}

// verifyCode returns the period that matches, or 0. The neighbouring periods
// are accepted because clocks differ and typing takes time.
func verifyCode(secret, given string, now time.Time) int64 {
	given = strings.Join(strings.Fields(given), "")
	var match int64
	for _, s := range []int64{step(now) - 1, step(now), step(now) + 1} {
		want, err := code(secret, s)
		if err == nil && subtle.ConstantTimeCompare([]byte(want), []byte(given)) == 1 {
			match = s
		}
	}
	return match
}

// CheckCode tells whether a code is right now.
func CheckCode(secret, given string, now time.Time) bool {
	return verifyCode(secret, given, now) != 0
}
