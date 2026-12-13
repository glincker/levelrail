package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/store"
)

const waitReasonPrefix = "waiting for a node: "

var errRunsOnUnplaced = errors.New("runs_on needs a build node with those labels, and no build placement is configured")

// WaitError is a placer saying matching nodes exist but none can take the job now, so it stays queued.
type WaitError struct{ Reason string }

func (e *WaitError) Error() string { return e.Reason }

// ParseRunsOn turns "key" and "key=value" entries into wanted node labels; an empty value means any.
func ParseRunsOn(entries []string) (map[string]string, error) {
	// ref: e7a74a86b575
	if len(entries) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(entries))
	for _, e := range entries {
		k, v, hasValue := strings.Cut(e, "=")
		check := v
		if !hasValue {
			check = "any"
		}
		if err := placement.ValidateLabels(map[string]string{k: check}); err != nil {
			return nil, fmt.Errorf("runs_on %q: %w", e, err)
		}
		if _, dup := out[k]; dup {
			return nil, fmt.Errorf("runs_on names label %q twice", k)
		}
		out[k] = v
	}
	return out, nil
}

// waitForNode keeps a job pending with the reason, so the next tick tries again.
func (e *Engine) waitForNode(ctx context.Context, j store.PipelineJob, why string) {
	e.waitSeq++
	reason := fmt.Sprintf("%s%s (queue position %d)", waitReasonPrefix, why, e.waitSeq)
	if j.Reason == reason {
		return
	}
	if err := e.cfg.Store.SetPipelineJobStatus(ctx, j.ID, store.PipelineStatusPending, reason, "", j.Attempt, nil, nil); err != nil {
		e.cfg.Logger.Warn("pipeline: record node wait failed", slog.String("job_id", j.ID), slog.String("error", err.Error()))
	}
}

// refuseNode applies the fork and pool rules to the node a job is about to run on.
func (e *Engine) refuseNode(ctx context.Context, run store.PipelineRun, nodeID string) error {
	if err := e.refuseForkNode(ctx, run, nodeID); err != nil {
		return err
	}
	if e.cfg.NodePool == nil {
		return nil
	}
	return e.cfg.NodePool(ctx, nodeID, run.Isolation != "")
}
