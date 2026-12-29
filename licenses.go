// Package planier holds the licences, so that the program can show them wherever
// it was copied.
package planier

import _ "embed"

// License is that of Planier.
//
//go:embed LICENSE
var License string

// ThirdParty names the work of others that the program holds.
//
//go:embed THIRD-PARTY.md
var ThirdParty string
