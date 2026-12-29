// Package faraman holds files of the repository that the program shows or
// writes, wherever it was copied.
package faraman

import _ "embed"

// License is that of Faraman.
//
//go:embed LICENSE
var License string

// ThirdParty names the work of others that the program holds.
//
//go:embed THIRD-PARTY.md
var ThirdParty string

// AgentLinux gives the service of the agent the rights that the state of a
// Linux machine needs.
//
//go:embed packaging/agent-linux.conf
var AgentLinux []byte

// AgentSocket gives it the right to open the sockets below.
//
//go:embed packaging/agent-socket.conf
var AgentSocket []byte

// The socket that gives the clients of chrony, and the service that answers on
// it.
//
//go:embed packaging/faraman-chrony.socket
var ChronySocket []byte

//go:embed packaging/faraman-chrony@.service
var ChronyService []byte

// The same for the peers of WireGuard.
//
//go:embed packaging/faraman-wireguard.socket
var WireGuardSocket []byte

//go:embed packaging/faraman-wireguard@.service
var WireGuardService []byte
