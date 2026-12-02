package dashboards

import (
	"embed"
	"fmt"
	"sort"
	"sync"
)

// PlaceholderName stands in for the app a starter reads from until the picker fills it.
const PlaceholderName = "{app}"

// Template is a one-click starter dashboard; the picker fills the placeholder target names of NeedsTarget kind.
type Template struct {
	Key         string   `json:"key"`
	Doc         Doc      `json:"doc"`
	NeedsTarget string   `json:"needs_target,omitempty"`
	Requires    []string `json:"requires,omitempty"`
	RequiresAny []string `json:"requires_any,omitempty"`
}

//go:embed packs/*.yaml
var packFS embed.FS

var (
	packsOnce sync.Once
	packs     []Template
	packsErr  error
)

func loadPacks() ([]Template, error) {
	entries, err := packFS.ReadDir("packs")
	if err != nil {
		return nil, err
	}
	var out []Template
	for _, e := range entries {
		raw, err := packFS.ReadFile("packs/" + e.Name())
		if err != nil {
			return nil, err
		}
		d, err := Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("pack %s: %w", e.Name(), err)
		}
		t := Template{Doc: d, Requires: d.Requires, RequiresAny: d.RequiresAny}
		if d.Pack != nil {
			t.Key = d.Pack.ID
		}
		for _, w := range d.Widgets {
			if w.Target != nil && w.Target.Name == PlaceholderName {
				t.NeedsTarget = w.Target.Kind
			}
		}
		out = append(out, t)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// Templates returns the built-in starter packs from the embedded YAML files.
func Templates() []Template {
	packsOnce.Do(func() { packs, packsErr = loadPacks() })
	if packsErr != nil {
		return nil
	}
	return packs
}

// PacksError reports why the embedded packs failed to load, so a test fails on a bad pack.
func PacksError() error {
	Templates()
	return packsErr
}
