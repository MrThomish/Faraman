package linux

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// kernel is the version that runs, as "uname -r" gives it.
func kernel() string {
	var u syscall.Utsname
	if err := syscall.Uname(&u); err != nil {
		return ""
	}
	var b strings.Builder
	for _, c := range u.Release {
		if c == 0 {
			break
		}
		b.WriteByte(byte(c)) // #nosec G115 -- the kernel gives bytes
	}
	return b.String()
}

func uptime() (time.Duration, error) {
	var t unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_BOOTTIME, &t); err != nil {
		return 0, err
	}
	return time.Duration(t.Nano()), nil
}

func space(path string) (Space, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Space{}, err
	}
	out := Space{Folder: info.IsDir()}
	if s, ok := info.Sys().(*syscall.Stat_t); ok {
		// The layout of device numbers, see makedev(3).
		major := (s.Dev>>8)&0xfff | (s.Dev>>32)&^0xfff
		minor := s.Dev&0xff | (s.Dev>>12)&^0xff
		out.Device = fmt.Sprintf("%d:%d", major, minor)
	}
	var f syscall.Statfs_t
	if err := syscall.Statfs(path, &f); err != nil {
		return Space{}, err
	}
	unit := uint64(max(f.Frsize, 0)) // #nosec G115 -- not negative
	if unit == 0 {
		unit = uint64(max(f.Bsize, 0)) // #nosec G115 -- not negative
	}
	out.Size, out.Free, out.Available = f.Blocks*unit, f.Bfree*unit, f.Bavail*unit
	out.Inodes, out.FreeInodes = f.Files, f.Ffree
	return out, nil
}
