// Package nginxconf converts nginx configuration text into config file documents. It only reads text.
package nginxconf

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Limits bound what a hostile or oversized configuration can cost.
type Limits struct {
	MaxBytes        int
	MaxFiles        int
	MaxIncludeDepth int
	MaxBlockDepth   int
}

// LimitsFromEnv reads the caps, keeping the default for unset or non positive values.
func LimitsFromEnv(lookup func(string) (string, bool)) Limits {
	// ref: f5a0fde87d86
	read := func(name string, def int) int {
		if v, ok := lookup(name); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
				return n
			}
		}
		return def
	}
	return Limits{
		MaxBytes:        read("APP_PROXY_IMPORT_MAX_BYTES", 4<<20),
		MaxFiles:        read("APP_PROXY_IMPORT_MAX_FILES", 200),
		MaxIncludeDepth: read("APP_PROXY_IMPORT_MAX_INCLUDE_DEPTH", 10),
		MaxBlockDepth:   read("APP_PROXY_IMPORT_MAX_BLOCK_DEPTH", 32),
	}
}

// directive is one parsed statement; included files are spliced in place.
type directive struct {
	name  string
	args  []string
	block []*directive
	isBlk bool
	file  string
	line  int
}

var errTooDeep = errors.New("blocks are nested too deeply")

type lexer struct {
	src  string
	pos  int
	line int
}

const (
	tokEOF = iota
	tokWord
	tokOpen
	tokClose
	tokSemi
)

func (l *lexer) next() (int, string, int, error) {
	for l.pos < len(l.src) {
		switch c := l.src[l.pos]; c {
		case '\n':
			l.line++
			l.pos++
		case ' ', '\t', '\r':
			l.pos++
		case '#':
			for l.pos < len(l.src) && l.src[l.pos] != '\n' {
				l.pos++
			}
		case '{', '}', ';':
			l.pos++
			kind := tokSemi
			switch c {
			case '{':
				kind = tokOpen
			case '}':
				kind = tokClose
			}
			return kind, "", l.line, nil
		case '"', '\'':
			return l.quoted(c)
		default:
			return l.bare()
		}
	}
	return tokEOF, "", l.line, nil
}

func (l *lexer) quoted(q byte) (int, string, int, error) {
	start := l.line
	var b strings.Builder
	for l.pos++; l.pos < len(l.src); l.pos++ {
		c := l.src[l.pos]
		switch {
		case c == '\\' && l.pos+1 < len(l.src) && (l.src[l.pos+1] == q || l.src[l.pos+1] == '\\'):
			l.pos++
			b.WriteByte(l.src[l.pos])
		case c == q:
			l.pos++
			return tokWord, b.String(), start, nil
		default:
			if c == '\n' {
				l.line++
			}
			b.WriteByte(c)
		}
	}
	return 0, "", start, fmt.Errorf("line %d: unterminated quoted string", start)
}

func (l *lexer) bare() (int, string, int, error) {
	start := l.pos
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		if c == '$' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '{' {
			// ${name} is a variable, not a block.
			if end := strings.IndexByte(l.src[l.pos:], '}'); end > 0 {
				l.pos += end + 1
				continue
			}
		}
		if strings.IndexByte(" \t\r\n;{", c) >= 0 {
			break
		}
		if c == '\\' && l.pos+1 < len(l.src) {
			l.pos++
		}
		l.pos++
	}
	return tokWord, l.src[start:l.pos], l.line, nil
}

// skipRaw consumes an embedded script block, whose text is not nginx syntax.
func (l *lexer) skipRaw() error {
	start, depth := l.line, 1
	for ; l.pos < len(l.src); l.pos++ {
		switch l.src[l.pos] {
		case '\n':
			l.line++
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				l.pos++
				return nil
			}
		}
	}
	return fmt.Errorf("line %d: unterminated script block", start)
}

func parse(file, src string, maxDepth int) ([]*directive, error) {
	l := &lexer{src: src, line: 1}
	var walk func(depth int) ([]*directive, error)
	walk = func(depth int) ([]*directive, error) {
		var out []*directive
		var words []string
		line := 0
		for {
			kind, text, at, err := l.next()
			if err != nil {
				return nil, err
			}
			if kind == tokWord {
				if len(words) == 0 {
					line = at
				}
				words = append(words, text)
				continue
			}
			if kind == tokEOF || kind == tokClose {
				if len(words) > 0 {
					return nil, fmt.Errorf("line %d: directive is not terminated with ;", line)
				}
				if kind == tokEOF && depth > 0 {
					return nil, fmt.Errorf("line %d: missing }", at)
				}
				if kind == tokClose && depth == 0 {
					return nil, fmt.Errorf("line %d: unexpected }", at)
				}
				return out, nil
			}
			if len(words) == 0 {
				if kind == tokSemi {
					continue
				}
				return nil, fmt.Errorf("line %d: block without a name", at)
			}
			d := &directive{name: words[0], args: words[1:], file: file, line: line}
			words = nil
			if kind == tokOpen {
				d.isBlk = true
				switch {
				case strings.HasSuffix(d.name, "_by_lua_block"):
					err = l.skipRaw()
				case depth+1 > maxDepth:
					err = errTooDeep
				default:
					d.block, err = walk(depth + 1)
				}
				if err != nil {
					return nil, err
				}
			}
			out = append(out, d)
		}
	}
	return walk(0)
}
