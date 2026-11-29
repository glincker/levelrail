package main

import (
	"regexp"
	"strings"
)

// compileGlob turns a repo-relative glob into a matcher: ** crosses
// directories, * and ? stay inside one path segment.
func compileGlob(pattern string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch {
		case c == '*' && i+1 < len(pattern) && pattern[i+1] == '*':
			i++
			if i+1 < len(pattern) && pattern[i+1] == '/' {
				i++
				b.WriteString("(?:.*/)?")
			} else {
				b.WriteString(".*")
			}
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

type globSet []*regexp.Regexp

func newGlobSet(patterns []string) globSet {
	out := make(globSet, 0, len(patterns))
	for _, p := range patterns {
		out = append(out, compileGlob(p))
	}
	return out
}

func (g globSet) match(path string) bool {
	for _, re := range g {
		if re.MatchString(path) {
			return true
		}
	}
	return false
}

// filter returns the files matching any pattern, keeping input order.
func (g globSet) filter(files []string) []string {
	var out []string
	for _, f := range files {
		if g.match(f) {
			out = append(out, f)
		}
	}
	return out
}

// staticDir is the literal directory prefix of a glob, used to pre-create
// output directories in an overlay.
func staticDir(pattern string) string {
	idx := strings.IndexAny(pattern, "*?")
	if idx < 0 {
		idx = len(pattern)
	}
	cut := strings.LastIndex(pattern[:idx], "/")
	if cut < 0 {
		return ""
	}
	return pattern[:cut]
}
