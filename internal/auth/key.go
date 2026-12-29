package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const keyBytes = 32

// sealed marks a value that is encrypted. It cannot start a second factor
// secret nor an e-mail address.
const sealed = "enc1:"

// Key encrypts the second factor secrets and the e-mail addresses in the
// accounts file. It lives in another folder, so that a copy of the accounts
// alone gives nothing.
type Key struct{ aead cipher.AEAD }

func makeKey(raw []byte) (*Key, error) {
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	return &Key{aead}, err
}

// ReadKey reads the file made by CreateKey.
func ReadKey(path string) (*Key, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if err := private(path, info); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path) // #nosec G304 -- path given by the administrator
	if err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(raw) != keyBytes {
		return nil, fmt.Errorf("%s does not hold a key of Faraman", path) // never quotes the content
	}
	return makeKey(raw)
}

// CreateKey writes a new key, and never replaces one: the secrets that the old
// one protects would be lost. The file gets the owner of its folder.
func CreateKey(path string) error {
	folder, err := os.Stat(filepath.Dir(path))
	if err != nil {
		return err
	}
	raw := make([]byte, keyBytes)
	_, _ = rand.Read(raw)                                                 // never fails, see crypto/rand
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- path given by the administrator
	if err != nil {
		return err
	}
	_, err = f.WriteString(base64.StdEncoding.EncodeToString(raw) + "\n")
	if os.Geteuid() == 0 {
		err = errors.Join(err, setOwner(f, folder))
	}
	// The service reads the key through its group and cannot change it.
	err = errors.Join(err, f.Chmod(0o640) /* #nosec G302 -- see above */, f.Sync(), f.Close())
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

func private(path string, info fs.FileInfo) error {
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o007 != 0 {
		return fmt.Errorf("%s holds secrets and must not be accessible to everyone (chmod 640)", path)
	}
	return nil
}

// seal encrypts a value. The context, for example the account and the field,
// stops a value from being moved to another place of the file.
func (k *Key) seal(value, context string) string {
	raw := k.aead.Seal(nil, nil, []byte(value), []byte(context)) // #nosec G407 -- NewGCMWithRandomNonce draws the nonce
	return sealed + base64.RawURLEncoding.EncodeToString(raw)
}

func (k *Key) open(value, context string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(value, sealed))
	if err != nil {
		return "", errors.New("damaged value")
	}
	b, err := k.aead.Open(nil, nil, raw, []byte(context))
	if err != nil {
		return "", errors.New("the key does not match")
	}
	return string(b), nil
}
