//go:build unix

package auth

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

func owner(info fs.FileInfo) (uid, gid int, ok bool) {
	s, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return int(s.Uid), int(s.Gid), true
}

// setOwner gives a file the owner of another one. Nothing is asked of the
// system when it is already right: the service is not allowed to ask.
func setOwner(f *os.File, like fs.FileInfo) error {
	now, err := f.Stat()
	if err != nil {
		return err
	}
	uid, gid, ok := owner(like)
	if u, g, same := owner(now); !ok || same && u == uid && g == gid {
		return nil
	}
	return f.Chown(uid, gid)
}

// lockFolder makes the interface and the command line change the accounts one
// after the other. The lock ends with the program, even after a crash.
func lockFolder(path string) (unlock func(), err error) {
	d, err := os.Open(path) // #nosec G304 -- folder of the accounts file
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(d.Fd()), syscall.LOCK_EX) // #nosec G115 -- a file descriptor fits
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		_ = d.Close()
		return nil, err
	}
	return func() { _ = d.Close() }, nil
}

// writable tells whether this process may replace a file and keep its owner.
func writable(folder string, file fs.FileInfo) bool {
	const write, enter = 2, 1
	if syscall.Access(folder, write|enter) != nil {
		return false
	}
	uid, gid, ok := owner(file)
	return os.Geteuid() == 0 || ok && uid == os.Geteuid() && gid == os.Getegid()
}
