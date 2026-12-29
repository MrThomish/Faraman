// Package setup is the assistant that configures a machine: a few questions
// in the terminal, then the files that docs/install.md would have the
// administrator write by hand. It never replaces a file.
package setup

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"time"
)

// Setup holds what the assistant needs from the outside.
type Setup struct {
	In  *bufio.Reader
	Out io.Writer
	// Password asks for something that must not be shown.
	Password func(prompt string) (string, error)
	// Authority is the folder of the private authority, only used on the
	// machine of the interface.
	Authority string
	// Admin creates the first administrator, given the configuration file.
	Admin func(config string) error
	// ChronyClosed tells that chrony works, but not on its local port.
	ChronyClosed func() bool
	// System runs a command of the system and shows what it says.
	System func(name string, args ...string) error
	// Program is the path of Faraman itself.
	Program string
	// Container tells that Faraman runs from its image: the assistant then
	// only writes files, for the interface.
	Container bool
	// Root replaces / in tests.
	Root string

	group int // of the user faraman
}

// kind is a type of service that the assistant can propose. Each module has
// one: a new module only adds a line here, and its questions.
type kind struct {
	module string // its name in the configuration
	label  string // in the questions
	id     string // identifier, when it is free
	name   string // proposed name in the interface
	agent  bool   // read by an agent, on the machine of the service
}

var kinds = []kind{
	{"kea-dhcp4", "Kea DHCP", "dhcp", "DHCP server", true},
	{"openvpn", "OpenVPN", "vpn", "VPN gateway", true},
	{"proxmox", "Proxmox VE", "pve", "Proxmox VE", false},
	{"linux", "Linux itself: updates, services, disks, certificates", "linux", "Linux machine", true},
	{"chrony", "chrony, the time server", "time", "Time server", true},
	{"wireguard", "WireGuard", "wireguard", "WireGuard VPN", true},
}

func kindOf(module string) *kind {
	i := slices.IndexFunc(kinds, func(k kind) bool { return k.module == module })
	if i < 0 {
		return nil
	}
	return &kinds[i]
}

// at gives the place of a file of the system.
func (s *Setup) at(path string) string { return filepath.Join(s.Root, path) }

// Run asks the questions. The file made for an agent can be given at once.
func (s *Setup) Run(file string) error {
	s.group = -1 // unchanged
	if s.Container {
		if file != "" {
			return errors.New("this image only holds the interface: on the machine of an agent, install the package, see the installation guide")
		}
		if err := s.folders(); err != nil {
			return err
		}
	} else if s.Root == "" {
		g, err := user.LookupGroup("faraman")
		if err != nil {
			return errors.New("the group faraman does not exist: install the package first, see the installation guide")
		}
		if s.group, err = strconv.Atoi(g.Gid); err != nil {
			return err
		}
	}
	s.say("Faraman setup. Press Enter to accept the answer between brackets, Ctrl+C to give up.")
	s.say("Nothing is written before you have seen a summary.")
	if s.Container {
		return s.web()
	}
	if file != "" {
		return s.agent(file)
	}
	s.title("Role of this machine")
	role, err := s.choose([]string{
		"The interface: people open it in their browser. Start with this one",
		"An agent: it reads Kea, OpenVPN, WireGuard, chrony or the state of Linux, on the machine itself",
	}, "1", false)
	if err != nil {
		return err
	}
	if role[0] == 0 {
		return s.web()
	}
	return s.agent("")
}

// untouched refuses a machine that already has this role.
func (s *Setup) untouched(config, next string) error {
	if _, err := os.Stat(config); err == nil {
		return fmt.Errorf("this machine already has %s, which this assistant never changes. %s", s.outside(config), next)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// confirm is the last question before anything is written.
func (s *Setup) confirm() error {
	ok, err := s.yes("\nWrite this configuration?", true)
	if err == nil && !ok {
		err = errors.New("nothing was written")
	}
	return err
}

// start starts a service of Faraman, now and with the machine.
func (s *Setup) start(unit string) error {
	ok, err := s.yes(fmt.Sprintf("\nStart Faraman now, and each time this machine starts (service %s)?", unit), true)
	if err != nil {
		return err
	}
	if !ok {
		s.say("To start it later: systemctl enable --now %s", unit)
		return nil
	}
	if err := s.System("systemctl", "enable", "--now", unit); err != nil {
		return err
	}
	// A service that stops at once was still started without an error.
	time.Sleep(startDelay)
	if err := s.System("systemctl", "is-active", "--quiet", unit); err != nil {
		return fmt.Errorf("%s stopped at once. Its log says why: journalctl --namespace=+faraman -u %s --since today", unit, unit)
	}
	s.say("%s is running.", unit)
	return nil
}

var startDelay = 2 * time.Second
