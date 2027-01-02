package termrec

import (
	"bytes"
	"regexp"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/secretmask"
)

// lineCap forces out a line that never ends, such as a full screen program's redraws.
const lineCap = 64 << 10

type maskPatterns struct {
	ansiSequence, keyBegin, keyEnd, keyBody *regexp.Regexp
}

// patterns compiles on the first recorded line, so startup pays nothing. A private key arrives
// one line at a time, so its body is recognised by what follows the header.
var patterns = sync.OnceValue(func() maskPatterns {
	return maskPatterns{
		ansiSequence: regexp.MustCompile("\x1b(?:\\][^\x07\x1b]*(?:\x07|\x1b\\\\)?|\\[[0-?]*[ -/]*[@-~]|[PX^_][^\x1b]*(?:\x1b\\\\)?|[ -/]*[0-~])|[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]"),
		keyBegin:     regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`),
		keyEnd:       regexp.MustCompile(`-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`),
		// Base64 behind an optional line number, quote or diff mark, a long base64 run, or an armor header.
		keyBody: regexp.MustCompile(`^[\s\d:|>+"'*-]*[A-Za-z0-9+/=]*(?:\\n)?["',;\s]*$|[A-Za-z0-9+/=]{40,}|^\s*(?:Proc-Type|DEK-Info|Version|Comment|Hash|Charset): `),
	}
})

// masker turns raw terminal output into masked text, in whole lines. It is not safe for concurrent use.
type masker struct {
	raw    []byte
	out    strings.Builder
	w      *secretmask.Writer
	reg    *secretmask.Registry
	masked int
	inKey  bool
}

func newMasker(reg *secretmask.Registry) *masker {
	m := &masker{reg: reg}
	m.w = secretmask.NewWriterFor(&m.out, reg)
	return m
}

// write takes raw output and returns the masked lines that are ready.
func (m *masker) write(p []byte) string {
	m.raw = append(m.raw, p...)
	end := bytes.LastIndexByte(m.raw, '\n') + 1
	if len(m.raw)-end >= lineCap {
		end = len(m.raw)
	}
	if end > 0 {
		_, _ = m.w.Write(m.raw[:end])
		m.raw = append(m.raw[:0], m.raw[end:]...)
	}
	return m.drain(false)
}

// finish returns what is left. A session stopped early (clean false) drops a tail that begins a secret.
func (m *masker) finish(clean bool) string {
	_, _ = m.w.Write(m.raw)
	m.raw = nil
	if clean {
		_ = m.w.Flush()
	} else {
		_ = m.w.Cut()
	}
	return m.drain(true)
}

// drain releases the complete lines the writer has let go of.
func (m *masker) drain(all bool) string {
	s := m.out.String()
	end := strings.LastIndexByte(s, '\n') + 1
	if all || len(s)-end >= lineCap {
		end = len(s)
	}
	if end == 0 {
		return ""
	}
	m.out.Reset()
	m.out.WriteString(s[end:])

	var b strings.Builder
	for _, line := range strings.SplitAfter(s[:end], "\n") {
		if line == "" {
			continue
		}
		safe := m.redact(line)
		m.masked += strings.Count(safe, secretmask.Marker)
		b.WriteString(safe)
	}
	return b.String()
}

// redact applies the shape rules, then drops the whole line when a secret shows only once
// the escape codes between its characters are removed.
func (m *masker) redact(line string) string {
	body := strings.TrimRight(line, "\r\n")
	eol := line[len(body):]
	if m.privateKeyLine(patterns().ansiSequence.ReplaceAllString(body, "")) {
		return secretmask.Marker + eol
	}
	body = secretmask.RedactText(body)
	plain := patterns().ansiSequence.ReplaceAllString(body, "")
	if plain != body && (m.reg.Mask(plain) != plain || secretmask.RedactText(plain) != plain) {
		return secretmask.Marker + eol
	}
	return body + eol
}

// privateKeyLine reports whether plain continues a private key begun on an earlier line. Text that
// cannot be part of a key ends it, so a lone header does not hide the rest of the session.
func (m *masker) privateKeyLine(plain string) bool {
	begin, end := lastMatch(patterns().keyBegin, plain), lastMatch(patterns().keyEnd, plain)
	inside := m.inKey && (end >= 0 || (begin < 0 && patterns().keyBody.MatchString(plain)))
	m.inKey = begin > end || (inside && end < 0)
	return inside
}

func lastMatch(re *regexp.Regexp, s string) int {
	all := re.FindAllStringIndex(s, -1)
	if len(all) == 0 {
		return -1
	}
	return all[len(all)-1][0]
}
