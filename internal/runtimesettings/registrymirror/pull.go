package registrymirror

import (
	"context"
	"errors"
	"fmt"
)

// PullFirst is the Go twin of PullLine: it pulls each candidate in order, tags
// a fallback pull back to ref so callers keep one expected name, and stops at
// the first success. With no fallbacks it is a single plain pull of ref.
func PullFirst(ctx context.Context, ref string, fallbacks []string, pull func(ctx context.Context, ref string) error, tag func(ctx context.Context, source, target string) error) error {
	// ref: 3240326c1032
	var errs []error
	for _, c := range Candidates(ref, fallbacks) {
		if err := pull(ctx, c); err != nil {
			errs = append(errs, fmt.Errorf("pull %s: %w", c, err))
			continue
		}
		if c != ref {
			if err := tag(ctx, c, ref); err != nil {
				errs = append(errs, fmt.Errorf("tag %s as %s: %w", c, ref, err))
				continue
			}
		}
		return nil
	}
	return errors.Join(errs...)
}
