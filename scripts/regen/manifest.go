package main

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Entry kinds. Only generators are regenerated; the rest are listed so every
// generated or budgeted file has exactly one owner.
const (
	kindGenerator = "generator"
	kindCheck     = "check"
	kindHuman     = "human"
	kindIgnored   = "ignored"
)

// Entry declares one generator, guard or hand-edited artifact.
type Entry struct {
	ID            string       `yaml:"id"`
	Kind          string       `yaml:"kind"`
	Run           []string     `yaml:"run"`
	CheckRun      []string     `yaml:"check_run"`
	OverlayRun    []string     `yaml:"overlay_run"`
	Inputs        []string     `yaml:"inputs"`
	Outputs       []string     `yaml:"outputs"`
	Needs         []string     `yaml:"needs"`
	Fix           string       `yaml:"fix"`
	Also          []string     `yaml:"also"`
	Deterministic string       `yaml:"deterministic"`
	Unchecked     bool         `yaml:"unchecked"`
	FreshOutputs  bool         `yaml:"fresh_outputs"`
	Note          string       `yaml:"note"`
	KnownIssues   []KnownIssue `yaml:"known_issues"`
}

// KnownIssue is an allowlisted guard violation with a tracking id.
type KnownIssue struct {
	Guard string `yaml:"guard"`
	Path  string `yaml:"path"`
	ID    string `yaml:"id"`
}

// Lookalike is a tracked file that matches the generated-file heuristic but is not generated.
type Lookalike struct {
	Path   string `yaml:"path"`
	Reason string `yaml:"reason"`
}

// Manifest is the parsed manifest.yaml.
type Manifest struct {
	Entries    []Entry     `yaml:"entries"`
	Lookalikes []Lookalike `yaml:"lookalikes"`
}

func loadManifest(path string) (*Manifest, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // developer tool path
	if err != nil {
		return nil, err
	}
	var m Manifest
	dec := yaml.NewDecoder(strings.NewReader(string(raw)))
	dec.KnownFields(true)
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return &m, m.validate()
}

func (m *Manifest) validate() error {
	seen := map[string]bool{}
	for _, e := range m.Entries {
		if e.ID == "" {
			return errors.New("manifest entry without id")
		}
		if seen[e.ID] {
			return fmt.Errorf("duplicate manifest id %q", e.ID)
		}
		seen[e.ID] = true
		switch e.Kind {
		case kindGenerator, kindCheck, kindHuman, kindIgnored:
		default:
			return fmt.Errorf("%s: unknown kind %q", e.ID, e.Kind)
		}
	}
	return nil
}

func (m *Manifest) byID(id string) *Entry {
	for i := range m.Entries {
		if m.Entries[i].ID == id {
			return &m.Entries[i]
		}
	}
	return nil
}

// fixCommand is the exact command a human runs to refresh the entry.
func (e *Entry) fixCommand() string {
	if e.Fix != "" {
		return e.Fix
	}
	return displayArgv(e.Run)
}

func displayArgv(argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	out := append([]string(nil), argv...)
	if strings.HasPrefix(out[0], "go:") {
		out = append([]string{"go", "run", strings.TrimPrefix(out[0], "go:")}, out[1:]...)
	}
	return strings.Join(out, " ")
}

// Edge is a derived dependency: From writes a file that To reads.
type Edge struct{ From, To string }

// graph derives edges from concrete files, ignoring self edges.
func (m *Manifest) graph(files []string) []Edge {
	outs := map[string][]string{}
	for _, e := range m.Entries {
		outs[e.ID] = newGlobSet(e.Outputs).filter(files)
	}
	var edges []Edge
	for _, a := range m.Entries {
		for _, b := range m.Entries {
			if a.ID == b.ID || len(outs[a.ID]) == 0 {
				continue
			}
			in := newGlobSet(b.Inputs)
			for _, f := range outs[a.ID] {
				if in.match(f) {
					edges = append(edges, Edge{a.ID, b.ID})
					break
				}
			}
		}
	}
	return edges
}

// topoOrder returns ids in dependency order, or an error naming a cycle.
func topoOrder(ids []string, edges []Edge) ([]string, error) {
	in := map[string]bool{}
	for _, id := range ids {
		in[id] = true
	}
	indeg := map[string]int{}
	next := map[string][]string{}
	for _, e := range edges {
		if in[e.From] && in[e.To] {
			indeg[e.To]++
			next[e.From] = append(next[e.From], e.To)
		}
	}
	var ready, order []string
	for _, id := range ids {
		if indeg[id] == 0 {
			ready = append(ready, id)
		}
	}
	for len(ready) > 0 {
		sort.Strings(ready)
		id := ready[0]
		ready = ready[1:]
		order = append(order, id)
		for _, n := range next[id] {
			if indeg[n]--; indeg[n] == 0 {
				ready = append(ready, n)
			}
		}
	}
	if len(order) != len(ids) {
		return nil, errors.New("generator dependency cycle among: " + strings.Join(ids, ", "))
	}
	return order, nil
}

// Selection is the generators a path set triggers, with the reason for each.
type Selection struct {
	IDs     []string
	Reasons map[string]string
	Manual  []string
}

// selectFor expands changed paths to generators, then follows output-to-input edges.
func (m *Manifest) selectFor(changed, files []string) (Selection, error) {
	sel := Selection{Reasons: map[string]string{}}
	for _, e := range m.Entries {
		hit := newGlobSet(e.Inputs).filter(changed)
		if len(hit) == 0 {
			continue
		}
		if e.Kind == kindGenerator || e.Kind == kindCheck {
			sel.IDs = append(sel.IDs, e.ID)
			sel.Reasons[e.ID] = "input changed: " + hit[0]
		} else {
			sel.Manual = append(sel.Manual, e.ID)
		}
	}
	// A hand edit or a bad merge of a generated file must be caught too.
	for _, e := range m.Entries {
		if _, ok := sel.Reasons[e.ID]; ok || e.Kind != kindGenerator {
			continue
		}
		if hit := newGlobSet(e.Outputs).filter(changed); len(hit) > 0 {
			sel.IDs = append(sel.IDs, e.ID)
			sel.Reasons[e.ID] = "output changed: " + hit[0]
		}
	}
	edges := m.graph(files)
	for grew := true; grew; {
		grew = false
		for _, ed := range edges {
			if _, ok := sel.Reasons[ed.From]; !ok {
				continue
			}
			if e := m.byID(ed.To); e == nil || e.Kind != kindGenerator {
				continue
			}
			if _, ok := sel.Reasons[ed.To]; !ok {
				sel.IDs = append(sel.IDs, ed.To)
				sel.Reasons[ed.To] = "reads output of " + ed.From
				grew = true
			}
		}
	}
	order, err := topoOrder(sel.IDs, edges)
	sel.IDs = order
	sort.Strings(sel.Manual)
	return sel, err
}
