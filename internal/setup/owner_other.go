//go:build !unix

package setup

import "io/fs"

// The assistant only runs on Linux.
func gidOf(fs.FileInfo) (int, bool) { return 0, false }
