// Package skills embeds the agent skills so the CLI can install them offline.
package skills

import "embed"

// FS holds each skill's SKILL.md and references; evals stay out of the binary.
//
//go:embed */SKILL.md */references
var FS embed.FS
