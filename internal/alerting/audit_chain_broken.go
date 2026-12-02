package alerting

import (
	"context"
	"fmt"
	"time"
)

// AuditChainStatus is the newest scheduled audit chain verification.
type AuditChainStatus struct {
	// Checked is false until the first scheduled verification has finished.
	Checked  bool
	OK       bool
	FirstSeq int64
	Reason   string
}

// AuditChainSource returns the newest scheduled verification result.
type AuditChainSource interface {
	AuditChainStatus(ctx context.Context) (AuditChainStatus, error)
}

// EvaluateAuditChainBroken runs one KindAuditChainBroken rule. It fires while the newest
// scheduled verification found a break and resolves when a later one passes.
func EvaluateAuditChainBroken(ctx context.Context, source AuditChainSource, r Rule, now time.Time) (Rule, string, error) {
	st, err := source.AuditChainStatus(ctx)
	if err != nil {
		return r, "", fmt.Errorf("alerting: evaluate rule %q: read audit chain status: %w", r.ID, err)
	}
	next := r
	next.LastEvaluatedAt = &now
	broken := st.Checked && !st.OK
	v := 0.0
	var notice string
	if broken {
		v = 1
		notice = fmt.Sprintf("audit log chain is broken at sequence %d: %s", st.FirstSeq, st.Reason)
	}
	next.LastValue = &v
	return advanceState(next, r, broken, 0, now), notice, nil
}
