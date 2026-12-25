// Package caddyconf converts a Caddyfile into config file documents. It only
// reads the one file it is given and never opens files that file names.
package caddyconf

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/glincker/levelrail/internal/nginxconf"
)

type token struct {
	text   string
	quoted bool
	line   int
}

func (t token) is(s string) bool { return !t.quoted && t.text == s }

type directive struct {
	name  string
	args  []string
	block []*directive
	line  int
}

// readSource reads a Caddyfile, or the Caddyfile of a directory, up to the byte cap.
func readSource(target string, limit int) (name, text string, err error) {
	// ref: 19aef74c6115
	info, err := os.Stat(target)
	if err != nil {
		return "", "", err
	}
	if info.IsDir() {
		target = filepath.Join(target, "Caddyfile")
	}
	f, err := os.Open(filepath.Clean(target))
	if err != nil {
		return "", "", err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return "", "", err
	}
	if len(data) > limit {
		return "", "", fmt.Errorf("configuration is larger than %d bytes", limit)
	}
	return filepath.Base(target), string(data), nil
}

// lex splits the text into lines of tokens. Line ends matter in a Caddyfile.
func lex(src string) ([][]token, error) {
	var lines [][]token
	var cur []token
	line := 1
	flush := func() {
		if len(cur) > 0 {
			lines = append(lines, cur)
			cur = nil
		}
	}
	rs := []rune(src)
	for i := 0; i < len(rs); {
		r := rs[i]
		switch {
		case r == '\n':
			flush()
			line++
			i++
		case unicode.IsSpace(r):
			i++
		case r == '\\' && i+1 < len(rs) && rs[i+1] == '\n':
			line++
			i += 2
		case r == '#':
			for i < len(rs) && rs[i] != '\n' {
				i++
			}
		case r == '"' || r == '`':
			start := line
			var b strings.Builder
			i++
			for i < len(rs) && rs[i] != r {
				if r == '"' && rs[i] == '\\' && i+1 < len(rs) && rs[i+1] == '"' {
					i++
				}
				if rs[i] == '\n' {
					line++
				}
				b.WriteRune(rs[i])
				i++
			}
			if i >= len(rs) {
				return nil, fmt.Errorf("line %d: unterminated quote", start)
			}
			i++
			cur = append(cur, token{text: b.String(), quoted: true, line: start})
		default:
			start := i
			for i < len(rs) && !unicode.IsSpace(rs[i]) {
				i++
			}
			text := string(rs[start:i])
			if strings.HasPrefix(text, "<<") {
				return nil, fmt.Errorf("line %d: heredocs are not supported", line)
			}
			cur = append(cur, token{text: text, line: line})
		}
	}
	flush()
	return lines, nil
}

type parser struct {
	lines    [][]token
	pos      int
	maxDepth int
}

// parse returns the top level blocks: global options, snippets and sites. A
// file without braces around its only site is accepted, as Caddy does.
func parse(src string, lim nginxconf.Limits) ([]*directive, error) {
	lines, err := lex(src)
	if err != nil {
		return nil, err
	}
	p := &parser{lines: joinAddresses(lines), maxDepth: lim.MaxBlockDepth}
	if len(p.lines) == 0 {
		return nil, errors.New("the file is empty")
	}
	bare := p.lines[0]
	if !bare[len(bare)-1].is("{") {
		p.pos = 1
		block, err := p.block(1, true)
		if err != nil {
			return nil, err
		}
		d := toDirective(bare)
		d.block = block
		return []*directive{d}, nil
	}
	var out []*directive
	for p.pos < len(p.lines) {
		d, err := p.statement(0)
		if err != nil {
			return nil, err
		}
		if d.block == nil {
			return nil, fmt.Errorf("line %d: expected a block", d.line)
		}
		out = append(out, d)
	}
	return out, nil
}

// joinAddresses glues site addresses that continue on the next line after a comma.
func joinAddresses(lines [][]token) [][]token {
	var out [][]token
	for _, l := range lines {
		if n := len(out); n > 0 {
			last := out[n-1][len(out[n-1])-1]
			if !last.quoted && strings.HasSuffix(last.text, ",") {
				out[n-1] = append(out[n-1], l...)
				continue
			}
		}
		out = append(out, l)
	}
	return out
}

func toDirective(ts []token) *directive {
	d := &directive{name: ts[0].text, line: ts[0].line}
	for _, t := range ts[1:] {
		d.args = append(d.args, t.text)
	}
	return d
}

func (p *parser) statement(depth int) (*directive, error) {
	ts := p.lines[p.pos]
	p.pos++
	last := ts[len(ts)-1]
	if !last.is("{") {
		return toDirective(ts), nil
	}
	if depth >= p.maxDepth {
		return nil, fmt.Errorf("line %d: blocks are nested too deeply", last.line)
	}
	d := &directive{line: last.line}
	if len(ts) > 1 {
		d = toDirective(ts[:len(ts)-1])
	}
	block, err := p.block(depth+1, false)
	if err != nil {
		return nil, err
	}
	d.block = block
	return d, nil
}

// block reads statements up to the closing brace; toEOF is for a site without braces.
func (p *parser) block(depth int, toEOF bool) ([]*directive, error) {
	out := []*directive{}
	for p.pos < len(p.lines) {
		if ts := p.lines[p.pos]; ts[0].is("}") {
			if toEOF || len(ts) > 1 {
				return nil, fmt.Errorf("line %d: unexpected }", ts[0].line)
			}
			p.pos++
			return out, nil
		}
		d, err := p.statement(depth)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	if !toEOF {
		return nil, errors.New("unexpected end of file: a block is not closed")
	}
	return out, nil
}
