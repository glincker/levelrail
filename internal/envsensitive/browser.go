package envsensitive

import (
	"slices"
	"strings"
)

// BrowserPrefixes are the name prefixes frameworks use to put a variable into
// code that runs in the browser.
var BrowserPrefixes = []string{"NEXT_PUBLIC_", "VITE_", "PUBLIC_", "GATSBY_", "REACT_APP_", "NUXT_PUBLIC_", "EXPO_PUBLIC_", "VUE_APP_"}

// BrowserExposed returns, sorted, the names that start with a browser prefix.
// Callers pass only names stored as secret, and only names are ever returned.
func BrowserExposed(secretNames []string) []string {
	// ref: 9d335b36ef07
	var out []string
	for _, n := range secretNames {
		if slices.ContainsFunc(BrowserPrefixes, func(p string) bool { return strings.HasPrefix(n, p) }) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
