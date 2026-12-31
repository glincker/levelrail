// Package agentguide holds the short guide a coding agent reads instead of tool schemas.
package agentguide

import (
	_ "embed"
	"strings"
)

//go:embed guide.md
var guide string

// Render returns the guide with commands spelled for the given program name.
func Render(prog string) string {
	return strings.ReplaceAll(guide, "{{cli}}", prog)
}
