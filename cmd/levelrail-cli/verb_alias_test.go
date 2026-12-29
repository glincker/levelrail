package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/clitree"
)

// TestExpandVerbAliasesOverTree checks every group in the command tree.
func TestExpandVerbAliasesOverTree(t *testing.T) {
	groups := 0
	var walk func(path []string, subs map[string]*clitree.Node)
	walk = func(path []string, subs map[string]*clitree.Node) {
		for _, group := range verbSynonyms {
			for _, word := range group {
				args := append(slices.Clone(path), word)
				got := expandVerbAliases(args)[len(path)]
				_, known := subs[word]
				switch want := verbFor(subs, word); {
				case known || want == "":
					if got != word {
						t.Errorf("%s: changed to %q, want it kept", strings.Join(args, " "), got)
					}
				default:
					groups++
					if got != want {
						t.Errorf("%s: got %q, want %q", strings.Join(args, " "), got, want)
					}
				}
			}
		}
		for name, n := range subs {
			if n != nil {
				walk(append(slices.Clone(path), name), n.Subs)
			}
		}
	}
	for name, n := range clitree.Tree {
		if n != nil {
			walk([]string{name}, n.Subs)
		}
	}
	if groups == 0 {
		t.Fatal("no group needed an alias, the tree walk is broken")
	}
}

func TestExpandVerbAliasesLeavesArgumentsAlone(t *testing.T) {
	for _, args := range [][]string{
		{"ls"},
		{"apps", "--json", "ls"},
		{"apps", "show", "rm"},
		{"unknown-group", "rm"},
	} {
		if got := expandVerbAliases(args); !slices.Equal(got, args) {
			t.Errorf("%v changed to %v", args, got)
		}
	}
}
