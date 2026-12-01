package dashboards

import (
	"errors"
	"strings"
	"testing"
)

const validYAML = `version: 1
name: AWS overview
requires: [aws]
pack:
  id: aws
  version: "1"
widgets:
  - id: health
    type: fleet_health
    size: M
`

func TestParseYAML(t *testing.T) {
	d, err := Parse([]byte(validYAML))
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "AWS overview" || len(d.Widgets) != 1 || d.Requires[0] != "aws" || d.Pack == nil || d.Pack.ID != "aws" {
		t.Fatalf("unexpected doc: %+v", d)
	}
}

func TestParseYAMLRejects(t *testing.T) {
	cases := map[string]struct{ in, want string }{
		"unknown key":   {strings.Replace(validYAML, "name:", "nmae: x\nname:", 1), "nmae"},
		"unknown inner": {validYAML + "    colour: red\n", "colour"},
		"wrong type":    {strings.Replace(validYAML, "size: M", "size: 5", 1), "size"},
		"alias":         {"version: 1\nname: &a x\ndescription: *a\nwidgets: []\n", "anchors"},
		"merge key":     {"version: 1\nname: x\n<<: {a: b}\nwidgets: []\n", "keys"},
		"custom tag":    {"version: 1\nname: !!binary eA==\nwidgets: []\n", "tags"},
		"duplicate key": {"version: 1\nname: a\nname: b\nwidgets: []\n", "duplicate"},
		"empty":         {"  \n", "empty"},
		"oversize":      {validYAML + "description: " + strings.Repeat("x", DefaultImportMaxBytes), "larger"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(c.in))
			if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want ErrInvalid mentioning %q, got %v", c.want, err)
			}
		})
	}
}

func TestYAMLRoundTrip(t *testing.T) {
	d, err := Parse([]byte(validYAML))
	if err != nil {
		t.Fatal(err)
	}
	out, err := MarshalYAML(d)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(out), "# Levelrail dashboard, schema version 1\nversion: 1\nname: AWS overview\n") {
		t.Fatalf("unstable header or key order:\n%s", out)
	}
	back, err := Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := MarshalYAML(back)
	if string(again) != string(out) {
		t.Fatalf("round trip changed the document:\n%s\n---\n%s", out, again)
	}
}

func TestEmbeddedPacksAreValid(t *testing.T) {
	if err := PacksError(); err != nil {
		t.Fatal(err)
	}
	tpls := Templates()
	if len(tpls) < 4 {
		t.Fatalf("expected the starter packs, got %d", len(tpls))
	}
	for _, p := range tpls {
		if p.Key == "" || p.Doc.Pack == nil || p.Doc.Pack.ID != p.Key {
			t.Errorf("pack %q needs a pack id", p.Key)
		}
		if err := p.Doc.Validate(); err != nil {
			t.Errorf("pack %s: %v", p.Key, err)
		}
	}
}
