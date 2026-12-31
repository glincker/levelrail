package trafficpolicy

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
)

// Path match kinds.
const (
	MatchPrefix = "prefix"
	MatchExact  = "exact"
	MatchRegex  = "regex"
)

// HeaderMatch requires a request header to equal Value, or to match it as an
// RE2 expression when Regex is set. A rule's header matches are all required.
type HeaderMatch struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Regex bool   `json:"regex,omitempty"`
}

// Match selects requests by path and, optionally, method and headers.
type Match struct {
	Kind    string        `json:"kind"`
	Path    string        `json:"path"`
	Methods []string      `json:"methods,omitempty"`
	Headers []HeaderMatch `json:"headers,omitempty"`
}

var headerNameRe = lazyre.New(`^[A-Za-z0-9-]{1,64}$`)

func validateHeaderMatches(col *collector, field string, hs []HeaderMatch, l Limits) {
	if len(hs) > l.MaxMatchHeaders {
		col.add(field+".headers", "at most %d header matches per rule", l.MaxMatchHeaders)
		return
	}
	seen := map[string]bool{}
	for i, h := range hs {
		f := fmt.Sprintf("%s.headers[%d]", field, i)
		if key := strings.ToLower(h.Name); seen[key] {
			col.add(f+".name", "each header can be matched once per rule")
		} else {
			seen[key] = true
		}
		if !headerNameRe.MatchString(h.Name) {
			col.add(f+".name", "must be a header name of letters, digits and hyphens")
		}
		if h.Value == "" || len(h.Value) > l.MaxRegexLen || !SafeHeaderValue(h.Value) || strings.ContainsAny(h.Value, "{}") {
			col.add(f+".value", "must be a plain value of 1 to %d bytes without braces", l.MaxRegexLen)
			continue
		}
		if h.Regex {
			if _, err := regexp.Compile(h.Value); err != nil {
				col.add(f+".value", "is not a valid RE2 regular expression: %v", err)
			}
		} else if strings.Contains(h.Value, "*") {
			col.add(f+".value", "must not contain *; set regex for patterns")
		}
	}
}

var httpMethods = map[string]bool{
	"GET": true, "HEAD": true, "POST": true, "PUT": true, "PATCH": true,
	"DELETE": true, "OPTIONS": true, "CONNECT": true, "TRACE": true,
}

func validateMatch(col *collector, field string, m Match, l Limits, allowedMethods map[string]bool) {
	switch m.Kind {
	case MatchPrefix, MatchExact:
		if !strings.HasPrefix(m.Path, "/") {
			col.add(field+".path", "must start with /")
		}
		if strings.ContainsAny(m.Path, "*?#{} \t") || !SafeHeaderValue(m.Path) {
			col.add(field+".path", "must be a plain path (no wildcards, spaces, braces or query); use regex for patterns")
		}
		if len(m.Path) > l.MaxRegexLen {
			col.add(field+".path", "must be at most %d bytes", l.MaxRegexLen)
		}
	case MatchRegex:
		if m.Path == "" || len(m.Path) > l.MaxRegexLen {
			col.add(field+".path", "must be a regular expression of 1 to %d bytes", l.MaxRegexLen)
		} else if _, err := regexp.Compile(m.Path); err != nil {
			col.add(field+".path", "is not a valid RE2 regular expression: %v", err)
		}
		if strings.ContainsAny(m.Path, "{}") && strings.Contains(m.Path, "{http.") {
			col.add(field+".path", "must not contain placeholders")
		}
	default:
		col.add(field+".kind", "must be prefix, exact or regex")
	}
	validateHeaderMatches(col, field, m.Headers, l)
	if allowedMethods == nil {
		allowedMethods = httpMethods
	}
	for i, method := range m.Methods {
		if !allowedMethods[method] {
			col.add(fmt.Sprintf("%s.methods[%d]", field, i), "%q is not allowed here", method)
		}
	}
}

// Matches reports whether method and path satisfy m. Used by previews and
// the cache handler; the Caddy config uses native matchers instead.
func (m Match) Matches(method, path string) bool {
	return m.MatchesRequest(method, path, nil)
}

// MatchesRequest is Matches plus the request headers; a rule with header
// matches never matches when h is nil.
func (m Match) MatchesRequest(method, path string, h http.Header) bool {
	for _, hm := range m.Headers {
		got := h.Values(hm.Name)
		ok := false
		for _, v := range got {
			if hm.Regex {
				re, err := regexp.Compile(hm.Value)
				ok = err == nil && re.MatchString(v)
			} else {
				ok = v == hm.Value
			}
			if ok {
				break
			}
		}
		if !ok {
			return false
		}
	}
	if len(m.Methods) > 0 {
		ok := false
		for _, want := range m.Methods {
			if want == method {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	switch m.Kind {
	case MatchExact:
		return path == m.Path
	case MatchPrefix:
		return PrefixMatches(m.Path, path)
	case MatchRegex:
		re, err := regexp.Compile(m.Path)
		return err == nil && re.MatchString(path)
	}
	return false
}

// PrefixMatches is segment aware: /api matches /api and /api/x, not /apix.
func PrefixMatches(prefix, path string) bool {
	if prefix == "/" {
		return true
	}
	p := strings.TrimSuffix(prefix, "/")
	return path == p || strings.HasPrefix(path, p+"/")
}

// Describe renders m for humans, e.g. "GET, HEAD paths under /api".
func (m Match) Describe() string {
	var s string
	switch m.Kind {
	case MatchExact:
		s = "path " + m.Path
	case MatchRegex:
		s = "paths matching " + m.Path
	default:
		s = "paths under " + m.Path
	}
	if len(m.Methods) > 0 {
		s = strings.Join(m.Methods, ", ") + " " + s
	}
	for _, h := range m.Headers {
		op := "="
		if h.Regex {
			op = "~"
		}
		s += " with header " + h.Name + op + h.Value
	}
	return s
}
