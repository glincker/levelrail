package compose

import (
	"regexp"
	"sort"
	"strings"
)

// MissingVar is one required ${NAME:?msg} variable with no value.
type MissingVar struct {
	Name    string `json:"name"`
	Message string `json:"message"`
	// Multiline asks for a whole file rather than one line.
	Multiline bool `json:"multiline,omitempty"`
}

var requiredVarPattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(:?)\?([^}]*)\}`)

// requiredMatches finds required references in one env value, skipping "$$"
// escapes and literal env_file values.
func requiredMatches(f *File, svcKey, envKey, val string) [][]string {
	if f.literalEnv[svcKey][envKey] {
		return nil
	}
	return requiredVarPattern.FindAllStringSubmatch(strings.ReplaceAll(val, "$$", ""), -1)
}

// MissingRequired lists every required variable in env values that vars
// does not satisfy, so a caller can report them all at once. Names and the
// author's message only, never values.
func MissingRequired(f *File, vars map[string]string) []MissingVar {
	seen := map[string]MissingVar{}
	for svcKey, svc := range f.Services {
		for envKey, val := range svc.Environment {
			for _, m := range requiredMatches(f, svcKey, envKey, val) {
				cur, ok := vars[m[1]]
				if ok && (m[2] != ":" || cur != "") {
					continue
				}
				if _, dup := seen[m[1]]; !dup {
					seen[m[1]] = MissingVar{Name: m[1], Message: m[3]}
				}
			}
		}
	}
	out := make([]MissingVar, 0, len(seen))
	for _, v := range seen {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// RequiredEnvKeys lists, per service key, the environment keys whose value
// uses a required reference (${NAME:?msg}). Key names only, never values.
func RequiredEnvKeys(f *File) map[string][]string {
	out := map[string][]string{}
	for svcKey, svc := range f.Services {
		for envKey, val := range svc.Environment {
			if len(requiredMatches(f, svcKey, envKey, val)) > 0 {
				out[svcKey] = append(out[svcKey], envKey)
			}
		}
		sort.Strings(out[svcKey])
	}
	return out
}
