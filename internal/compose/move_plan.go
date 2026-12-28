package compose

import (
	"slices"
)

// StartOrder lists services so each comes after what it depends on. deps maps a service key
// to its dependency keys; unknown names are ignored and a cycle's members come last, sorted.
func StartOrder(deps map[string][]string) []string {
	// ref: 40453304b9ae
	pending := make(map[string]bool, len(deps))
	for k := range deps {
		pending[k] = true
	}
	out := make([]string, 0, len(deps))
	for len(pending) > 0 {
		var ready []string
		for k := range pending {
			if !slices.ContainsFunc(deps[k], func(d string) bool { return d != k && pending[d] }) {
				ready = append(ready, k)
			}
		}
		if len(ready) == 0 {
			for k := range pending {
				ready = append(ready, k)
			}
		}
		slices.Sort(ready)
		for _, k := range ready {
			delete(pending, k)
		}
		out = append(out, ready...)
	}
	return out
}
