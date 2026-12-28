//go:build unix

package auth

import (
	"io/fs"
	"os"
	"syscall"
)

func keepOwner(f *os.File, like fs.FileInfo) error {
	if s, ok := like.Sys().(*syscall.Stat_t); ok {
		if err := f.Chown(int(s.Uid), int(s.Gid)); err != nil {
			return err
		}
	}
	return f.Chmod(like.Mode().Perm())
}
