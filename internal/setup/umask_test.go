//go:build unix

package setup

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// The files must be readable by systemd and people, whatever the umask of root.
func TestFoldersIgnoreUmask(t *testing.T) {
	m := newMachine(t)
	defer syscall.Umask(syscall.Umask(0o027))
	if err := m.write([]file{public(m.at(webDropIn), []byte("x")), secret(m.at("/root/a/b"), []byte("x"))}); err != nil {
		t.Fatal(err)
	}
	for path, mode := range map[string]fs.FileMode{webDropIn: 0o644, filepath.Dir(webDropIn): 0o755, "/etc": 0o755, "/root/a": 0o700, "/root/a/b": 0o600} {
		if info, err := os.Stat(m.at(path)); err != nil || info.Mode().Perm() != mode {
			t.Errorf("%s: %v %v", path, info, err)
		}
	}
}
