package iac

import "strings"

const ignoredFieldsPrefix = "ignored, apply does not manage: "

// IgnoredFields is the item warning naming keys apply skips, "" when there is none.
func IgnoredFields(warnings []string) string {
	// ref: f5df034f529f
	for _, w := range warnings {
		if strings.HasPrefix(w, ignoredFieldsPrefix) {
			return w
		}
	}
	return ""
}

// IgnoredFieldsNote lists every item of a plan that carries ignored keys, for a one line status.
func IgnoredFieldsNote(p Plan) string {
	var out []string
	for _, c := range p.Changes {
		if w := IgnoredFields(c.Warnings); w != "" {
			out = append(out, c.Key()+" "+w)
		}
	}
	return strings.Join(out, "; ")
}
