package k8srelay

import (
	"regexp"
	"strings"
	"sync"
)

// Target is a parsed, canonical API path.
type Target struct {
	NonResource bool // /version, /readyz
	Group       string
	Version     string
	Namespace   string
	Resource    string
	Name        string
	Subresource string
}

var (
	reDNSLabel = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`) })
	reName     = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]{0,251}[a-z0-9])?$`) })
	reResource = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[a-z]{1,63}$`) })
	reGroup    = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]{0,251}[a-z0-9])?$`) })
	reVersion  = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^v[0-9]{1,3}((alpha|beta)[0-9]{1,3})?$`) })
)

// Path rebuilds the canonical path; ParsePath(t.Path()) round-trips.
func (t Target) Path() string {
	if t.NonResource {
		return "/" + t.Resource
	}
	var b strings.Builder
	if t.Group == "" {
		b.WriteString("/api/" + t.Version)
	} else {
		b.WriteString("/apis/" + t.Group + "/" + t.Version)
	}
	if t.Namespace != "" {
		b.WriteString("/namespaces/" + t.Namespace)
	}
	b.WriteString("/" + t.Resource)
	if t.Name != "" {
		b.WriteString("/" + t.Name)
	}
	if t.Subresource != "" {
		b.WriteString("/" + t.Subresource)
	}
	return b.String()
}

// ParsePath rejects every ambiguous form (encoding, dot segments, empty
// segments, odd characters, uppercase) before any matching happens.
func ParsePath(p string) (Target, error) {
	if p == "" || p[0] != '/' {
		return Target{}, deny("path_form")
	}
	for i := 0; i < len(p); i++ {
		c := p[i]
		if c <= 0x20 || c >= 0x7f || c == '%' || c == '\\' || c == '?' || c == '#' || c == ';' {
			return Target{}, deny("path_chars")
		}
	}
	if strings.Contains(p, "//") || strings.Contains(p, "..") {
		return Target{}, deny("path_ambiguous")
	}
	segs := strings.Split(p[1:], "/")
	for _, s := range segs {
		if s == "" || s == "." {
			return Target{}, deny("path_ambiguous")
		}
	}
	var t Target
	var rest []string
	switch segs[0] {
	case "version", "readyz":
		if len(segs) != 1 {
			return Target{}, deny("path_unknown")
		}
		return Target{NonResource: true, Resource: segs[0]}, nil
	case "api":
		if len(segs) < 3 {
			return Target{}, deny("path_unknown")
		}
		t.Version, rest = segs[1], segs[2:]
	case "apis":
		if len(segs) < 4 {
			return Target{}, deny("path_unknown")
		}
		t.Group, t.Version, rest = segs[1], segs[2], segs[3:]
	default:
		return Target{}, deny("path_unknown")
	}
	if !reVersion().MatchString(t.Version) || (t.Group != "" && !reGroup().MatchString(t.Group)) {
		return Target{}, deny("path_unknown")
	}
	if len(rest) >= 3 && rest[0] == "namespaces" {
		t.Namespace = rest[1]
		if !reDNSLabel().MatchString(t.Namespace) {
			return Target{}, deny("namespace_form")
		}
		rest = rest[2:]
	}
	if len(rest) > 3 {
		return Target{}, deny("path_unknown")
	}
	t.Resource = rest[0]
	if !reResource().MatchString(t.Resource) {
		return Target{}, deny("resource_form")
	}
	if len(rest) > 1 {
		t.Name = rest[1]
		if !reName().MatchString(t.Name) {
			return Target{}, deny("name_form")
		}
	}
	if len(rest) > 2 {
		t.Subresource = rest[2]
		if !reResource().MatchString(t.Subresource) {
			return Target{}, deny("subresource_form")
		}
	}
	return t, nil
}
