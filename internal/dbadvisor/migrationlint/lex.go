package migrationlint

import "strings"

type tokKind int

const (
	tokWord tokKind = iota
	tokIdent
	tokString
	tokNumber
	tokPunct
)

type token struct {
	kind tokKind
	// val is lowercased for words, unquoted for identifiers, empty for strings.
	val  string
	line int
}

type statement struct {
	toks []token
	line int
	// overflow marks a statement longer than maxStatementTokens; its tail was dropped.
	overflow bool
}

// maxStatementTokens bounds the memory one statement can hold.
const maxStatementTokens = 50_000

type lexer struct {
	src          string
	pos, line    int
	mysql        bool
	cur          []token
	overflow     bool
	visit        func(statement) bool
	stopped      bool
	execComment  int // line of an open MySQL executable comment, 0 when none
	copyEnd      int // offset of the next COPY data terminator, -1 when none is left
	unterminated int // line of an unclosed comment or quote, 0 when none
	copyOpen     int // line of a COPY FROM stdin without a data terminator, 0 when none
}

// lex splits SQL into statements and hands each to visit until it returns false. Comment and quoted
// content never becomes a word token.
func lex(src, dialect string, visit func(statement) bool) *lexer {
	// ref: ee04d3f3622c
	l := &lexer{src: src, line: 1, mysql: dialect == DialectMySQL, visit: visit}
	for l.pos < len(l.src) && !l.stopped {
		l.step()
	}
	l.flush()
	if l.execComment > 0 && l.unterminated == 0 {
		l.unterminated = l.execComment
	}
	return l
}

func (l *lexer) peek(off int) byte {
	if l.pos+off < len(l.src) {
		return l.src[l.pos+off]
	}
	return 0
}

// advance moves to end, counting the newlines passed.
func (l *lexer) advance(end int) {
	if end > len(l.src) {
		end = len(l.src)
	}
	l.line += strings.Count(l.src[l.pos:end], "\n")
	l.pos = end
}

func (l *lexer) skipLine() {
	if i := strings.IndexByte(l.src[l.pos:], '\n'); i >= 0 {
		l.advance(l.pos + i + 1)
		return
	}
	l.pos = len(l.src)
}

func (l *lexer) emit(k tokKind, val string, line int) {
	if len(l.cur) >= maxStatementTokens {
		l.overflow = true
		return
	}
	l.cur = append(l.cur, token{kind: k, val: val, line: line})
}

func (l *lexer) flush() {
	if len(l.cur) > 0 && !l.stopped {
		l.stopped = !l.visit(statement{toks: l.cur, line: l.cur[0].line, overflow: l.overflow})
	}
	l.cur, l.overflow = l.cur[:0], false
}

func (l *lexer) open(line int) {
	if l.unterminated == 0 {
		l.unterminated = line
	}
	l.advance(len(l.src))
}

func (l *lexer) step() {
	c := l.src[l.pos]
	switch {
	case c == '\n' || c == ' ' || c == '\t' || c == '\r' || c == '\f':
		l.advance(l.pos + 1)
	case c == '-' && l.peek(1) == '-', c == '#' && l.mysql:
		l.skipLine()
	case c == '/' && l.peek(1) == '*':
		if !l.openExecComment() {
			l.blockComment()
		}
	case c == '*' && l.peek(1) == '/' && l.execComment > 0:
		l.execComment = 0
		l.pos += 2
	case c == '\\' && len(l.cur) == 0:
		l.skipLine() // psql meta command
	case c == '\'':
		l.quoted('\'', tokString, l.mysql || l.afterEscapePrefix())
	case c == '"' && l.mysql:
		l.quoted('"', tokString, true)
	case c == '"' || c == '`':
		l.quoted(c, tokIdent, false)
	case c == '$' && l.dollarQuote():
	case c == ';':
		l.advance(l.pos + 1)
		copyData, line := isCopyFromStdin(l.cur), l.line
		l.flush()
		if copyData {
			l.skipCopyData(line)
		}
	case isWordStart(c):
		end := l.pos + 1
		for end < len(l.src) && (isWordStart(l.src[end]) || isDigit(l.src[end]) || l.src[end] == '$') {
			end++
		}
		l.emit(tokWord, strings.ToLower(l.src[l.pos:end]), l.line)
		l.pos = end
	case isDigit(c):
		end := l.pos + 1
		for end < len(l.src) && (isDigit(l.src[end]) || l.src[end] == '.') {
			end++
		}
		l.emit(tokNumber, l.src[l.pos:end], l.line)
		l.pos = end
	default:
		l.emit(tokPunct, l.src[l.pos:l.pos+1], l.line)
		l.pos++
	}
}

// openExecComment steps into a MySQL "/*!" or MariaDB "/*M!" comment, whose body the server runs.
func (l *lexer) openExecComment() bool {
	if !l.mysql {
		return false
	}
	n := 3
	if l.peek(2) == 'M' {
		n = 4
	}
	if l.peek(n-1) != '!' {
		return false
	}
	l.execComment = l.line
	l.pos += n
	for l.pos < len(l.src) && isDigit(l.src[l.pos]) {
		l.pos++
	}
	return true
}

// afterEscapePrefix reports an E'...' literal, where backslash escapes the quote.
func (l *lexer) afterEscapePrefix() bool {
	if l.pos == 0 || (l.src[l.pos-1] != 'e' && l.src[l.pos-1] != 'E') {
		return false
	}
	n := len(l.cur)
	if n == 0 || l.cur[n-1].val != "e" {
		return false
	}
	l.cur = l.cur[:n-1]
	return true
}

func (l *lexer) blockComment() {
	start, depth, i := l.line, 1, l.pos+2
	for i < len(l.src) && depth > 0 {
		switch {
		case strings.HasPrefix(l.src[i:], "*/"):
			depth--
			i += 2
		case !l.mysql && strings.HasPrefix(l.src[i:], "/*"):
			depth++
			i += 2
		default:
			i++
		}
	}
	if depth > 0 {
		l.open(start)
		return
	}
	l.advance(i)
}

func (l *lexer) quoted(q byte, kind tokKind, backslash bool) {
	start := l.line
	for i := l.pos + 1; i < len(l.src); i++ {
		switch {
		case backslash && l.src[i] == '\\':
			i++
		case l.src[i] == q && i+1 < len(l.src) && l.src[i+1] == q:
			i++
		case l.src[i] == q:
			val := ""
			if kind == tokIdent {
				val = strings.ReplaceAll(l.src[l.pos+1:i], string([]byte{q, q}), string(q))
			}
			l.emit(kind, val, start)
			l.advance(i + 1)
			return
		}
	}
	l.open(start)
}

func (l *lexer) dollarQuote() bool {
	i := l.pos + 1
	if i < len(l.src) && isDigit(l.src[i]) {
		return false
	}
	for i < len(l.src) && (isWordStart(l.src[i]) || isDigit(l.src[i])) {
		i++
	}
	if i >= len(l.src) || l.src[i] != '$' {
		return false
	}
	tag := l.src[l.pos : i+1]
	start := l.line
	end := strings.Index(l.src[i+1:], tag)
	if end < 0 {
		l.open(start)
		return true
	}
	l.emit(tokString, "", start)
	l.advance(i + 1 + end + len(tag))
	return true
}

func isCopyFromStdin(toks []token) bool {
	if len(toks) == 0 || toks[0].val != "copy" {
		return false
	}
	for i := 1; i < len(toks); i++ {
		if toks[i].val == "stdin" && toks[i-1].val == "from" {
			return true
		}
	}
	return false
}

// skipCopyData drops pg_dump data rows up to the "\." terminator. Without one, or with more text on
// the COPY line (an inline -c string), nothing is skipped so later statements are still checked.
func (l *lexer) skipCopyData(line int) {
	rest := l.src[l.pos:]
	nl := strings.IndexByte(rest, '\n')
	if nl >= 0 && strings.TrimSpace(rest[:nl]) == "" {
		if end := l.copyTerminator(l.pos + nl); end >= 0 {
			l.advance(end)
			l.skipLine()
			return
		}
	}
	if l.copyOpen == 0 {
		l.copyOpen = line
	}
}

// copyTerminator finds the next line that is exactly "\.", remembering the answer to stay linear.
func (l *lexer) copyTerminator(from int) int {
	if l.copyEnd < 0 {
		return -1
	}
	if l.copyEnd > from {
		return l.copyEnd
	}
	for i := from; ; {
		j := strings.Index(l.src[i:], "\n\\.")
		if j < 0 {
			l.copyEnd = -1
			return -1
		}
		at := i + j + 1
		after := l.src[at+2:]
		if after == "" || after[0] == '\n' || strings.HasPrefix(after, "\r\n") || after == "\r" {
			l.copyEnd = at
			return at
		}
		i = at
	}
}

func isWordStart(c byte) bool {
	return c == '_' || c >= 0x80 || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
