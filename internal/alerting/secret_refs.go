package alerting

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// DefaultSecretRefRecheck is how long a reference check stays fresh when the
// rule sets no ForDuration, so the engine tick never hammers secret stores.
const DefaultSecretRefRecheck = 15 * time.Minute

// SecretRefHealth is one external secret reference and its latest state.
type SecretRefHealth struct {
	// Ref is the reference name (connection, path, key), never a value.
	Ref    string
	Status string
	OK     bool
}

// SecretRefSource resolves every app secret reference once, reusing a result
// younger than maxAge.
type SecretRefSource interface {
	SecretRefHealth(ctx context.Context, maxAge time.Duration) ([]SecretRefHealth, error)
}

// EvaluateSecretRefFailing runs one KindSecretRefFailing rule. It fires while any
// reference does not resolve and resolves once all do.
func EvaluateSecretRefFailing(ctx context.Context, source SecretRefSource, r Rule, now time.Time) (Rule, string, error) {
	recheck := r.ForDuration
	if recheck <= 0 {
		recheck = DefaultSecretRefRecheck
	}
	rows, err := source.SecretRefHealth(ctx, recheck)
	if err != nil {
		return r, "", fmt.Errorf("alerting: evaluate rule %q: read secret reference health: %w", r.ID, err)
	}
	var bad []string
	for _, row := range rows {
		if !row.OK {
			bad = append(bad, fmt.Sprintf("%s is %s", row.Ref, strings.ReplaceAll(row.Status, "_", " ")))
		}
	}
	sort.Strings(bad)
	next := r
	next.LastEvaluatedAt = &now
	v := float64(len(bad))
	next.LastValue = &v
	var notice string
	if len(bad) > 0 {
		notice = "Secret references failing, deploys that read them will fail: " + strings.Join(bad, "; ")
	}
	return advanceState(next, r, len(bad) > 0, 0, now), notice, nil
}
