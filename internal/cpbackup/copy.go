package cpbackup

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// copyBackup sends the same ciphertext and manifest to the second destination. A failure is
// recorded for the status and alerts, never returned: the primary backup already succeeded.
func (s *Service) copyBackup(ctx context.Context, cfg store.CPDRSettings, installID, dataKey, cipherPath string, m Manifest, at time.Time) {
	if cfg.CopyTargetID == "" {
		return
	}
	err := s.copyTo(ctx, cfg, installID, dataKey, cipherPath, m, at)
	msg := ""
	if err != nil {
		msg = err.Error()
		s.logger().Warn("copy control plane backup to second destination failed", slog.String("error", msg))
	}
	if recErr := s.Store.RecordCPDRCopy(context.WithoutCancel(ctx), at, dataKey, msg); recErr != nil {
		s.logger().Error("record control plane backup copy", slog.String("error", recErr.Error()))
	}
}

func (s *Service) copyTo(ctx context.Context, cfg store.CPDRSettings, installID, dataKey, cipherPath string, m Manifest, at time.Time) error {
	b, _, err := s.Dest.Open(ctx, cfg.CopyTargetID)
	if err != nil {
		return fmt.Errorf("open second destination: %w", err)
	}
	if err := upload(ctx, b, dataKey, cipherPath, m); err != nil {
		return err
	}
	ret := s.effective(cfg).Retention
	if _, err := pruneRemote(ctx, b, installPrefix(installID), ret, s.Opts.MaxPrune, s.Opts.OrphanAge, at); err != nil {
		s.logger().Warn("prune second destination backups failed", slog.String("error", err.Error()))
	}
	return nil
}

// copyLag is how long the newest backup has gone without a second copy.
func (s *Service) copyLag(cfg store.CPDRSettings, now time.Time) time.Duration {
	if cfg.CopyTargetID == "" || cfg.LastBackupAt.IsZero() || !cfg.LastCopyAt.Before(cfg.LastBackupAt) {
		return 0
	}
	return now.Sub(cfg.LastBackupAt)
}

// copyProblem is a one-line reason the second copy is failing or late, "" when fine or off.
func (s *Service) copyProblem(cfg store.CPDRSettings, now time.Time) string {
	if cfg.CopyTargetID == "" {
		return ""
	}
	if cfg.LastCopyError != "" {
		return "the copy of the control plane backup to the second destination failed: " + cfg.LastCopyError
	}
	if lag := s.copyLag(cfg, now); s.Opts.CopyLag > 0 && lag > s.Opts.CopyLag {
		return "the newest control plane backup has no copy at the second destination for " + lag.Round(time.Minute).String()
	}
	return ""
}

func (s *Service) copyStatus(ctx context.Context, cfg store.CPDRSettings, now time.Time) *CopyStatus {
	cs := &CopyStatus{TargetID: cfg.CopyTargetID, LastAt: timePtr(cfg.LastCopyAt), LastKey: cfg.LastCopyKey, LastError: cfg.LastCopyError}
	if _, loc, err := s.Dest.Open(ctx, cfg.CopyTargetID); err == nil {
		cs.TargetName = loc.Name
	}
	lag := s.copyLag(cfg, now)
	cs.LagSeconds = int64(lag.Seconds())
	cs.Behind = s.copyProblem(cfg, now) != ""
	return cs
}

// GameDayPreflight reads the primary destination the way a rebuild would: it lists the
// restorable backups and tries the drill identity on the newest. It never writes.
func (s *Service) GameDayPreflight(ctx context.Context, maxObjects, maxSnapshots int) (PreflightResult, error) {
	cfg, err := s.Store.GetCPDRSettings(ctx)
	if err != nil {
		return PreflightResult{}, fmt.Errorf("load settings: %w", err)
	}
	if cfg.TargetID == "" {
		return PreflightResult{}, ErrNotConfigured
	}
	b, _, err := s.Dest.Open(ctx, cfg.TargetID)
	if err != nil {
		return PreflightResult{}, fmt.Errorf("open destination: %w", err)
	}
	prefix := Prefix + "/"
	if cfg.InstallID != "" {
		prefix = installPrefix(cfg.InstallID)
	}
	return Preflight(ctx, b, PreflightOptions{Prefix: prefix, Identities: s.DrillIdentities, MaxObjects: maxObjects, MaxSnapshots: maxSnapshots, Now: s.now()})
}
