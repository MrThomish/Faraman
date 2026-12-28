//go:build !unix

package auth

import (
	"io/fs"
	"os"
)

// Other systems only run the demonstration, where a single program uses the
// file and one person owns everything.

func setOwner(*os.File, fs.FileInfo) error { return nil }

func lockFolder(string) (func(), error) { return func() {}, nil }

func writable(string, fs.FileInfo) bool { return true }
