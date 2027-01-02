package trafficpolicy

import (
	"fmt"
	"slices"
	"strings"
)

// ShadowWarnings names the forwarders that can never match because one earlier
// rule takes every request they would. It only reports certain cases: overlap
// between regular expressions and cover by several rules together are not seen.
func ShadowWarnings(fw *Forwarders) []string {
	// ref: 9dfefcfb5c00
	if fw == nil {
		return nil
	}
	var out []string
	for j, later := range fw.Rules {
		for i, earlier := range fw.Rules[:j] {
			if covers(earlier.Match, later.Match) {
				out = append(out, fmt.Sprintf("forwarder %d (%s) never matches: forwarder %d (%s) comes first and takes every such request",
					j+1, later.Match.Describe(), i+1, earlier.Match.Describe()))
				break
			}
		}
	}
	return out
}

// covers reports that every request b matches is also matched by a.
func covers(a, b Match) bool {
	if len(a.Methods) > 0 {
		if len(b.Methods) == 0 {
			return false
		}
		for _, m := range b.Methods {
			if !slices.Contains(a.Methods, m) {
				return false
			}
		}
	}
	for _, want := range a.Headers {
		if !slices.ContainsFunc(b.Headers, func(h HeaderMatch) bool {
			return strings.EqualFold(h.Name, want.Name) && h.Value == want.Value && h.Regex == want.Regex
		}) {
			return false
		}
	}
	if a.Kind == MatchPrefix && a.Path == "/" {
		return true
	}
	path := Match{Kind: a.Kind, Path: a.Path}
	switch b.Kind {
	case MatchExact:
		return path.Matches("", b.Path)
	case MatchPrefix:
		return a.Kind == MatchPrefix && PrefixMatches(a.Path, strings.TrimSuffix(b.Path, "/"))
	case MatchRegex:
		return a.Kind == MatchRegex && a.Path == b.Path
	}
	return false
}
