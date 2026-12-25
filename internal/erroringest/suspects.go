package erroringest

import (
	"path"
	"slices"
	"strings"
)

// vendorSegments mark code the app installs rather than writes.
var vendorSegments = []string{"node_modules", "site-packages", "dist-packages", "vendor", "gems"}

// StackFiles lists the app's own files in a stack, innermost frame first. Paths
// come from the sender, so they are only compared and shown, never opened.
func StackFiles(exceptions []Exception) []string {
	var out []string
	for i := len(exceptions) - 1; i >= 0; i-- {
		for _, f := range slices.Backward(exceptions[i].Frames) {
			if f.InApp != nil && !*f.InApp {
				continue
			}
			p := framePath(f)
			if p == "" || isVendored(p) || slices.Contains(out, p) {
				continue
			}
			out = append(out, p)
		}
	}
	return out
}

// framePath picks the most specific path a frame offers.
func framePath(f Frame) string {
	name, abs := cleanPath(f.Filename), cleanPath(f.AbsPath)
	switch {
	case strings.Contains(name, "/"):
		return name
	case strings.Contains(abs, "/"):
		return abs
	}
	// JVM frames send "Foo.java" and keep the directory in the module name.
	stem := strings.TrimSuffix(name, path.Ext(name))
	if stem != "" && strings.HasSuffix(f.Module, "."+stem) {
		return strings.ReplaceAll(f.Module, ".", "/") + path.Ext(name)
	}
	if name == "" {
		return abs
	}
	return name
}

func cleanPath(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), `\`, "/")
	if strings.HasPrefix(p, "node:") || strings.HasPrefix(p, "<") {
		return ""
	}
	if _, rest, ok := strings.Cut(p, "://"); ok {
		// The part before the first slash is a host or a bundler namespace.
		_, p, _ = strings.Cut(rest, "/")
	}
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	if p == "" {
		return ""
	}
	p = strings.TrimPrefix(path.Clean("/"+p), "/")
	// Windows paths start with a drive letter.
	if len(p) > 2 && p[1] == ':' && p[2] == '/' {
		p = p[3:]
	}
	return p
}

func isVendored(p string) bool {
	return slices.ContainsFunc(strings.Split(p, "/"), func(s string) bool { return slices.Contains(vendorSegments, s) })
}

// MatchFiles returns the changed repository files that appear in the stack.
func MatchFiles(stack, changed []string) []string {
	var out []string
	for _, c := range changed {
		if slices.ContainsFunc(stack, func(s string) bool { return samePath(s, c) }) && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

// samePath compares from the file name up, because the build directory differs
// from the repository. A file name alone is too weak: every package has an index.
func samePath(frame, repo string) bool {
	a, b := strings.Split(frame, "/"), strings.Split(cleanPath(repo), "/")
	n := 0
	for n < len(a) && n < len(b) && a[len(a)-1-n] == b[len(b)-1-n] {
		n++
	}
	return n >= 2 || (n == 1 && len(b) == 1 && len(a) <= 2)
}
