package repolayout

import (
	"regexp"
	"slices"
	"strings"
)

var stageRe = regexp.MustCompile(`(?im)^[ \t]*FROM[ \t]+(?:--\S+[ \t]+)*\S+[ \t]+AS[ \t]+([a-z][a-z0-9._-]*)[ \t]*\r?$`)

// dockerfileStages returns the named stages of a Dockerfile in file order. Text cut at
// the read limit gives none: a partial list would hide the stage the caller wants.
func dockerfileStages(text string) []string {
	if len(text) >= dockerfileReadBytes {
		return nil
	}
	var out []string
	for _, m := range stageRe.FindAllStringSubmatch(text, -1) {
		// The builder matches stage names without regard to case.
		if name := strings.ToLower(m[1]); !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}
