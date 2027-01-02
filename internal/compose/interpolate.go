package compose

import (
	"fmt"
	"slices"
	"strings"
)

// dollarSentinel holds a "$$" escape through the SERVICE_ pass, so the
// literal "$" it stands for is never re-read as the start of a token.
const dollarSentinel = "\x00$\x00"

// unsetVarFormat is parsed back by InterpolateDeclared to name a missing variable.
const unsetVarFormat = "variable %s is not set, left as written"

func unescapeDollar(s string) string {
	if !strings.Contains(s, dollarSentinel) {
		return s
	}
	return strings.ReplaceAll(s, dollarSentinel, "$")
}

// interpolateValue expands ${VAR}, ${VAR:-d}, ${VAR-d}, ${VAR:?msg},
// ${VAR?msg}, ${VAR:+alt}, ${VAR+alt} and the "$$" escape. SERVICE_ tokens
// pass through byte for byte for the magic-var pass. An unset plain ${VAR}
// stays as written (the container shell may own it) and is warned about.
// Messages carry names only, never values.
func interpolateValue(s string, vars map[string]string, warn func(string)) (string, error) {
	return interpolation{vars: vars, warn: warn}.run(s)
}

// Caps keep a hostile compose body from pinning a core or the stack: each
// nesting level rescans its operand, so work grows with depth times length.
const (
	maxInterpolationDepth = 16
	maxInterpolatedLen    = 64 << 10
)

// interpolation is one pass over one compose value.
type interpolation struct {
	vars map[string]string
	warn func(string)
	// used is told every variable the pass reads and whether its value was written out.
	used func(name string, wrote bool)
	// keepBare is for command and entrypoint, where a bare $NAME belongs to the
	// container shell and a filled value would be re-parsed by it.
	keepBare bool
}

func (in interpolation) run(s string) (string, error) {
	switch {
	case len(s) > maxInterpolatedLen:
		return "", fmt.Errorf("value is longer than the %d byte interpolation limit", maxInterpolatedLen)
	// A NUL would collide with dollarSentinel and can hide a reference.
	case strings.ContainsRune(s, 0):
		return "", fmt.Errorf("value contains a NUL byte")
	// Untaken branches count too, so nothing past the limit is ever accepted.
	case nestingDepth(s) > maxInterpolationDepth:
		return "", fmt.Errorf("${...} nesting is deeper than the limit of %d", maxInterpolationDepth)
	}
	return in.expand(s)
}

func nestingDepth(s string) int {
	depth, deepest := 0, 0
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '}' && depth > 0:
			depth--
		case s[i] != '$' || i+1 >= len(s):
		case s[i+1] == '$':
			i++
		case s[i+1] == '{':
			depth++
			deepest = max(deepest, depth)
			i++
		}
	}
	return deepest
}

// lookup reads name for the operator text rest, which decides whether a set value is written out.
func (in interpolation) lookup(name, rest string) (string, bool) {
	val, set := in.vars[name]
	if in.used != nil {
		op := strings.TrimPrefix(rest, ":")
		in.used(name, val != "" && (rest == "" || op != "" && (op[0] == '-' || op[0] == '?')))
	}
	return val, set
}

func (in interpolation) expand(s string) (string, error) {
	if !strings.Contains(s, "$") {
		return s, nil
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '$' || i+1 >= len(s) {
			b.WriteByte(s[i])
			i++
			continue
		}
		if s[i+1] == '$' {
			b.WriteString(dollarSentinel)
			i += 2
			continue
		}
		if s[i+1] != '{' {
			name := bareVarName(s[i+1:])
			if name == "" || in.keepBare {
				b.WriteByte(s[i])
				i++
				continue
			}
			out, set := in.lookup(name, "")
			if !set {
				// No warning, so strict mode accepts it: a bare name usually belongs to the container shell.
				out = s[i : i+1+len(name)]
			}
			b.WriteString(out)
			if b.Len() > maxInterpolatedLen {
				return "", fmt.Errorf("variable %s: expanded value is longer than the %d byte limit", name, maxInterpolatedLen)
			}
			i += 1 + len(name)
			continue
		}
		end, ok := closingBrace(s, i+2)
		name, rest := splitVarName(s[i+2 : end])
		if !ok || name == "" || strings.HasPrefix(name, "SERVICE_") {
			cut := strings.IndexByte(s[i:], '}')
			if cut < 0 {
				b.WriteString(s[i:])
				return b.String(), nil
			}
			b.WriteString(s[i : i+cut+1])
			i += cut + 1
			continue
		}
		out, err := in.variable(name, rest)
		if err != nil {
			return "", err
		}
		b.WriteString(out)
		if b.Len() > maxInterpolatedLen {
			return "", fmt.Errorf("variable %s: expanded value is longer than the %d byte limit", name, maxInterpolatedLen)
		}
		i = end + 1
	}
	return b.String(), nil
}

// closingBrace finds the } closing a ${ whose body starts at from, counting nested ${.
func closingBrace(s string, from int) (int, bool) {
	depth := 1
	for j := from; j < len(s); j++ {
		switch {
		case s[j] == '$' && j+1 < len(s) && s[j+1] == '{':
			depth++
			j++
		case s[j] == '}':
			depth--
			if depth == 0 {
				return j, true
			}
		}
	}
	return len(s), false
}

func splitVarName(body string) (name, rest string) {
	n := 0
	for n < len(body) {
		c := body[n]
		if c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (n > 0 && c >= '0' && c <= '9') {
			n++
			continue
		}
		break
	}
	return body[:n], body[n:]
}

// bareVarName is the NAME of a $NAME reference starting s, "" when s holds
// none or a SERVICE_ token the magic-var pass owns.
func bareVarName(s string) string {
	name, _ := splitVarName(s)
	if strings.HasPrefix(name, "SERVICE_") {
		return ""
	}
	return name
}

func (in interpolation) variable(name, rest string) (string, error) {
	val, set := in.lookup(name, rest)
	nonEmpty := set && val != ""
	if rest == "" {
		if set {
			return val, nil
		}
		in.warn(fmt.Sprintf(unsetVarFormat, name))
		return "${" + name + "}", nil
	}
	op, arg := rest[:1], rest[1:]
	colon := false
	if op == ":" && len(arg) > 0 {
		colon, op, arg = true, arg[:1], arg[1:]
	}
	present := set
	if colon {
		present = nonEmpty
	}
	switch op {
	case "-":
		if present {
			return val, nil
		}
		return in.expand(arg)
	case "+":
		if present {
			return in.expand(arg)
		}
		return "", nil
	case "?":
		if present {
			return val, nil
		}
		if arg == "" {
			return "", fmt.Errorf("required variable %s is missing a value", name)
		}
		return "", fmt.Errorf("required variable %s is missing a value: %s", name, arg)
	}
	// Unknown operator: not a form we own, so leave it for the container.
	return "${" + name + rest + "}", nil
}

// VarRefs lists the variables the $NAME and ${...} forms in s read, nested defaults included, in order and
// without repeats. SERVICE_ tokens and "$$" escapes are not variables.
func VarRefs(s string) []string {
	return varRefs(s, nil, 0)
}

func varRefs(s string, out []string, depth int) []string {
	if depth > maxInterpolationDepth {
		return out
	}
	for i := 0; i+1 < len(s); {
		switch {
		case s[i] == '$' && s[i+1] == '$':
			i += 2
			continue
		case s[i] != '$':
			i++
			continue
		case s[i+1] != '{':
			name := bareVarName(s[i+1:])
			if name != "" && !slices.Contains(out, name) {
				out = append(out, name)
			}
			i += 1 + len(name)
			continue
		}
		end, ok := closingBrace(s, i+2)
		name, rest := splitVarName(s[i+2 : end])
		if !ok || name == "" || strings.HasPrefix(name, "SERVICE_") {
			i += 2
			continue
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
		out = varRefs(rest, out, depth+1)
		i = end + 1
	}
	return out
}
