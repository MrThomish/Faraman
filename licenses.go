// Package faraman holds the licences, so that the program can show them wherever
// it was copied.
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
