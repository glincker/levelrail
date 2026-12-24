package repofix

import (
	"bytes"
	"encoding/json"
	"strings"
)

const diffContext = 3

type packageFile struct {
	Main         string            `json:"main"`
	Scripts      map[string]string `json:"scripts"`
	Engines      map[string]string `json:"engines"`
	Dependencies map[string]string `json:"dependencies"`
}

func parsePackage(text string) (packageFile, bool) {
	var p packageFile
	err := json.Unmarshal([]byte(text), &p)
	return p, err == nil
}

// member is one key of a JSON object, with the byte range of its value.
type member struct {
	key        string
	start, end int
}

// members lists the keys of the object that starts at text[at]. A repeated key
// is refused, because it is unclear which one a reader would use.
func members(text string, at int) ([]member, bool) {
	dec := json.NewDecoder(strings.NewReader(text[at:]))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, false
	}
	var out []member
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		key, ok := tok.(string)
		if err != nil || !ok || seen[key] {
			return nil, false
		}
		seen[key] = true
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, false
		}
		end := at + int(dec.InputOffset())
		out = append(out, member{key: key, start: end - len(raw), end: end})
	}
	return out, true
}

// setJSONString sets text[object][key] and keeps every other byte, so the diff
// shows only the change.
func setJSONString(text, object, key, value string) (string, bool) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return "", false
	}
	quoted := strings.TrimSpace(buf.String())
	root := strings.IndexByte(text, '{')
	if root < 0 {
		return "", false
	}
	top, ok := members(text, root)
	if !ok || len(top) == 0 {
		return "", false
	}
	nl, indent := layout(text, root)
	entry := `"` + key + `": ` + quoted
	out := ""
	for _, m := range top {
		if m.key != object {
			continue
		}
		inner, ok := members(text, m.start)
		if !ok {
			return "", false
		}
		for _, in := range inner {
			if in.key == key {
				out = text[:in.start] + quoted + text[in.end:]
			}
		}
		switch {
		case out != "":
		case len(inner) == 0:
			out = text[:m.start] + "{" + nl + indent + indent + entry + nl + indent + "}" + text[m.end:]
		default:
			last := inner[len(inner)-1].end
			out = text[:last] + "," + nl + indent + indent + entry + text[last:]
		}
	}
	if out == "" {
		last := top[len(top)-1].end
		out = text[:last] + "," + nl + indent + `"` + object + `": {` + nl + indent + indent + entry + nl + indent + "}" + text[last:]
	}
	var check map[string]json.RawMessage
	var obj map[string]json.RawMessage
	if json.Unmarshal([]byte(out), &check) != nil || json.Unmarshal(check[object], &obj) != nil || string(obj[key]) != quoted {
		return "", false
	}
	return out, true
}

// layout returns the file's line ending and one indent level.
func layout(text string, root int) (nl, indent string) {
	nl, indent = "\n", "  "
	if strings.Contains(text, "\r\n") {
		nl = "\r\n"
	}
	rest := strings.TrimLeft(text[root+1:], "\r\n")
	if n := len(rest) - len(strings.TrimLeft(rest, " \t")); n > 0 && len(rest) < len(text[root+1:]) {
		indent = rest[:n]
	}
	return nl, indent
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

// diffLines shows the changed region with a little context. Every rule edits
// one region, or replaces lines in place, so no general diff is needed.
func diffLines(before, after string) []DiffLine {
	a, b := splitLines(before), splitLines(after)
	head := 0
	for head < len(a) && head < len(b) && a[head] == b[head] {
		head++
	}
	tail := 0
	for tail < len(a)-head && tail < len(b)-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	out := []DiffLine{}
	for i := max(0, head-diffContext); i < head; i++ {
		out = append(out, DiffLine{Op: " ", Text: b[i], Line: i + 1})
	}
	if len(a) == len(b) {
		for i := head; i < len(a)-tail; i++ {
			if a[i] == b[i] {
				out = append(out, DiffLine{Op: " ", Text: b[i], Line: i + 1})
				continue
			}
			out = append(out, DiffLine{Op: "-", Text: a[i], Line: i + 1}, DiffLine{Op: "+", Text: b[i], Line: i + 1})
		}
	} else {
		for i := head; i < len(a)-tail; i++ {
			out = append(out, DiffLine{Op: "-", Text: a[i], Line: i + 1})
		}
		for i := head; i < len(b)-tail; i++ {
			out = append(out, DiffLine{Op: "+", Text: b[i], Line: i + 1})
		}
	}
	for i := len(b) - tail; i < min(len(b), len(b)-tail+diffContext); i++ {
		out = append(out, DiffLine{Op: " ", Text: b[i], Line: i + 1})
	}
	return out
}
