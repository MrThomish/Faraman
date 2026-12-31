package linux

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
)

type disk struct {
	mount, kind string
	// closed: the agent is not allowed to reach the folder, so to measure it.
	// broken: it cannot be measured for another reason, such as a fault of the
	// disk.
	closed, broken bool
	Space
}

// local are the file systems that hold the files of this machine. The others
// are made up by the kernel, in memory, read-only images that are always full,
// or on the network, where a server that is off would block the reading.
var local = []string{"ext2", "ext3", "ext4", "xfs", "btrfs", "zfs", "f2fs", "jfs", "reiserfs", "bcachefs", "nilfs2",
	"vfat", "exfat", "ntfs", "ntfs3", "fuseblk", "hfsplus"}

type mount struct{ id, parent, device, root, path, kind string }

// disks measures each file system once, at / or where the whole of it is shown
// rather than one of its folders, which can be mounted elsewhere too. It also
// tells whether the service of the agent hides /home, on which a disk is often
// mounted.
func (r *reader) disks() (list []disk, noHome bool, err error) {
	// Not a regular file: it has no size.
	raw, err := os.ReadFile(r.path("/proc/self/mountinfo"))
	if err != nil {
		return nil, false, err
	}
	mounts := parseMounts(raw)
	slices.SortStableFunc(mounts, func(a, b mount) int {
		rank := func(m mount) int {
			switch {
			case m.path == "/":
				return 0
			case m.root == "/":
				return 1
			}
			return 2
		}
		return cmp.Or(rank(a)-rank(b), strings.Compare(a.path, b.path))
	})
	list = []disk{}
	seen, refused := map[string]bool{}, map[string]disk{}
	for _, m := range mounts {
		// What systemd puts in place of a folder, for ProtectHome=yes.
		noHome = noHome || m.path == "/home" && strings.HasSuffix(m.root, "/systemd/inaccessible/dir")
		if seen[m.device] || !slices.Contains(local, m.kind) && (m.kind != "overlay" || m.path != "/") {
			continue
		}
		// Hidden by another file system on the same folder: df leaves it out too.
		if slices.ContainsFunc(mounts, func(o mount) bool { return o.parent == m.id && o.path == m.path }) {
			continue
		}
		s, err := r.Space(m.path)
		if errors.Is(err, fs.ErrNotExist) {
			continue // hidden from the agent, or removed since
		}
		if err != nil {
			if _, known := refused[m.device]; !known {
				closed := errors.Is(err, fs.ErrPermission)
				refused[m.device] = disk{mount: m.path, kind: m.kind, closed: closed, broken: !closed}
			}
			continue
		}
		// A single file, as in some containers, or a folder that another file
		// system hides from above. Each part of a btrfs has a number of its own.
		if !s.Folder || s.Size == 0 || s.Device != m.device && m.kind != "btrfs" && m.kind != "overlay" {
			continue
		}
		seen[m.device] = true
		list = append(list, disk{mount: m.path, kind: m.kind, Space: s})
	}
	for device, d := range refused {
		if !seen[device] {
			list = append(list, d)
		}
	}
	slices.SortFunc(list, func(a, b disk) int { return strings.Compare(a.mount, b.mount) })
	return list, noHome, nil
}

// starts tells that a disk only holds what starts the machine. On a hardened
// one, /boot is closed on purpose: it is no reason to give the agent an access.
func (d *disk) starts() bool { return strings.HasPrefix(d.mount, "/boot/") }

// used is the share that df shows: what root alone can use counts for nothing.
func (d *disk) used() string {
	if d.Free > d.Size {
		return ""
	}
	used := d.Size - d.Free
	return percent(used, used+d.Available)
}

// slots is the share of the inodes in use, as "df -i" shows it. Without a free
// one, no file can be created, whatever the space left. Some file systems, such
// as btrfs, have no such limit.
func (d *disk) slots() string {
	if d.FreeInodes > d.Inodes {
		return ""
	}
	return percent(d.Inodes-d.FreeInodes, d.Inodes)
}

// percent rounds up, as df does.
func percent(used, total uint64) string {
	if total == 0 || total < used {
		return ""
	}
	share := float64(used) / float64(total) * 100
	n := int(share)
	if share > float64(n) {
		n++
	}
	return strconv.Itoa(min(n, 100))
}

// parseMounts reads /proc/self/mountinfo, described in proc_pid_mountinfo(5):
//
//	36 35 98:0 /mnt1 /mnt2 rw,noatime master:1 - ext3 /dev/root rw,errors=continue
func parseMounts(raw []byte) (out []mount) {
	for line := range strings.Lines(string(raw)) {
		before, after, ok := strings.Cut(line, " - ")
		f, g := strings.Fields(before), strings.Fields(after)
		if !ok || len(f) < 6 || len(g) < 1 {
			continue
		}
		out = append(out, mount{id: f[0], parent: f[1], device: f[2], root: f[3], path: strings.ToValidUTF8(octal(f[4]), "\uFFFD"), kind: g[0]})
	}
	return out
}

// octal gives back the characters that the kernel writes as \040.
func octal(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// fullest gives the highest share of the disks, or nothing when none is known.
func fullest(disks []disk) string {
	most := -1
	for _, d := range disks {
		if n, err := strconv.Atoi(d.used()); err == nil {
			most = max(most, n)
		}
	}
	if most < 0 {
		return ""
	}
	return strconv.Itoa(most)
}
