package sourcemap

import (
	"errors"
	"strings"
	"testing"
)

// sample maps line 0: col 0 -> a.js 0:0, col 10 -> a.js 2:4 named "boom"; line 1: col 2 -> b.js 3:0.
const sample = `{"version":3,"sourceRoot":"src/","sources":["a.js","b.js"],"names":["boom"],"sourcesContent":["SECRET"],"x_extra":"SECRET","mappings":"AAAA,UAEIA;ECCJ"}`

func TestLookup(t *testing.T) {
	m, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	got := m.Lookup([]Position{{0, 0}, {0, 12}, {1, 5}, {1, 1}, {7, 0}})
	want := []*Original{
		{Source: "src/a.js", Line: 0, Column: 0},
		{Source: "src/a.js", Name: "boom", Line: 2, Column: 4},
		{Source: "src/b.js", Line: 3, Column: 0},
		nil,
		nil,
	}
	for i := range want {
		switch {
		case (got[i] == nil) != (want[i] == nil):
			t.Errorf("position %d = %+v, want %+v", i, got[i], want[i])
		case got[i] != nil && *got[i] != *want[i]:
			t.Errorf("position %d = %+v, want %+v", i, *got[i], *want[i])
		}
	}
}

func TestStripDropsContent(t *testing.T) {
	out, err := Strip([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "SECRET") || strings.Contains(string(out), "sourcesContent") {
		t.Fatalf("content survived: %s", out)
	}
	if _, err := Parse(out); err != nil {
		t.Fatalf("stripped map does not parse: %v", err)
	}
}

func TestHostileInput(t *testing.T) {
	wrap := func(mappings string) string {
		return `{"version":3,"sources":["a"],"names":[],"mappings":"` + mappings + `"}`
	}
	for name, in := range map[string]string{
		"not json":     "nope",
		"version":      `{"version":2,"sources":["a"],"mappings":"AAAA"}`,
		"index map":    `{"version":3,"sections":[]}`,
		"no sources":   `{"version":3,"sources":[],"mappings":"AAAA"}`,
		"bad char":     wrap("A!AA"),
		"truncated":    wrap("g"),
		"huge value":   wrap(strings.Repeat("g", 40) + "A"),
		"two fields":   wrap("AA"),
		"six fields":   wrap("AAAAAA"),
		"bad source":   wrap("ACAA"),
		"negative col": wrap("D"),
		"bad name":     wrap("AAAAA"),
	} {
		if _, err := Parse([]byte(in)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}

func TestBasename(t *testing.T) {
	for in, want := range map[string]string{
		"https://x.test/assets/app.1a2b.js?v=3#x": "app.1a2b.js",
		"app:///main.js": "main.js",
		`C:\build\a.js`:  "a.js",
		"..":             "",
	} {
		if got := Basename(in); got != want {
			t.Errorf("Basename(%q) = %q, want %q", in, got, want)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(sample))
	f.Fuzz(func(_ *testing.T, data []byte) {
		if m, err := Parse(data); err == nil {
			m.Lookup([]Position{{0, 0}, {1, 100}})
		}
	})
}
