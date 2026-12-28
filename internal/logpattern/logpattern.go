// Package logpattern finds error lines that first appeared after an app's last deploy.
package logpattern

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

const (
	minSpan = 10 * time.Minute
	maxRows = 20000
)

// Mutes persists silenced patterns.
type Mutes interface {
	SetLogPatternMute(ctx context.Context, app, signatureID, at string, muted bool) error
	ListLogPatternMutes(ctx context.Context, app string) (map[string]bool, error)
}

// Result is the new patterns of one app since a deploy.
type Result struct {
	Patterns []telemetry.Signature
	// Muted counts new patterns hidden by a mute.
	Muted int
}

// NewSince compares error signatures in [deployedAt, now] with the equally long span before it.
func NewSince(ctx context.Context, src telemetry.BoundedLogQuerier, resourceID string, muted map[string]bool, deployedAt, now time.Time) (Result, error) {
	// ref: a621e836545b
	span := max(now.Sub(deployedAt), minSpan)
	opts := telemetry.SignatureOptions{MinLevel: telemetry.LevelError}
	after, _, err := telemetry.QueryLogsBounded(ctx, src, resourceID, deployedAt, deployedAt.Add(span), "", maxRows)
	if err != nil && len(after) == 0 {
		return Result{}, fmt.Errorf("logpattern: read after deploy: %w", err)
	}
	cur := telemetry.AggregateSignatures(after, deployedAt, deployedAt.Add(span), opts)
	if len(cur) == 0 {
		return Result{}, nil
	}
	before, _, err := telemetry.QueryLogsBounded(ctx, src, resourceID, deployedAt.Add(-span), deployedAt, "", maxRows)
	if err != nil && len(before) == 0 {
		return Result{}, fmt.Errorf("logpattern: read before deploy: %w", err)
	}
	// Without earlier lines every pattern would look new.
	if len(before) == 0 {
		return Result{}, nil
	}
	telemetry.MarkNewSignatures(cur, telemetry.AggregateSignatures(before, deployedAt.Add(-span), deployedAt, opts))
	res := Result{}
	for _, s := range cur {
		switch {
		case !s.New:
		case muted[s.ID]:
			res.Muted++
		default:
			res.Patterns = append(res.Patterns, s)
		}
	}
	slices.SortStableFunc(res.Patterns, func(a, b telemetry.Signature) int { return b.Count - a.Count })
	return res, nil
}
