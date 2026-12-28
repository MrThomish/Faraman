package module

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"time"

	"github.com/MrThomish/planier/internal/contract"
)

// DecodeSettings reads module settings strictly, so that a typing mistake in
// the configuration is reported at start-up.
func DecodeSettings(raw json.RawMessage, into any) error {
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(into)
}

// FileError explains why a file could not be read, without technical jargon.
func FileError(path string, err error) contract.Text {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return contract.Text{
			"en": fmt.Sprintf("The file %s does not exist.", path),
			"fr": fmt.Sprintf("Le fichier %s n’existe pas.", path),
		}
	case errors.Is(err, fs.ErrPermission):
		return contract.Text{
			"en": fmt.Sprintf("The agent is not allowed to read %s.", path),
			"fr": fmt.Sprintf("L’agent n’a pas le droit de lire %s.", path),
		}
	}
	return contract.Text{
		"en": fmt.Sprintf("The file %s could not be read.", path),
		"fr": fmt.Sprintf("Le fichier %s n’a pas pu être lu.", path),
	}
}

// UnixTime reads a number of seconds since 1970. It refuses dates that make
// no sense, which could not be written in a document either.
func UnixTime(s string) (time.Time, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 || n >= 253402300800 { // year 10000
		return time.Time{}, false
	}
	return time.Unix(n, 0).UTC(), true
}
