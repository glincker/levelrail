package prpreview

import (
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// Queue returns the pull requests waiting for a slot, oldest first. eligible
// drops rows that must not start on their own, such as a fork no longer allowed.
func Queue(rows []store.PreviewEnvironment, eligible func(store.PreviewEnvironment) bool) []store.PreviewEnvironment {
	// ref: a29d580e019a
	var out []store.PreviewEnvironment
	for _, p := range rows {
		if p.Status == store.PreviewStatusLimitReached && eligible(p) {
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(a, b store.PreviewEnvironment) int {
		if c := strings.Compare(a.CreatedAt, b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// Ahead counts the queued rows in front of self; a nil self goes to the back.
func Ahead(queue []store.PreviewEnvironment, self *store.PreviewEnvironment) int {
	if self != nil {
		if i := slices.IndexFunc(queue, func(p store.PreviewEnvironment) bool { return p.ID == self.ID }); i >= 0 {
			return i
		}
	}
	return len(queue)
}
