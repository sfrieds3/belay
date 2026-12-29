// Package skills holds the agent skill shipped in the binary.
package skills

import _ "embed"

// Skill is the SKILL.md for belay.
//
//go:embed belay/SKILL.md
var Skill []byte
