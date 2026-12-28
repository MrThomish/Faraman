//go:build unix

package setup

import (
	"io/fs"
	"syscall"
)

func gidOf(info fs.FileInfo) (int, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int(st.Gid), true
}
