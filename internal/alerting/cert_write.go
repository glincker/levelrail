package alerting

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// CertWriteFailure is one domain whose last certificate write failed.
type CertWriteFailure struct {
	Domain string
	// Class is the failure class code, for example disk_full.
	Class string
}

// CertWriteSource lists domains whose newest certificate write failed and has not recovered.
type CertWriteSource interface {
	CertWriteFailures(ctx context.Context) ([]CertWriteFailure, error)
}

// EvaluateCertWriteFailing runs one KindCertWriteFailing rule. It is one platform rule,
// so a failing domain holds a single firing state instead of alerting every tick.
func EvaluateCertWriteFailing(ctx context.Context, source CertWriteSource, r Rule, now time.Time) (Rule, string, error) {
	rows, err := source.CertWriteFailures(ctx)
	if err != nil {
		return r, "", fmt.Errorf("alerting: evaluate rule %q: read certificate write failures: %w", r.ID, err)
	}
	bad := make([]string, 0, len(rows))
	for _, row := range rows {
		bad = append(bad, fmt.Sprintf("%s (%s)", row.Domain, strings.ReplaceAll(row.Class, "_", " ")))
	}
	sort.Strings(bad)
	next := r
	next.LastEvaluatedAt = &now
	v := float64(len(bad))
	next.LastValue = &v
	var notice string
	if len(bad) > 0 {
		notice = "Certificates could not be saved, renewals will stop until storage recovers: " + strings.Join(bad, "; ")
	}
	return advanceState(next, r, len(bad) > 0, 0, now), notice, nil
}
