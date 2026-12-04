package ciimport

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// This is a reader for the shape of declarative Jenkinsfiles, not a Groovy
// interpreter: it splits text into statements and blocks and evaluates nothing.

type tokKind int

const (
	tokWord tokKind = iota
	tokString
	tokPunct
	tokNewline
)

type gtok struct {
	kind tokKind
	text string
	// interp marks a double quoted string, which Groovy interpolates.
	interp bool
	line   int
}

type stmt struct {
	name  string
	line  int
	args  []gtok
	block []stmt
	body  bool
}

type syntaxError struct {
	line int
	msg  string
}

func (e *syntaxError) Error() string { return fmt.Sprintf("line %d: %s", e.line, e.msg) }

func lexGroovy(src string, maxTokens int) ([]gtok, error) {
	// ref: 976115af999d
	rs := []rune(strings.ReplaceAll(src, "\r\n", "\n"))
	var out []gtok
	line := 1
	at := func(i int) rune {
		if i < len(rs) {
			return rs[i]
		}
		return 0
	}
	for i := 0; i < len(rs); {
		if len(out) > maxTokens {
			return nil, &syntaxError{line, "too many tokens"}
		}
		r := rs[i]
		switch {
		case r == '\n':
			out = append(out, gtok{kind: tokNewline, line: line})
			line++
			i++
		case unicode.IsSpace(r) || r == ';':
			if r == ';' {
				out = append(out, gtok{kind: tokNewline, line: line})
			}
			i++
		case r == '/' && at(i+1) == '/':
			for i < len(rs) && rs[i] != '\n' {
				i++
			}
		case r == '/' && at(i+1) == '*':
			for i += 2; i < len(rs) && (rs[i] != '*' || at(i+1) != '/'); i++ {
				if rs[i] == '\n' {
					line++
				}
			}
			if i >= len(rs) {
				return nil, &syntaxError{line, "unterminated comment"}
			}
			i += 2
		case r == '\'' || r == '"':
			t, next, lines, err := lexString(rs, i)
			if err != nil {
				return nil, &syntaxError{line, err.Error()}
			}
			t.line = line
			out = append(out, t)
			line += lines
			i = next
		case unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_@$", r):
			j := i
			for j < len(rs) && (unicode.IsLetter(rs[j]) || unicode.IsDigit(rs[j]) || strings.ContainsRune("_@$.", rs[j])) {
				j++
			}
			out = append(out, gtok{kind: tokWord, text: string(rs[i:j]), line: line})
			i = j
		default:
			out = append(out, gtok{kind: tokPunct, text: string(r), line: line})
			i++
		}
	}
	return out, nil
}

func lexString(rs []rune, i int) (gtok, int, int, error) {
	q := rs[i]
	triple := i+2 < len(rs) && rs[i+1] == q && rs[i+2] == q
	width := 1
	if triple {
		width = 3
	}
	var b strings.Builder
	lines := 0
	for j := i + width; j < len(rs); j++ {
		switch r := rs[j]; {
		case r == '\\' && j+1 < len(rs):
			j++
			switch n := rs[j]; n {
			case 'n':
				b.WriteRune('\n')
			case 't':
				b.WriteRune('\t')
			case '\n':
				lines++
			case '$':
				// kept escaped so interpolation leaves it alone.
				if q == '"' {
					b.WriteString(`\$`)
				} else {
					b.WriteString("$")
				}
			case '\\', '\'', '"':
				b.WriteRune(n)
			default:
				b.WriteRune('\\')
				b.WriteRune(n)
			}
		case r == q && (!triple || j+2 < len(rs) && rs[j+1] == q && rs[j+2] == q):
			return gtok{kind: tokString, text: b.String(), interp: q == '"'}, j + width, lines, nil
		case r == '\n' && !triple:
			return gtok{}, 0, 0, errors.New("unterminated string")
		default:
			if r == '\n' {
				lines++
			}
			b.WriteRune(r)
		}
	}
	return gtok{}, 0, 0, errors.New("unterminated string")
}

type gparser struct {
	toks     []gtok
	pos      int
	maxDepth int
}

// block reads statements until the closing brace, or the end at depth 0.
func (p *gparser) block(depth int) ([]stmt, error) {
	var out []stmt
	for p.pos < len(p.toks) {
		t := p.toks[p.pos]
		switch {
		case t.kind == tokNewline:
			p.pos++
		case t.kind == tokPunct && t.text == "}":
			if depth == 0 {
				return nil, &syntaxError{t.line, "unexpected }"}
			}
			p.pos++
			return out, nil
		default:
			s, err := p.statement(depth)
			if err != nil {
				return nil, err
			}
			out = append(out, s)
		}
	}
	if depth > 0 {
		return nil, &syntaxError{p.toks[len(p.toks)-1].line, "missing }"}
	}
	return out, nil
}

func (p *gparser) statement(depth int) (stmt, error) {
	first := p.toks[p.pos]
	s := stmt{line: first.line}
	if first.kind == tokWord {
		s.name = first.text
		p.pos++
	}
	nest := 0
	for p.pos < len(p.toks) {
		t := p.toks[p.pos]
		if t.kind == tokNewline {
			if nest > 0 {
				p.pos++
				continue
			}
			return s, nil
		}
		if t.kind == tokPunct {
			switch t.text {
			case "(", "[":
				nest++
			case ")", "]":
				nest--
			case "}":
				if nest <= 0 {
					return s, nil
				}
			case "{":
				if depth+1 > p.maxDepth {
					return s, &syntaxError{t.line, fmt.Sprintf("nested deeper than %d blocks", p.maxDepth)}
				}
				p.pos++
				inner, err := p.block(depth + 1)
				if err != nil {
					return s, err
				}
				if nest > 0 {
					// a closure used as an argument has no static meaning.
					s.args = append(s.args, gtok{kind: tokWord, text: "{}", line: t.line})
					continue
				}
				s.block, s.body = inner, true
				return s, nil
			}
		}
		s.args = append(s.args, t)
		p.pos++
	}
	return s, nil
}

func parseGroovy(src string, l Limits) ([]stmt, error) {
	toks, err := lexGroovy(src, l.MaxNodes)
	if err != nil {
		return nil, err
	}
	p := &gparser{toks: toks, maxDepth: l.MaxDepth}
	return p.block(0)
}

// callArgs reads `(a, k: v)` or `a, k: v`. Unnamed values use the key "".
// ok is false when any value is not a single literal or word.
func callArgs(s stmt) (map[string]gtok, bool) {
	a := s.args
	if len(a) >= 2 && a[0].text == "(" && a[len(a)-1].text == ")" {
		a = a[1 : len(a)-1]
	}
	out := map[string]gtok{}
	for len(a) > 0 {
		key := ""
		if len(a) >= 2 && a[0].kind == tokWord && a[1].kind == tokPunct && a[1].text == ":" {
			key, a = a[0].text, a[2:]
		}
		if len(a) == 0 || a[0].kind == tokPunct {
			return out, false
		}
		if _, dup := out[key]; dup {
			return out, false
		}
		out[key], a = a[0], a[1:]
		if len(a) > 0 {
			if a[0].text != "," {
				return out, false
			}
			a = a[1:]
		}
	}
	return out, true
}

// single returns the only string argument of s, unnamed or under key.
func single(s stmt, key string) (gtok, bool) {
	args, ok := callArgs(s)
	if !ok || len(args) != 1 {
		return gtok{}, false
	}
	t, found := args[""]
	if !found {
		t, found = args[key]
	}
	return t, found && t.kind == tokString
}
