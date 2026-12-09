// Package sourcemap reads source map v3 files and maps minified positions back
// to original ones. Input is treated as hostile.
package sourcemap

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// maxTextBytes bounds each string a lookup returns, so a crafted map cannot inflate a response.
const maxTextBytes = 512

// ErrInvalid marks input that is not a usable source map.
var ErrInvalid = errors.New("invalid source map")

// document holds the only fields kept; anything else, sourcesContent included, is dropped.
type document struct {
	Version    int             `json:"version"`
	File       string          `json:"file,omitempty"`
	SourceRoot string          `json:"sourceRoot,omitempty"`
	Sources    []string        `json:"sources"`
	Names      []string        `json:"names"`
	Mappings   string          `json:"mappings"`
	Sections   json.RawMessage `json:"sections,omitempty"`
}

// Map is a validated source map. Mappings stay encoded and are decoded per lookup.
type Map struct{ doc document }

// Position is a zero-based place in the minified file.
type Position struct{ Line, Column int }

// Original is a zero-based place in an original source file.
type Original struct {
	Source string
	Name   string
	Line   int
	Column int
}

func invalid(format string, args ...any) error {
	// ref: 70a1d24cd48e
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
}

// Parse validates a source map, walking every mapping once.
func Parse(data []byte) (*Map, error) {
	var doc document
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, invalid("not a source map JSON object")
	}
	switch {
	case len(doc.Sections) > 0:
		return nil, invalid("index maps (sections) are not supported")
	case doc.Version != 3:
		return nil, invalid("version must be 3")
	case len(doc.Sources) == 0:
		return nil, invalid("no sources")
	case doc.Mappings == "":
		return nil, invalid("no mappings")
	}
	m := &Map{doc: doc}
	if err := m.walk(func(int, segment) {}); err != nil {
		return nil, err
	}
	return m, nil
}

// Strip validates data and re-encodes only the fields needed to resolve positions.
func Strip(data []byte) ([]byte, error) {
	m, err := Parse(data)
	if err != nil {
		return nil, err
	}
	out, err := json.Marshal(m.doc)
	if err != nil {
		return nil, fmt.Errorf("sourcemap: encode: %w", err)
	}
	return out, nil
}

// segment is one decoded mapping with absolute values.
type segment struct {
	column               int
	source, line, srcCol int
	name                 int
	hasSource, hasName   bool
}

// walk decodes the mappings in order without storing them, so memory does not grow with their count.
func (m *Map) walk(visit func(line int, s segment)) error {
	var line, column, source, srcLine, srcCol, name int
	s := m.doc.Mappings
	for i := 0; i < len(s); {
		switch s[i] {
		case ';':
			line++
			column = 0
			i++
			continue
		case ',':
			i++
			continue
		}
		var fields [5]int
		n := 0
		for i < len(s) && s[i] != ',' && s[i] != ';' {
			if n == len(fields) {
				return invalid("mapping has too many fields")
			}
			v, next, err := decodeVLQ(s, i)
			if err != nil {
				return err
			}
			fields[n], i = v, next
			n++
		}
		if n != 1 && n != 4 && n != 5 {
			return invalid("mapping has %d fields", n)
		}
		column += fields[0]
		if !inRange(column) {
			return invalid("column out of range")
		}
		seg := segment{column: column}
		if n >= 4 {
			source += fields[1]
			srcLine += fields[2]
			srcCol += fields[3]
			if source < 0 || source >= len(m.doc.Sources) || !inRange(srcLine) || !inRange(srcCol) {
				return invalid("source position out of range")
			}
			seg.source, seg.line, seg.srcCol, seg.hasSource = source, srcLine, srcCol, true
		}
		if n == 5 {
			name += fields[4]
			if name < 0 || name >= len(m.doc.Names) {
				return invalid("name index out of range")
			}
			seg.name, seg.hasName = name, true
		}
		visit(line, seg)
	}
	return nil
}

func inRange(v int) bool { return v >= 0 && v <= math.MaxInt32 }

// decodeVLQ reads one base64 VLQ value starting at i and returns the index after it.
func decodeVLQ(s string, i int) (value, next int, err error) {
	var acc uint64
	for shift := 0; i < len(s); shift += 5 {
		d := base64Value(s[i])
		if d < 0 {
			return 0, 0, invalid("bad character in mappings")
		}
		if shift > 30 {
			return 0, 0, invalid("mapping value too large")
		}
		i++
		acc |= uint64(d&31) << shift //nolint:gosec // d is 0..63
		if d&32 == 0 {
			v := int64(acc >> 1) //nolint:gosec // acc is below 1<<36
			if v > math.MaxInt32 {
				return 0, 0, invalid("mapping value too large")
			}
			if acc&1 == 1 {
				v = -v
			}
			return int(v), i, nil
		}
	}
	return 0, 0, invalid("truncated mapping")
}

func base64Value(c byte) int {
	switch {
	case c >= 'A' && c <= 'Z':
		return int(c - 'A')
	case c >= 'a' && c <= 'z':
		return int(c-'a') + 26
	case c >= '0' && c <= '9':
		return int(c-'0') + 52
	case c == '+':
		return 62
	case c == '/':
		return 63
	}
	return -1
}

// lineTargets are the wanted columns of one line, sorted, with the best segment below each.
type lineTargets struct {
	columns []int
	best    []segment
	found   []bool
}

func (t *lineTargets) offer(i int, s segment) {
	if !t.found[i] || s.column >= t.best[i].column {
		t.best[i], t.found[i] = s, true
	}
}

// Lookup resolves each position to the closest mapping at or before its column on
// the same line. The result is nil where nothing maps.
func (m *Map) Lookup(positions []Position) []*Original {
	lines := map[int]*lineTargets{}
	for _, p := range positions {
		if lines[p.Line] == nil {
			lines[p.Line] = &lineTargets{}
		}
		lines[p.Line].columns = append(lines[p.Line].columns, p.Column)
	}
	for _, t := range lines {
		slices.Sort(t.columns)
		t.best, t.found = make([]segment, len(t.columns)), make([]bool, len(t.columns))
	}
	// A binary search per segment keeps cost low however many positions are asked for.
	out := make([]*Original, len(positions))
	if err := m.walk(func(line int, s segment) {
		if t := lines[line]; t != nil {
			if i, _ := slices.BinarySearch(t.columns, s.column); i < len(t.columns) {
				t.offer(i, s)
			}
		}
	}); err != nil {
		return out
	}
	for _, t := range lines {
		for i := 1; i < len(t.columns); i++ {
			if t.found[i-1] {
				t.offer(i, t.best[i-1])
			}
		}
	}
	for i, p := range positions {
		t := lines[p.Line]
		at, _ := slices.BinarySearch(t.columns, p.Column)
		s := t.best[at]
		if !t.found[at] || !s.hasSource {
			continue
		}
		o := &Original{Source: m.sourcePath(s.source), Line: s.line, Column: s.srcCol}
		if s.hasName {
			o.Name = clip(m.doc.Names[s.name])
		}
		out[i] = o
	}
	return out
}

func (m *Map) sourcePath(i int) string {
	src, root := m.doc.Sources[i], m.doc.SourceRoot
	if root == "" || strings.HasPrefix(src, "/") || strings.Contains(src, "://") {
		return clip(src)
	}
	return clip(strings.TrimSuffix(clip(root), "/") + "/" + clip(src))
}

func clip(s string) string {
	if len(s) <= maxTextBytes {
		return s
	}
	cut := maxTextBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// Basename is the file name used to match a stack frame to an uploaded map:
// the last path segment without query or fragment.
func Basename(path string) string {
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	path = path[strings.LastIndexAny(path, `/\`)+1:]
	if path == "." || path == ".." {
		return ""
	}
	return path
}
