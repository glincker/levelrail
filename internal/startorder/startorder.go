// Package startorder holds the "start after another app or database" graph:
// references, cycle detection and stage ordering.
package startorder

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Kind says what a Ref names.
type Kind string

// The two kinds of thing that can be waited for.
const (
	KindApp      Kind = "app"
	KindDatabase Kind = "database"
)

// ErrCycle reports an order that no start sequence can satisfy.
var ErrCycle = errors.New("start order cycle")

// ErrBadRef reports a reference that is not app:<name> or database:<name>.
var ErrBadRef = errors.New("invalid start-after reference")

// Ref names one app or database.
type Ref struct {
	Kind Kind
	Name string
}

// App names an app.
func App(name string) Ref { return Ref{Kind: KindApp, Name: name} }

// Database names a database.
func Database(name string) Ref { return Ref{Kind: KindDatabase, Name: name} }

func (r Ref) String() string { return string(r.Kind) + ":" + r.Name }

// Parse reads "app:<name>" or "database:<name>".
func Parse(s string) (Ref, error) {
	// ref: ccd8f6f0ffe7
	kind, name, ok := strings.Cut(strings.TrimSpace(s), ":")
	if !ok || name == "" || strings.ContainsAny(name, ": \t\n,/") {
		return Ref{}, fmt.Errorf("%w: %q, want app:<name> or database:<name>", ErrBadRef, s)
	}
	switch Kind(kind) {
	case KindApp, KindDatabase:
		return Ref{Kind: Kind(kind), Name: name}, nil
	}
	return Ref{}, fmt.Errorf("%w: %q, want app:<name> or database:<name>", ErrBadRef, s)
}

// ParseAll parses and deduplicates list, keeping its order.
func ParseAll(list []string) ([]Ref, error) {
	out := make([]Ref, 0, len(list))
	for _, s := range list {
		r, err := Parse(s)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out, nil
}

// Strings renders refs in their text form.
func Strings(refs []Ref) []string {
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		out = append(out, r.String())
	}
	return out
}

// Graph maps a node to the nodes it starts after.
type Graph map[Ref][]Ref

// CycleFrom returns an ErrCycle naming the path if start can reach itself.
func (g Graph) CycleFrom(start Ref) error {
	seen := map[Ref]bool{}
	var walk func(n Ref, path []string) error
	walk = func(n Ref, path []string) error {
		for _, dep := range g[n] {
			if dep == start {
				return fmt.Errorf("%w: %s -> %s", ErrCycle, strings.Join(path, " -> "), dep)
			}
			if seen[dep] {
				continue
			}
			seen[dep] = true
			if err := walk(dep, append(path, dep.String())); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(start, []string{start.String()})
}

// StartLevels groups nodes so that every node comes after what it depends on.
// Dependencies outside nodes are ignored; nodes left in a cycle share the last level.
func (g Graph) StartLevels(nodes []Ref) [][]Ref {
	left := map[Ref]bool{}
	for _, n := range nodes {
		left[n] = true
	}
	var levels [][]Ref
	for len(left) > 0 {
		var level []Ref
		for n := range left {
			if !slices.ContainsFunc(g[n], func(d Ref) bool { return d != n && left[d] }) {
				level = append(level, n)
			}
		}
		if len(level) == 0 {
			for n := range left {
				level = append(level, n)
			}
		}
		slices.SortFunc(level, func(a, b Ref) int { return strings.Compare(a.String(), b.String()) })
		for _, n := range level {
			delete(left, n)
		}
		levels = append(levels, level)
	}
	return levels
}
