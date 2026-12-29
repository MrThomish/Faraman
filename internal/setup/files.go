package setup

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// file is something to write. Those of Faraman belong to root, and its group
// reads them: the service cannot change its own configuration.
type file struct {
	path  string
	data  []byte
	mode  fs.FileMode
	group bool
}

func shared(path string, data []byte) file { return file{path, data, 0o640, true} }
func public(path string, data []byte) file { return file{path, data, 0o644, false} }
func secret(path string, data []byte) file { return file{path, data, 0o600, false} }

// conflict names a file that is already there with another content. The
// assistant never replaces anything.
func conflict(f file) error {
	old, err := os.ReadFile(f.path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && bytes.Equal(old, f.data) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("%s already exists, and this assistant never replaces a file. Move it away first if it is no longer used", f.path)
}

// makeFolders creates what is missing of a path, whatever the umask.
func makeFolders(path string, mode fs.FileMode) error {
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := makeFolders(filepath.Dir(path), mode); err != nil {
		return err
	}
	if err := os.Mkdir(path, mode); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}

// write creates all the files, or none of them.
func (s *Setup) write(files []file) (err error) {
	for _, f := range files {
		if err := conflict(f); err != nil {
			return err
		}
	}
	var created []string
	defer func() {
		if err != nil {
			for _, path := range created {
				_ = os.Remove(path)
			}
		}
	}()
	for _, f := range files {
		if _, err := os.Stat(f.path); err == nil {
			continue // the same content, see conflict
		}
		folder := fs.FileMode(0o755)
		if f.mode == 0o600 {
			folder = 0o700
		}
		if err := makeFolders(filepath.Dir(f.path), folder); err != nil {
			return err
		}
		out, err := os.OpenFile(f.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		created = append(created, f.path)
		_, err = out.Write(f.data)
		if f.group {
			err = errors.Join(err, out.Chown(-1, s.group))
		}
		if err = errors.Join(err, out.Chmod(f.mode), out.Close()); err != nil {
			return err
		}
	}
	for _, path := range created {
		s.say("  %s", s.outside(path))
	}
	return nil
}
