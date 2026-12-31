package termrec

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// ServiceSettings reads the policy from runtime settings.
type ServiceSettings struct{ Svc *runtimesettings.Service }

// Limits implements Settings. When the policy cannot be read, recording is required.
func (s ServiceSettings) Limits(ctx context.Context) Limits {
	enabled, enabledErr := s.Svc.ValueChecked(ctx, runtimesettings.KeyTerminalRecordingEnabled)
	required, requiredErr := s.Svc.ValueChecked(ctx, runtimesettings.KeyTerminalRecordingRequired)
	unknown := enabledErr != nil || requiredErr != nil
	return Limits{
		Enabled:         unknown || enabled == "true",
		Required:        unknown || required == "true",
		MaxSessionBytes: int64(s.Svc.Int(ctx, runtimesettings.KeyTerminalRecordingMaxSessionMB)) << 20,
		QueueChunks:     s.Svc.Int(ctx, runtimesettings.KeyTerminalRecordingQueueChunks),
		MaxChunks:       maxSessionChunks,
	}
}

// Retention returns how long recordings are kept and how large one app's, and all apps' together, may grow.
func (s ServiceSettings) Retention(ctx context.Context) (keep time.Duration, maxAppBytes, maxTotalBytes int64) {
	return time.Duration(s.Svc.Int(ctx, runtimesettings.KeyTerminalRecordingRetentionDays)) * 24 * time.Hour,
		int64(s.Svc.Int(ctx, runtimesettings.KeyTerminalRecordingMaxAppMB)) << 20,
		int64(s.Svc.Int(ctx, runtimesettings.KeyTerminalRecordingMaxTotalMB)) << 20
}

// Pruner removes old recordings; *store.DB satisfies it.
type Pruner interface {
	PruneTerminalRecordings(ctx context.Context, cutoff time.Time, maxAppBytes, maxTotalBytes int64, audit func(store.TerminalRecording) (store.AuditEntry, error)) ([]store.TerminalRecording, error)
}

// RunSweeper prunes on a timer until ctx ends. audit builds the entry saved with each recording removed for size.
func RunSweeper(ctx context.Context, p Pruner, set ServiceSettings, first, every time.Duration, audit func(store.TerminalRecording) (store.AuditEntry, error), logger *slog.Logger) {
	timer := time.NewTimer(first)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		keep, maxAppBytes, maxTotalBytes := set.Retention(ctx)
		var cutoff time.Time
		if keep > 0 {
			cutoff = time.Now().Add(-keep)
		}
		removed, err := p.PruneTerminalRecordings(ctx, cutoff, maxAppBytes, maxTotalBytes, audit)
		if err != nil {
			logger.Warn("termrec: sweep failed", slog.String("error", err.Error()))
		}
		if len(removed) > 0 {
			logger.Info("termrec: removed recordings over the size limit", slog.Int("count", len(removed)))
		}
		timer.Reset(every)
	}
}
