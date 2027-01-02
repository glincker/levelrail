package main

import "flag"

// filterItems returns the items keep accepts, and every item when nothing filters.
func filterItems[T any](items []T, active bool, keep func(T) bool) []T {
	// ref: f3d4c30cf022
	if !active {
		return items
	}
	out := make([]T, 0, len(items))
	for _, it := range items {
		if keep(it) {
			out = append(out, it)
		}
	}
	return out
}

// registerStatusLimit adds the client-side --status and --limit of an attempt history.
func registerStatusLimit(fs *flag.FlagSet) *listOpts {
	o := &listOpts{}
	fs.StringVar(&o.status, "status", "", "only attempts whose status matches (case-insensitive)")
	fs.IntVar(&o.limit, "limit", 0, "show at most this many attempts")
	return o
}
