package deploy

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
)

// maxShippedRefs bounds how many threads one deploy may comment on.
const maxShippedRefs = 10

var (
	shippedPRPattern = regexp.MustCompile(`(?i)(?:\(#(\d+)\)|pull request #(\d+)|\b(?:close[sd]?|fix(?:es|ed)?|resolve[sd]?):?\s+#(\d+))`)
	// GitLab merge commits name the merge request as "group/project!12".
	shippedMRPattern = regexp.MustCompile(`See merge request [\w./-]*!(\d+)`)
)

// ShippedRefs lists the merged request and closed issue numbers a commit message names.
func ShippedRefs(gitlab bool, message string) []int {
	// ref: daa9510c572e
	pattern := shippedPRPattern
	if gitlab {
		pattern = shippedMRPattern
	}
	var out []int
	for _, m := range pattern.FindAllStringSubmatch(message, -1) {
		for _, g := range m[1:] {
			n, err := strconv.Atoi(g)
			if err == nil && n > 0 && !slices.Contains(out, n) && len(out) < maxShippedRefs {
				out = append(out, n)
			}
		}
	}
	return out
}

// ShippedBody is the comment text; it carries no URL so a private dashboard address is never published.
func ShippedBody(app, commit string, rolledBack bool) string {
	if len(commit) > 7 {
		commit = commit[:7]
	}
	if rolledBack {
		return fmt.Sprintf("Rolled back: `%s` in production is no longer running this change.", app)
	}
	return fmt.Sprintf("Shipped: this is now live in production on `%s` (commit %s).", app, commit)
}
