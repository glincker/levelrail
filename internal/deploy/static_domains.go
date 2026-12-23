package deploy

import (
	"fmt"

	"github.com/glincker/levelrail/internal/spec"
)

// canonicalStaticDomains normalizes app.yaml domains like the domains API does
// and drops duplicates; the store merges the app's stored domains on save.
func canonicalStaticDomains(specDomains []string) ([]string, error) {
	// ref: 7fd7a9a33d0d
	seen := make(map[string]bool, len(specDomains))
	out := make([]string, 0, len(specDomains))
	for _, d := range specDomains {
		c, err := spec.ValidateAppDomain(d)
		if err != nil {
			return nil, fmt.Errorf("domain %q: %w", d, err)
		}
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out, nil
}
