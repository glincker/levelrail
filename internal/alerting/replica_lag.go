package alerting

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// KindReplicaLag is platform-wide: it fires while a read copy's replay lag is past the limit.
const KindReplicaLag Kind = "replica_lag"

// ReplicaLag is one read copy's last reported replay lag.
type ReplicaLag struct {
	Database string
	NodeID   string
	// LagSeconds is nil while the lag is unknown.
	LagSeconds *int64
}

// ReplicaLagSource lists every read copy with its replay lag.
type ReplicaLagSource interface {
	ReplicaLags(ctx context.Context) ([]ReplicaLag, error)
}

// SetReplicaLag enables kind=replica_lag rules; limit is read on every tick and 0 turns the check off.
func (e *Engine) SetReplicaLag(src ReplicaLagSource, limitSeconds func(context.Context) int) {
	// ref: 126d509e11be
	e.replicaLag, e.replicaLagLimit = src, limitSeconds
}

// EvaluateReplicaLag runs one KindReplicaLag rule. An unknown lag does not count; a copy that stopped
// replaying is reported by the database_copy_broken attention item instead.
func EvaluateReplicaLag(ctx context.Context, source ReplicaLagSource, limitSeconds int, r Rule, now time.Time) (Rule, string, error) {
	next := r
	next.LastEvaluatedAt = &now
	if limitSeconds <= 0 {
		next.PendingSince, next.Firing, next.FiringSince = nil, false, nil
		return next, "", nil
	}
	copies, err := source.ReplicaLags(ctx)
	if err != nil {
		return r, "", fmt.Errorf("alerting: evaluate rule %q: read replica lag: %w", r.ID, err)
	}
	var bad []string
	for _, c := range copies {
		if c.LagSeconds == nil || *c.LagSeconds <= int64(limitSeconds) {
			continue
		}
		bad = append(bad, fmt.Sprintf("%s: the copy on %s is %d seconds behind, limit is %d", c.Database, c.NodeID, *c.LagSeconds, limitSeconds))
	}
	v := float64(len(bad))
	next.LastValue = &v
	var notice string
	if len(bad) > 0 {
		notice = "replica lag: " + strings.Join(bad, "; ")
	}
	return advanceState(next, r, len(bad) > 0, 0, now), notice, nil
}
