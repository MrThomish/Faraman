package setup

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"strings"
)

// The image holds the program alone: no shell, no systemd. People reach it
// with the file packaging/compose.yaml, whose names are used here.

// folders checks that the container was given its folders, before any
// question: what it writes elsewhere would be lost with it.
func (s *Setup) folders() error {
	for _, path := range []string{s.at("/etc/faraman"), s.at("/var/lib/faraman"), s.Authority} {
		f, err := os.CreateTemp(path, ".try-")
		if err == nil {
			err = errors.Join(f.Close(), os.Remove(f.Name()))
		}
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("the container has no folder %s: start it with the file compose.yaml, as the guide says", path)
		}
		if err != nil {
			return fmt.Errorf("the container cannot write to its folder %s. From the folder of compose.yaml, as root: chown %d:%d config data authority", path, os.Getuid(), os.Getgid())
		}
	}
	return nil
}

// outside gives the place of a file of the container on the machine itself.
func (s *Setup) outside(path string) string {
	if !s.Container {
		return path
	}
	for inside, name := range map[string]string{s.at("/etc/faraman"): "config", s.at("/var/lib/faraman"): "data", s.Authority: "authority"} {
		if rest, found := strings.CutPrefix(path, inside); found {
			return name + rest
		}
	}
	return path
}

// command is how people run Faraman here.
func (s *Setup) command(args string) string {
	if s.Container {
		return "docker compose run --rm console " + args
	}
	return "faraman " + args
}

func (s *Setup) starting() string {
	if s.Container {
		return "docker compose up -d"
	}
	return "systemctl enable --now faraman"
}

// applying makes Faraman read a file that was just corrected. The container
// is not started yet when the assistant ends.
func (s *Setup) applying() string {
	if s.Container {
		return s.starting()
	}
	return "systemctl restart faraman"
}

// isReachable refuses, in a container, the addresses that lead to itself.
func (s *Setup) isReachable(a string) error {
	if err := isHost(a); err != nil {
		return err
	}
	ip := net.ParseIP(a)
	if s.Container && (strings.EqualFold(a, "localhost") || ip != nil && ip.IsLoopback()) {
		return fmt.Errorf("in a container, %s is the container itself; give the address of the machine", a)
	}
	return nil
}
