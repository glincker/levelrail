package dbadvisor

import (
	"strings"

	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/secretmask"
)

// sqlSyntax holds the characters that open or close a literal or a comment.
const sqlSyntax = "'\"`\\$/*#\r\n"

// maskKnown replaces registered secrets, unless that would also swallow a quote or comment mark
// and so shift where the remaining literals start.
func maskKnown(s string) string {
	// ref: 529972819683
	masked := secretmask.Mask(s)
	if strings.Count(masked, "--") != strings.Count(s, "--") {
		return s
	}
	for _, c := range sqlSyntax {
		if strings.Count(masked, string(c)) != strings.Count(s, string(c)) {
			return s
		}
	}
	return masked
}

// maskSQL hides comments, strings and numbers. Text that can be read in more than one way hides the rest.
func maskSQL(s string, d dbviewer.Dialect) string {
	m := sqlMasker{in: s, mysql: d == dbviewer.DialectMySQL || d == dbviewer.DialectMariaDB}
	for m.pos < len(m.in) && !m.unsure {
		m.next()
	}
	if m.unsure {
		m.out.WriteString(" ?")
	}
	return m.out.String()
}

type sqlMasker struct {
	in     string
	pos    int
	mysql  bool
	unsure bool
	out    strings.Builder
}

// emit writes shown for the next n bytes of the input.
func (m *sqlMasker) emit(n int, shown string) {
	m.out.WriteString(shown)
	m.pos += n
}

func (m *sqlMasker) next() {
	rest := m.in[m.pos:]
	c := rest[0]
	switch {
	case m.comment(rest):
	case c == '\'', c == '"' && m.mysql:
		// MySQL reads "text" as a string unless ANSI_QUOTES is set, which is not known here.
		m.quoted(rest, slashUnknown, "'?'")
	case c == '"', c == '`' && m.mysql:
		m.quoted(rest, slashPlain, "")
	case c == '$':
		m.dollar(rest)
	case c == '\\':
		m.unsure = true
	case isDigit(c), c == '.' && len(rest) > 1 && isDigit(rest[1]):
		m.emit(numberLen(rest), "?")
	case isWordByte(c):
		m.word(rest)
	default:
		m.emit(1, rest[:1])
	}
}

// comment drops a comment at the start of rest and reports whether there was one.
func (m *sqlMasker) comment(rest string) bool {
	lineEnd := "\r\n"
	if m.mysql {
		lineEnd = "\n"
	}
	switch {
	case strings.HasPrefix(rest, "/*"):
		m.blockComment(rest)
		return true
	case strings.HasPrefix(rest, "--") && (!m.mysql || len(rest) == 2 || rest[2] <= ' ' || rest[2] == 0x7f):
	case m.mysql && rest[0] == '#':
	default:
		return false
	}
	if n := strings.IndexAny(rest, lineEnd); n >= 0 {
		m.emit(n, " ")
	} else {
		m.emit(len(rest), "")
	}
	return true
}

func (m *sqlMasker) blockComment(rest string) {
	if !m.mysql {
		m.nestedComment(rest)
		return
	}
	n := strings.Index(rest[2:], "*/")
	// The server runs /*! and /*M! text as SQL and reads quotes in a hint, so either can hold a false end.
	if n < 0 || strings.HasPrefix(rest, "/*!") || strings.HasPrefix(rest, "/*M!") ||
		(rest[2] == '+' && strings.ContainsAny(rest[:n+2], "'\"`")) {
		m.unsure = true
		return
	}
	m.emit(n+4, " ")
}

func (m *sqlMasker) nestedComment(rest string) {
	depth := 0
	for i := 0; i+1 < len(rest); {
		switch rest[i : i+2] {
		case "/*":
			depth++
			i += 2
		case "*/":
			depth--
			i += 2
			if depth == 0 {
				m.emit(i, " ")
				return
			}
		default:
			i++
		}
	}
	m.unsure = true
}

// slashRule says what a backslash means inside quotes.
type slashRule int

const (
	slashPlain slashRule = iota
	slashEscapes
	// slashUnknown depends on a server setting, so a backslash before a quote may or may not end the text.
	slashUnknown
)

// quoted replaces quoted text with shown, or keeps it when shown is empty.
func (m *sqlMasker) quoted(rest string, rule slashRule, shown string) {
	n, ok := quotedLen(rest, rule)
	if !ok {
		m.unsure = true
		return
	}
	if shown == "" {
		shown = rest[:n]
	}
	m.emit(n, shown)
}

// quotedLen is the length of the quoted text at the start of s, false when its end is missing or uncertain.
func quotedLen(s string, rule slashRule) (int, bool) {
	slashes := 0
	for i := 1; i < len(s); i++ {
		if s[i] == '\\' && rule != slashPlain {
			slashes++
			continue
		}
		escaped := slashes%2 == 1
		slashes = 0
		switch {
		case s[i] != s[0]:
		case escaped && rule == slashUnknown:
			return 0, false
		case escaped:
		case i+1 < len(s) && s[i+1] == s[0]:
			i++
		default:
			return i + 1, true
		}
	}
	return 0, false
}

func (m *sqlMasker) dollar(rest string) {
	n := 1
	for n < len(rest) && rest[n] != '$' && isWordByte(rest[n]) {
		n++
	}
	switch {
	case m.mysql:
		m.unsure = true
	case n > 1 && isDigit(rest[1]):
		m.emit(n, rest[:n])
	case n == len(rest) || rest[n] != '$':
		m.unsure = true
	default:
		tag := rest[:n+1]
		end := strings.Index(rest[len(tag):], tag)
		if end < 0 {
			m.unsure = true
			return
		}
		m.emit(end+2*len(tag), "$?$")
	}
}

func (m *sqlMasker) word(rest string) {
	n := 1
	for n < len(rest) && isWordByte(rest[n]) {
		n++
	}
	word := rest[:n]
	m.emit(n, word)
	switch {
	// Whatever follows these can be a secret, quoted or not.
	case strings.EqualFold(word, "password"), strings.EqualFold(word, "identified"):
		m.unsure = true
	case !m.mysql && strings.EqualFold(word, "e") && strings.HasPrefix(rest[n:], "'"):
		m.quoted(rest[n:], slashEscapes, "'?'")
	}
}

// numberLen covers decimals, exponents, separators and 0x forms, with any letters stuck to them.
func numberLen(s string) int {
	hex := len(s) > 1 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X')
	n := 1
	for n < len(s) {
		sign := (s[n] == '+' || s[n] == '-') && (s[n-1] == 'e' || s[n-1] == 'E') && !hex && n+1 < len(s) && isDigit(s[n+1])
		if !sign && s[n] != '.' && (s[n] == '$' || !isWordByte(s[n])) {
			break
		}
		n++
	}
	return n
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// isWordByte covers what may continue an unquoted name; both engines allow any non-ASCII byte.
func isWordByte(c byte) bool {
	return c == '_' || c == '$' || c >= 0x80 || isDigit(c) || (c|0x20 >= 'a' && c|0x20 <= 'z')
}

// MaskStatement hides the literals and comments of a PostgreSQL statement before it is stored or shown.
func MaskStatement(s string) string {
	return maskSQL(maskKnown(s), dbviewer.DialectPostgres)
}
