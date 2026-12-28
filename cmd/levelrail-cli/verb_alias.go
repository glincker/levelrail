package main

import (
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/clitree"
)

// verbSynonyms groups words that mean the same verb, preferred form first.
var verbSynonyms = [][]string{
	{"list", "ls"},
	{"delete", "remove", "rm"},
	{"show", "get"},
}

// expandVerbAliases swaps a synonym for the form a group actually has, so
// ls, rm and get work everywhere. A word the group already knows is kept.
func expandVerbAliases(args []string) []string {
	// ref: 44bda85f2098
	if len(args) < 2 {
		return args
	}
	node := clitree.Tree[args[0]]
	out := args
	for i := 1; i < len(args) && node != nil; i++ {
		word := out[i]
		if strings.HasPrefix(word, "-") {
			break
		}
		if _, known := node.Subs[word]; !known {
			canonical := verbFor(node.Subs, word)
			if canonical == "" {
				break
			}
			// Copy once so the caller's slice is never edited.
			out = slices.Clone(out)
			out[i], word = canonical, canonical
		}
		node = node.Subs[word]
	}
	return out
}

// verbFor is the verb among subs that means word, or "" when none does.
func verbFor(subs map[string]*clitree.Node, word string) string {
	for _, group := range verbSynonyms {
		if !slices.Contains(group, word) {
			continue
		}
		for _, candidate := range group {
			if _, ok := subs[candidate]; ok {
				return candidate
			}
		}
	}
	return ""
}
