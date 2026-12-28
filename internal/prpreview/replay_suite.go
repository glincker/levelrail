package prpreview

import (
	"encoding/json"
	"slices"
)

// Shape lists the key paths of a JSON body with their types, so two answers can
// be compared without comparing their values. Non JSON gives nil.
func Shape(body string) []string {
	// ref: 489570804d0a
	var v any
	if json.Unmarshal([]byte(body), &v) != nil {
		return nil
	}
	seen := map[string]bool{}
	walkShape("$", v, seen)
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func walkShape(path string, v any, seen map[string]bool) {
	switch t := v.(type) {
	case map[string]any:
		seen[path+":object"] = true
		for k, child := range t {
			walkShape(path+"."+k, child, seen)
		}
	case []any:
		seen[path+":array"] = true
		for _, child := range t {
			walkShape(path+"[]", child, seen)
		}
	case string:
		seen[path+":string"] = true
	case float64:
		seen[path+":number"] = true
	case bool:
		seen[path+":bool"] = true
	default:
		seen[path+":null"] = true
	}
}

// ShapeDiff returns what the preview adds to and drops from the live shape.
func ShapeDiff(live, preview []string) (added, removed []string) {
	for _, k := range preview {
		if !slices.Contains(live, k) {
			added = append(added, k)
		}
	}
	for _, k := range live {
		if !slices.Contains(preview, k) {
			removed = append(removed, k)
		}
	}
	return added, removed
}
