//go:build !unix

package auth

import (
	"io/fs"
	"os"
)

func setOwner(*os.File, fs.FileInfo) error { return nil }

func lockFolder(string) (func(), error) { return func() {}, nil }

func writable(string, fs.FileInfo) bool { return true }
