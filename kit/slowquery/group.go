package slowquery

import (
	"regexp"
	"sort"
	"strings"
)

// Dialect selects the quoting rules used to find literals.
type Dialect int

// Supported dialects. In Postgres a double quoted word is an identifier and a
// backslash escapes only in an E-prefixed string; in MySQL both quotes are strings with escapes.
const (
	Postgres Dialect = iota
	MySQL
)

// QueryGroup totals every entry with the same statement shape.
type QueryGroup struct {
	Query   string
	Count   int
	TotalMs float64
	MaxMs   float64
}

// Group merges entries that differ only in literals, largest total time first.
func Group(entries []Entry, d Dialect) []QueryGroup {
	index := map[string]int{}
	var out []QueryGroup
	for _, e := range entries {
		shape := Normalize(e.Query, d)
		i, ok := index[shape]
		if !ok {
			i = len(out)
			index[shape] = i
			out = append(out, QueryGroup{Query: shape})
		}
		out[i].Count++
		out[i].TotalMs += e.DurationMs
		out[i].MaxMs = max(out[i].MaxMs, e.DurationMs)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].TotalMs > out[j].TotalMs })
	return out
}

var (
	literalListPattern = regexp.MustCompile(`\(\s*\?(?:\s*,\s*\?)+\s*\)`)
	dollarTagPattern   = regexp.MustCompile(`^\$(?:[A-Za-z_][A-Za-z0-9_]*)?\$`)
)

// Normalize returns query with every literal replaced by "?", comments removed
// and whitespace collapsed. An unterminated literal or comment is dropped to the end.
func Normalize(query string, d Dialect) string {
	var b strings.Builder
	for i := 0; i < len(query); {
		c := query[i]
		rest := query[i:]
		switch {
		case c == '\'' || (c == '"' && d == MySQL):
			escapes := d == MySQL || escapeStringPrefix(query[:i])
			i = skipQuoted(query, i, escapes)
			b.WriteByte('?')
		case c == '"' || c == '`':
			end := skipQuoted(query, i, false)
			b.WriteString(query[i:end])
			i = end
		case strings.HasPrefix(rest, "/*"):
			i = skipPast(query, i+2, "*/")
			b.WriteByte(' ')
		case strings.HasPrefix(rest, "--") || (c == '#' && d == MySQL):
			i = skipPast(query, i, "\n")
			b.WriteByte(' ')
		case c == '$' && d == Postgres && dollarTagPattern.MatchString(rest):
			tag := dollarTagPattern.FindString(rest)
			i = skipPast(query, i+len(tag), tag)
			b.WriteByte('?')
		case isWordByte(c):
			end := i + 1
			for end < len(query) && (isWordByte(query[end]) || query[end] == '$' || (isDigit(c) && query[end] == '.')) {
				end++
			}
			if isDigit(c) {
				b.WriteByte('?')
			} else {
				b.WriteString(query[i:end])
			}
			i = end
		case c == '$' && i+1 < len(query) && isDigit(query[i+1]):
			i++
			for i < len(query) && isDigit(query[i]) {
				i++
			}
			b.WriteByte('?')
		default:
			b.WriteByte(c)
			i++
		}
	}
	shape := literalListPattern.ReplaceAllString(b.String(), "(?)")
	return strings.TrimSuffix(strings.Join(strings.Fields(shape), " "), ";")
}

// skipQuoted returns the index after the literal opening at start; a doubled quote stays inside it.
func skipQuoted(s string, start int, escapes bool) int {
	q := s[start]
	for i := start + 1; i < len(s); i++ {
		switch {
		case escapes && s[i] == '\\':
			i++
		case s[i] == q && i+1 < len(s) && s[i+1] == q:
			i++
		case s[i] == q:
			return i + 1
		}
	}
	return len(s)
}

func skipPast(s string, from int, marker string) int {
	if n := strings.Index(s[from:], marker); n >= 0 {
		return from + n + len(marker)
	}
	return len(s)
}

func escapeStringPrefix(before string) bool {
	n := len(before)
	return n > 0 && (before[n-1] == 'e' || before[n-1] == 'E') && (n == 1 || !isWordByte(before[n-2]))
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isWordByte(c byte) bool {
	return isDigit(c) || c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}
