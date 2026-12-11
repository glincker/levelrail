package homeimport

import "strings"

type lookupFn func(name string) (string, bool)

// expand substitutes $NAME, ${NAME} and the ${NAME:-default} family. A name
// with no value and no default is reported through miss and left as written.
// A "$$" escape is kept so the compose deploy still reads it as a literal.
func expand(s string, look lookupFn, miss func(string)) string {
	// ref: 2878f207e7ff
	if !strings.Contains(s, "$") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '$' || i+1 >= len(s) {
			b.WriteByte(s[i])
			i++
			continue
		}
		n := s[i+1]
		switch {
		case n == '$':
			b.WriteString("$$")
			i += 2
		case n == '{':
			end := matchBrace(s, i+1)
			if end < 0 {
				b.WriteString(s[i:])
				return b.String()
			}
			b.WriteString(expandBraced(s[i+2:end], look, miss))
			i = end + 1
		case isNameStart(n):
			j := i + 1
			for j < len(s) && isNameChar(s[j]) {
				j++
			}
			name := s[i+1 : j]
			if v, ok := look(name); ok {
				b.WriteString(v)
			} else {
				miss(name)
				b.WriteString(s[i:j])
			}
			i = j
		default:
			b.WriteByte('$')
			i++
		}
	}
	return b.String()
}

func matchBrace(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func expandBraced(body string, look lookupFn, miss func(string)) string {
	j := 0
	for j < len(body) && isNameChar(body[j]) {
		j++
	}
	name, rest := body[:j], body[j:]
	v, ok := look(name)
	set := ok && v != ""
	for _, op := range []string{":-", ":?", ":+", "-", "?", "+"} {
		if !strings.HasPrefix(rest, op) {
			continue
		}
		arg := rest[len(op):]
		colon := strings.HasPrefix(op, ":")
		have := ok
		if colon {
			have = set
		}
		switch op[len(op)-1] {
		case '-':
			if have {
				return v
			}
			return expand(arg, look, miss)
		case '?':
			if have {
				return v
			}
			miss(name)
			return "${" + name + "}"
		default:
			if have {
				return expand(arg, look, miss)
			}
			return ""
		}
	}
	if ok {
		return v
	}
	miss(name)
	return "${" + name + "}"
}

func isNameStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isNameChar(c byte) bool { return isNameStart(c) || (c >= '0' && c <= '9') }
