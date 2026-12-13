// Package registrymirror rewrites image references through an operator
// supplied pull-through prefix. It is a leaf so provisioning code can use it
// without importing the settings registry.
package registrymirror

import (
	"fmt"
	"regexp"
	"strings"
)

var prefixPattern = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?(:[0-9]{1,5})?(/[a-zA-Z0-9._-]+)*$`)

// Validate accepts an empty prefix or host[:port][/path] with no scheme.
func Validate(prefix string) error {
	p := strings.TrimSpace(prefix)
	if p == "" {
		return nil
	}
	if strings.Contains(p, "://") {
		return fmt.Errorf("must not include a scheme such as https://")
	}
	if strings.HasSuffix(p, "/") || !prefixPattern.MatchString(p) {
		return fmt.Errorf("must be a hostname with an optional path, for example m.daocloud.io")
	}
	return nil
}

// Apply prepends the prefix to ref. A tag or digest in ref is never touched,
// an invalid or empty prefix leaves ref as is, and an already mirrored ref is
// returned unchanged so repeated calls are safe.
func Apply(ref, prefix string) string {
	p := strings.TrimSpace(prefix)
	if p == "" || ref == "" || Validate(p) != nil {
		return ref
	}
	if strings.HasPrefix(ref, p+"/") {
		return ref
	}
	return p + "/" + ref
}

// ownerPath is the namespace our agent images are published under on the
// default registry; fallback candidates swap it for each fallback entry.
const ownerPath = "ghcr.io/glincker/"

// ValidateFallback accepts one host[/namespace] fallback entry with no scheme.
func ValidateFallback(item string) error {
	p := strings.TrimSpace(item)
	if p == "" || strings.Contains(p, "://") || strings.HasSuffix(p, "/") || !prefixPattern.MatchString(p) {
		return fmt.Errorf("must be host/namespace without a scheme, for example docker.io/levelrail")
	}
	return nil
}

// Candidates lists the refs to try in order: every valid fallback entry that
// replaces ghcr.io/glincker in ref, in the operator's order. A ref outside
// that namespace, or an empty list, yields just ref.
func Candidates(ref string, fallbacks []string) []string {
	i := strings.Index(ref, ownerPath)
	if i < 0 || len(fallbacks) == 0 {
		return []string{ref}
	}
	head, tail := ref[:i], ref[i+len(ownerPath):]
	seen := map[string]bool{}
	var out []string
	for _, f := range fallbacks {
		f = strings.TrimSpace(f)
		if ValidateFallback(f) != nil {
			continue
		}
		c := head + f + "/" + tail
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return []string{ref}
	}
	return out
}

// PullLine renders the systemd ExecStartPre command that pulls ref, trying
// each candidate in turn and tagging a fallback pull back to ref so the run
// command stays unchanged. Without alternatives it is a plain docker pull.
func PullLine(ref string, fallbacks []string) string {
	cands := Candidates(ref, fallbacks)
	if len(cands) == 1 && cands[0] == ref {
		return "/usr/bin/docker pull " + ref
	}
	parts := make([]string, 0, len(cands))
	for _, c := range cands {
		if c == ref {
			parts = append(parts, "docker pull "+c)
		} else {
			parts = append(parts, "( docker pull "+c+" && docker tag "+c+" "+ref+" )")
		}
	}
	return "/bin/sh -c '" + strings.Join(parts, " || ") + "'"
}
