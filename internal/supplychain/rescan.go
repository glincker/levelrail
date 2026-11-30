package supplychain

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// BusyGate reports whether the host is too busy to start a scan.
type BusyGate func(ctx context.Context) bool

// SetBusyGate makes rescans skip while the host is under pressure.
func (s *Service) SetBusyGate(g BusyGate) {
	s.busy.Store(&g)
}

func (s *Service) hostBusy(ctx context.Context) bool {
	g := s.busy.Load()
	return g != nil && *g != nil && (*g)(ctx)
}

func (s *Service) rescanSettings(ctx context.Context) (interval time.Duration, limit int) {
	if s.deps.Live == nil {
		return 0, 0
	}
	h := s.deps.Live.Int(ctx, runtimesettings.KeyScanRescanHours)
	return time.Duration(h) * time.Hour, s.deps.Live.Int(ctx, runtimesettings.KeyScanRescanMaxPerPass)
}

// criticalIDs lists the critical finding IDs of scan that no live exception covers, sorted.
func (s *Service) criticalIDs(ctx context.Context, app string, scan *ScanSummary) []string {
	if scan == nil {
		return nil
	}
	excepted, _ := s.exceptionsFor(ctx, app, scan)
	skip := map[string]bool{}
	for _, e := range excepted {
		skip[strings.ToUpper(e.VulnID)] = true
	}
	var out []string
	for _, g := range scan.Gating {
		if g.Severity == SeverityCritical && !skip[strings.ToUpper(g.ID)] {
			out = append(out, g.ID)
		}
	}
	sort.Strings(out)
	return out
}

// RescanPass rescans the serving release of apps that are due, one scan at a
// time, from the stored SBOM. It does nothing while the interval setting is 0
// or the host is busy, and scans at most max apps per pass.
func (s *Service) RescanPass(ctx context.Context) {
	if !s.cfg.Enabled || s.deps.Rescan == nil {
		return
	}
	interval, limit := s.rescanSettings(ctx)
	if interval <= 0 || limit <= 0 {
		return
	}
	apps, err := s.deps.Rescan.RescanApps(ctx)
	if err != nil {
		s.log.Warn("supplychain: list rescan apps failed", slog.String("error", err.Error()))
		return
	}
	scanned := 0
	for _, app := range apps {
		if ctx.Err() != nil || scanned >= limit {
			return
		}
		if s.hostBusy(ctx) {
			s.log.Debug("supplychain: rescan skipped, host is busy")
			return
		}
		if s.rescanApp(ctx, app, interval) {
			scanned++
		}
	}
}

// rescanApp reports whether it ran a scanner container.
func (s *Service) rescanApp(ctx context.Context, app string, interval time.Duration) bool {
	warn := func(msg string, err error) {
		s.log.Warn("supplychain: "+msg, slog.String("app", app), slog.String("error", err.Error()))
	}
	settings, err := s.effectiveSettings(ctx, app)
	if err != nil || !settings.Enabled {
		return false
	}
	attemptID, err := s.deps.Rescan.ServingAttempt(ctx, app)
	if err != nil {
		warn("find serving release failed", err)
		return false
	}
	if attemptID == "" {
		return false
	}
	rec, err := s.deps.Store.GetRecord(ctx, attemptID)
	if err != nil || !rec.HasSBOM() {
		return false
	}
	row, found, err := s.deps.Rescan.GetRescan(ctx, app)
	if err != nil {
		warn("load rescan baseline failed", err)
		return false
	}
	needBaseline := false
	if !found || row.AttemptID != attemptID {
		// A new release starts from what its own deploy scan found, so only later findings alert.
		row = RescanRow{App: app, AttemptID: attemptID, ScannedAt: s.now().Add(-2 * interval)}
		if rec.ScanStatus == ScanOK && rec.Scan != nil {
			ids := s.criticalIDs(ctx, app, rec.Scan)
			row.Baseline, row.Current, row.ScannedAt = ids, ids, rec.ScannedAt
			if err := s.deps.Rescan.SaveRescan(ctx, row); err != nil {
				warn("save rescan baseline failed", err)
				return false
			}
		} else {
			needBaseline = true
		}
	}
	if s.now().Sub(row.ScannedAt) < interval {
		return false
	}
	sbom, err := s.fs.Read(app, attemptID)
	if err != nil {
		if !errors.Is(err, ErrNotFound) {
			warn("read sbom failed", err)
		}
		return false
	}
	scan, scanErr := s.scanAndStore(ctx, &rec, sbom)
	row.ScannedAt = s.now()
	if scanErr != nil {
		warn("rescan did not complete", scanErr)
		if serr := s.deps.Rescan.SaveRescan(ctx, row); serr != nil {
			warn("save rescan time failed", serr)
		}
		return true
	}
	row.Current = s.criticalIDs(ctx, app, scan)
	if needBaseline {
		// No deploy-time scan existed, so the first rescan is the baseline rather than an alert.
		row.Baseline = row.Current
	}
	if err := s.deps.Rescan.SaveRescan(ctx, row); err != nil {
		warn("save rescan result failed", err)
	}
	return true
}

// NewCriticalHit is an app whose serving release gained critical findings.
type NewCriticalHit struct {
	App string
	IDs []string
}

// NewCriticals lists apps with critical findings the deploy-time scan did not
// have. It reports nothing while rescanning is off, so the alert then resolves.
func (s *Service) NewCriticals(ctx context.Context) ([]NewCriticalHit, error) {
	if s.deps.Rescan == nil {
		return nil, nil
	}
	if interval, _ := s.rescanSettings(ctx); interval <= 0 {
		return nil, nil
	}
	rows, err := s.deps.Rescan.ListRescans(ctx)
	if err != nil {
		return nil, err
	}
	var out []NewCriticalHit
	for _, r := range rows {
		if ids := r.NewCriticals(); len(ids) > 0 {
			out = append(out, NewCriticalHit{App: r.App, IDs: ids})
		}
	}
	return out, nil
}
