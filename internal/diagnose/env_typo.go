package diagnose

import (
	"slices"
	"strings"
)

// Shorter names are too often one edit apart without being related.
const typoMinNameLen = 5

// envTypo returns the only configured key one edit from missing, or "" when
// there is none or more than one.
func envTypo(missing string, keys []string) string {
	// ref: c9aa13540425
	if len(missing) < typoMinNameLen {
		return ""
	}
	found := ""
	for _, k := range keys {
		up := strings.ToUpper(k)
		if !oneEditApart(missing, up) || differOnlyInDigits(missing, up) {
			continue
		}
		if found != "" && !strings.EqualFold(found, k) {
			return ""
		}
		found = k
	}
	return found
}

// oneEditApart reports one insert, delete, substitution or adjacent swap.
func oneEditApart(a, b string) bool {
	if a == b {
		return false
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	i := 0
	for i < len(a) && a[i] == b[i] {
		i++
	}
	switch len(b) - len(a) {
	case 1:
		return a[i:] == b[i+1:]
	case 0:
		if a[i+1:] == b[i+1:] {
			return true
		}
		return i+1 < len(a) && a[i] == b[i+1] && a[i+1] == b[i] && a[i+2:] == b[i+2:]
	}
	return false
}

// differOnlyInDigits spots numbered siblings (HOST1, HOST2), which are not typos.
func differOnlyInDigits(a, b string) bool {
	strip := func(s string) string {
		return string(slices.DeleteFunc([]byte(s), func(c byte) bool { return c >= '0' && c <= '9' }))
	}
	return strip(a) == strip(b)
}

// envTypoNote names the likely typo behind each missing variable, names only.
func envTypoNote(missing, keys []string) string {
	var b strings.Builder
	for _, n := range missing {
		if k := envTypo(n, keys); k != "" {
			b.WriteString(" " + n + " is missing. You have " + k + ", which looks like a typo.")
		}
	}
	return b.String()
}
