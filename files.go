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

// The socket that gives the clients of chrony, the service that answers on it,
// and the right that the agent needs to open it.
//
//go:embed packaging/faraman-chrony.socket
var ChronySocket []byte

//go:embed packaging/faraman-chrony@.service
var ChronyService []byte

//go:embed packaging/agent-chrony.conf
var AgentChrony []byte
