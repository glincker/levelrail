package migrationlint

import (
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
)

// Modes for the deploy check.
const (
	ModeOff   = "off"
	ModeWarn  = "warn"
	ModeBlock = "block"
)

// ErrBlocked marks a deploy refused by the check in block mode.
var ErrBlocked = errors.New("migration safety check blocked the deploy")

// InlineSQL is SQL written directly in a shell command, for example psql -c "...".
type InlineSQL struct {
	Dialect string
	SQL     string
}

// maxShellDepth bounds how many nested "sh -c" layers are opened.
const maxShellDepth = 3

// ExtractInline returns the SQL passed inline to psql, mysql or mariadb, also inside "sh -c", "su -c" and
// eval. SQL in files, heredocs, pipes or migration tools is not visible in the command and is not returned.
func ExtractInline(command string) []InlineSQL {
	// ref: 3a7309e0d5ee
	return extractInline(command, 0)
}

func extractInline(command string, depth int) []InlineSQL {
	var out []InlineSQL
	for _, words := range shellSegments(command) {
		dialect, shell := "", false
		for i := 0; i < len(words); i++ {
			w := words[i]
			if dialect == "" {
				switch path.Base(w) {
				case "psql":
					dialect = DialectPostgres
				case "mysql", "mariadb":
					dialect = DialectMySQL
				case "sh", "bash", "zsh", "dash", "ash", "su", "runuser":
					shell = true
				case "eval":
					if depth < maxShellDepth {
						out = append(out, extractInline(strings.Join(words[i+1:], " "), depth+1)...)
						i = len(words)
					}
				default:
					script, ok := "", false
					switch {
					case !shell:
					case strings.HasPrefix(w, "--command="):
						script, ok = strings.TrimPrefix(w, "--command="), true
					case (isShellScriptFlag(w) || w == "--command") && i+1 < len(words):
						i++
						script, ok = words[i], true
					}
					if ok && depth < maxShellDepth {
						out = append(out, extractInline(script, depth+1)...)
						shell = false
					}
				}
				continue
			}
			long := "--command="
			if dialect == DialectMySQL {
				long = "--execute="
			}
			switch {
			case strings.HasPrefix(w, long):
				out = append(out, InlineSQL{dialect, strings.TrimPrefix(w, long)})
			case (w == strings.TrimSuffix(long, "=") || isSQLFlag(dialect, w)) && i+1 < len(words):
				i++
				out = append(out, InlineSQL{dialect, words[i]})
			}
		}
	}
	return out
}

// isShellScriptFlag matches -c and clusters such as -lc or -euc.
func isShellScriptFlag(w string) bool {
	return len(w) > 1 && w[0] == '-' && w[1] != '-' && strings.HasSuffix(w, "c")
}

// JoinArgv quotes an argv into one command string so the check reads each argument as written.
func JoinArgv(argv []string) string {
	quoted := make([]string, len(argv))
	for i, a := range argv {
		quoted[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(quoted, " ")
}

func isSQLFlag(dialect, w string) bool {
	if dialect == DialectMySQL {
		return w == "-e" || w == "-Be" || w == "-Ne" || w == "-BNe" || w == "-NBe"
	}
	if len(w) < 2 || w[0] != '-' || w[len(w)-1] != 'c' {
		return false
	}
	return strings.Trim(w[1:len(w)-1], "aAbeEHnqsStxX1") == ""
}

// shellSegments splits a command into words per simple command, honouring quotes.
func shellSegments(s string) [][]string {
	var segs [][]string
	var words []string
	var b strings.Builder
	inWord := false
	endWord := func() {
		if inWord {
			words = append(words, b.String())
		}
		b.Reset()
		inWord = false
	}
	endSeg := func() {
		endWord()
		if len(words) > 0 {
			segs = append(segs, words)
		}
		words = nil
	}
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote == '\'' && c != '\'':
			b.WriteByte(c)
		case quote != 0 && c == quote:
			quote = 0
		case c == '\\' && i+1 < len(s) && (quote == 0 || strings.IndexByte("\"\\$`\n", s[i+1]) >= 0):
			i++
			if s[i] != '\n' {
				b.WriteByte(s[i])
				inWord = true
			}
		case quote != 0:
			b.WriteByte(c)
		case c == '$' && i+1 < len(s) && s[i+1] == '\'':
			i = ansiC(s, i+2, &b)
			inWord = true
		case c == '$' && i+1 < len(s) && s[i+1] == '"':
			// A localised string is read like a double quoted one.
		case c == '\'' || c == '"':
			quote, inWord = c, true
		case c == ' ' || c == '\t' || c == '\r':
			endWord()
		case c == ';' || c == '&' || c == '|' || c == '\n' || c == '(' || c == ')':
			endSeg()
		default:
			b.WriteByte(c)
			inWord = true
		}
	}
	endSeg()
	return segs
}

var ansiEscapes = map[byte]byte{'a': '\a', 'b': '\b', 'e': 0x1b, 'E': 0x1b, 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t', 'v': '\v', '\\': '\\', '\'': '\'', '"': '"', '?': '?'}

// ansiC decodes a bash $'...' string starting at i and returns the index of its closing quote.
func ansiC(s string, i int, b *strings.Builder) int {
	for ; i < len(s) && s[i] != '\''; i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		c := s[i]
		if v, ok := ansiEscapes[c]; ok {
			b.WriteByte(v)
			continue
		}
		base, start, width := 16, i+1, 0
		switch {
		case c == 'x':
			width = 2
		case c == 'u':
			width = 4
		case c == 'U':
			width = 8
		case c >= '0' && c <= '7':
			base, start, width = 8, i, 3
		default:
			b.WriteByte('\\')
			b.WriteByte(c)
			continue
		}
		end := start
		for end < len(s) && end < start+width && digitValue(s[end]) < base {
			end++
		}
		n, err := strconv.ParseUint(s[start:end], base, 32)
		if err != nil {
			b.WriteByte('\\')
			b.WriteByte(c)
			continue
		}
		if c == 'u' || c == 'U' {
			b.WriteRune(rune(n)) //nolint:gosec // an out of range value becomes the replacement rune
		} else {
			b.WriteByte(byte(n)) //nolint:gosec // bash keeps the low byte
		}
		i = end - 1
	}
	return i
}

func digitValue(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return 16
}

// LintCommand lints the inline SQL of a shell command, stopping after maxFindings; 0 means no cap.
func LintCommand(command string, maxFindings int) Result {
	var out Result
	for _, in := range ExtractInline(command) {
		left := 0
		if maxFindings > 0 {
			if left = maxFindings - len(out.Findings); left <= 0 {
				out.Truncated = true
				break
			}
		}
		res, err := Lint(in.SQL, in.Dialect, left)
		if err == nil {
			out.Findings = append(out.Findings, res.Findings...)
			out.Truncated = out.Truncated || res.Truncated
		}
	}
	return out
}

// Summary is a one line count of the findings by kind, empty when there are none.
func Summary(res Result) string {
	if len(res.Findings) == 0 {
		return ""
	}
	var kinds []string
	seen := map[string]bool{}
	for _, f := range res.Findings {
		if !seen[f.Kind] {
			seen[f.Kind] = true
			kinds = append(kinds, f.Kind)
		}
	}
	more := ""
	if res.Truncated {
		more = "+"
	}
	return fmt.Sprintf("migration check: %d%s finding(s): %s", len(res.Findings), more, strings.Join(kinds, ", "))
}

// Report renders the findings as plain text.
func Report(res Result) string {
	var b strings.Builder
	for _, f := range res.Findings {
		fmt.Fprintf(&b, "[%s] %s %s: %s\n  safer: %s\n", f.Severity, f.Kind, f.Object, f.Message, f.Safer)
	}
	if res.Truncated {
		b.WriteString("more findings not shown\n")
	}
	return b.String()
}

// CheckCommand applies the deploy mode to a pre-deploy command. notice is text to show with the
// hook run; err wraps ErrBlocked only in block mode with findings.
func CheckCommand(mode, command string, maxFindings int) (notice string, err error) {
	if mode == ModeOff {
		return "", nil
	}
	res := LintCommand(command, maxFindings)
	if len(res.Findings) == 0 {
		return "", nil
	}
	notice = Summary(res) + "\n" + Report(res)
	if mode == ModeBlock {
		return notice, fmt.Errorf("%w: %s", ErrBlocked, Summary(res))
	}
	return notice, nil
}
