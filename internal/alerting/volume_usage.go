package alerting

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
	"github.com/glincker/levelrail/kit/cronexpr"
	"github.com/glincker/levelrail/kit/forecast"
)

// KindVolumeUsage fires when a volume is filling up, over budget, unmeasured or badly backed up.
const KindVolumeUsage Kind = "volume_usage"

// Volume size samples are stored under "volume:<app>/<volume>" so a size history is a plain metrics query.
const (
	MetricVolumeUsedBytes  = "volume_used_bytes"
	MetricVolumeTotalBytes = "volume_total_bytes"
	MetricVolumeFreeBytes  = "volume_free_bytes"
	volumeUsageLookback    = 10 * time.Minute
	volumeGrowthWindow     = 7 * 24 * time.Hour
)

// Volume reading states.
const (
	VolumeStatusOK         = "ok"
	VolumeStatusStale      = "stale"
	VolumeStatusUnmeasured = "unmeasured"
)

// VolumeRef names one volume the evaluator checks.
type VolumeRef struct {
	ID         string
	Name       string
	App        string
	NodeID     string
	DockerName string
}

// VolumeSource lists the volumes to check.
type VolumeSource interface {
	ListVolumes(ctx context.Context) ([]VolumeRef, error)
}

// ServiceVolumes lists every app volume under its logical name, the one the API takes.
func ServiceVolumes(svcs []store.DesiredService) []VolumeRef {
	var out []VolumeRef
	for _, s := range svcs {
		for _, v := range s.Volumes {
			name := strings.TrimPrefix(v.Name, "app-"+s.Name+"-")
			out = append(out, VolumeRef{ID: s.Name + "/" + name, Name: name, App: s.Name, NodeID: s.NodeID, DockerName: v.Name})
		}
	}
	return out
}

// VolumeResourceID is the metrics resource ID for a volume.
func VolumeResourceID(volumeID string) string { return "volume:" + volumeID }

// VolumePolicy holds the live alert limits; a zero limit turns that check off.
type VolumePolicy struct {
	ThresholdPercent     float64
	ForecastWarnDays     int
	GrowthBytesPerDay    int64
	BackupStaleIntervals int
	SampleInterval       time.Duration
	// Budgets maps "<app>/<volume>" to bytes.
	Budgets map[string]int64
}

// VolumeStatus is the latest reading of one volume.
type VolumeStatus struct {
	VolumeRef
	Status            string
	SampledAt         time.Time
	UsedBytes         int64
	TotalBytes        int64
	BudgetBytes       int64
	Percent           float64
	GrowthBytesPerDay float64
	// DaysUntilFull is nil when usage is flat, shrinking or the history is too short.
	DaysUntilFull *float64
}

type volumeSeries map[[2]string][]telemetry.Sample

func (s volumeSeries) QueryMetrics(_ context.Context, id, metric string, _, _ time.Time) ([]telemetry.Sample, error) {
	return s[[2]string{id, metric}], nil
}

// PrefetchVolumeMetrics reads every volume's series in one batch; a source without batch reads is returned as is.
// The result answers only the window ReadVolumeStatus asks for at the same now.
func PrefetchVolumeMetrics(ctx context.Context, metrics MetricsSource, vols []VolumeRef, now time.Time) (MetricsSource, error) {
	many, ok := metrics.(telemetry.ManyMetricsQuerier)
	if !ok || len(vols) == 0 {
		return metrics, nil
	}
	ids := make([]string, len(vols))
	for i, v := range vols {
		ids[i] = VolumeResourceID(v.ID)
	}
	names := []string{MetricVolumeUsedBytes, MetricVolumeTotalBytes, MetricVolumeFreeBytes}
	samples, err := many.QueryMetricsMany(ctx, ids, names, now.Add(-volumeGrowthWindow), now)
	if err != nil {
		return nil, err
	}
	series := volumeSeries{}
	for _, s := range samples {
		k := [2]string{s.ResourceID, s.Metric}
		series[k] = append(series[k], s)
	}
	for _, ss := range series {
		slices.SortStableFunc(ss, func(a, b telemetry.Sample) int { return a.Timestamp.Compare(b.Timestamp) })
	}
	return series, nil
}

// ReadVolumeStatus reads one volume's samples; a volume never measured is reported, not dropped.
func ReadVolumeStatus(ctx context.Context, metrics MetricsSource, v VolumeRef, p VolumePolicy, now time.Time) (VolumeStatus, error) {
	s := VolumeStatus{VolumeRef: v, Status: VolumeStatusUnmeasured, BudgetBytes: p.Budgets[v.ID]}
	id := VolumeResourceID(v.ID)
	from := now.Add(-volumeGrowthWindow)
	used, err := metrics.QueryMetrics(ctx, id, MetricVolumeUsedBytes, from, now)
	if err != nil || len(used) == 0 {
		return s, err
	}
	total, err := metrics.QueryMetrics(ctx, id, MetricVolumeTotalBytes, from, now)
	if err != nil {
		return s, err
	}
	last := used[len(used)-1]
	s.SampledAt, s.UsedBytes, s.Status = last.Timestamp, int64(last.Value), VolumeStatusOK
	// Two missed samples before a reading counts as stale.
	if now.Sub(last.Timestamp) > 2*p.SampleInterval+volumeUsageLookback {
		s.Status = VolumeStatusStale
	}
	if len(total) > 0 {
		s.TotalBytes = int64(total[len(total)-1].Value)
	}
	limit := float64(s.BudgetBytes)
	if limit <= 0 {
		limit = float64(s.TotalBytes)
	}
	if limit <= 0 {
		return s, nil
	}
	s.Percent = last.Value / limit * 100
	// Without a budget the volume can only grow into what the filesystem still has free.
	if s.BudgetBytes <= 0 {
		free, err := metrics.QueryMetrics(ctx, id, MetricVolumeFreeBytes, from, now)
		if err != nil {
			return s, err
		}
		if len(free) > 0 {
			limit = last.Value + free[len(free)-1].Value
		}
	}
	points := make([]forecast.Point, len(used))
	for i, u := range used {
		points[i] = forecast.Point{Timestamp: u.Timestamp, UsedBytes: u.Value}
	}
	if pr := forecast.Project(points, limit, now); pr != nil {
		days := pr.DaysUntilFull
		s.GrowthBytesPerDay, s.DaysUntilFull = pr.SlopeBytesPerDay, &days
	}
	return s, nil
}

// EvaluateVolumeUsage fires while any volume, of the scoped app when the rule has one, breaches a limit and resolves once none do.
// A failing query is logged and the volume skipped; backups may be nil.
func EvaluateVolumeUsage(ctx context.Context, vols VolumeSource, metrics MetricsSource, backups BackupSource, r Rule, p VolumePolicy, now time.Time, logger *slog.Logger) (Rule, []string, error) {
	if logger == nil {
		logger = slog.Default()
	}
	all, err := vols.ListVolumes(ctx)
	if err != nil {
		return r, nil, fmt.Errorf("alerting: evaluate rule %q: list volumes: %w", r.ID, err)
	}
	if app := r.scopedApp(); app != "" {
		all = slices.DeleteFunc(slices.Clone(all), func(v VolumeRef) bool { return v.App != app })
	}
	next := r
	next.LastEvaluatedAt = &now
	// A failed batch keeps the per volume reads, so one bad series cannot silence the rest.
	if batched, err := PrefetchVolumeMetrics(ctx, metrics, all, now); err != nil {
		logger.Warn("alerting: volume usage batch read failed", slog.String("error", err.Error()))
	} else {
		metrics = batched
	}

	var (
		notices []string
		maxPct  float64
		have    bool
		seen    = map[string]bool{}
	)
	for _, v := range all {
		// Services of one compose app can mount the same volume; report it once.
		if key := v.NodeID + "/" + v.DockerName; v.DockerName != "" {
			if seen[key] {
				continue
			}
			seen[key] = true
		}
		s, err := ReadVolumeStatus(ctx, metrics, v, p, now)
		if err != nil {
			logger.Warn("alerting: volume usage query failed, skipping volume", slog.String("volume_id", v.ID), slog.String("error", err.Error()))
			continue
		}
		if s.Status == VolumeStatusOK && s.Percent > 0 && (!have || s.Percent > maxPct) {
			maxPct, have = s.Percent, true
		}
		notices = append(notices, volumeNotices(s, p, now)...)
		if backups != nil && p.BackupStaleIntervals > 0 {
			n, err := volumeBackupNotice(ctx, backups, v, p.BackupStaleIntervals, now)
			if err != nil {
				logger.Warn("alerting: volume backup check failed", slog.String("volume_id", v.ID), slog.String("error", err.Error()))
			} else if n != "" {
				notices = append(notices, n)
			}
		}
	}
	if have {
		next.LastValue = &maxPct
	}
	return advanceState(next, r, len(notices) > 0, 0, now), notices, nil
}

func volumeNotices(s VolumeStatus, p VolumePolicy, now time.Time) []string {
	const gib = float64(1 << 30)
	switch s.Status {
	case VolumeStatusUnmeasured:
		return nil
	case VolumeStatusStale:
		return []string{fmt.Sprintf("%s: no size reading for %s, check that its node is online and its agent is current", s.ID, now.Sub(s.SampledAt).Round(time.Minute))}
	}
	var out []string
	if p.ThresholdPercent > 0 && s.Percent >= p.ThresholdPercent {
		of := "of its filesystem"
		if s.BudgetBytes > 0 {
			of = "of its size budget"
		}
		out = append(out, fmt.Sprintf("%s: volume %.1f%% used %s (threshold %.1f%%)", s.ID, s.Percent, of, p.ThresholdPercent))
	}
	if p.ForecastWarnDays > 0 && s.DaysUntilFull != nil && *s.DaysUntilFull <= float64(p.ForecastWarnDays) {
		out = append(out, fmt.Sprintf("%s: full in about %.0f days at %.2f GiB per day", s.ID, *s.DaysUntilFull, s.GrowthBytesPerDay/gib))
	}
	if p.GrowthBytesPerDay > 0 && s.GrowthBytesPerDay >= float64(p.GrowthBytesPerDay) {
		out = append(out, fmt.Sprintf("%s: growing %.2f GiB per day (limit %.2f GiB)", s.ID, s.GrowthBytesPerDay/gib, float64(p.GrowthBytesPerDay)/gib))
	}
	return out
}

// volumeBackupNotice is empty for an unscheduled, paused or recent enough backup.
func volumeBackupNotice(ctx context.Context, src BackupSource, v VolumeRef, intervals int, now time.Time) (string, error) {
	cfg, err := src.GetServiceVolumeBackupSchedule(ctx, v.App, v.Name)
	if errors.Is(err, store.ErrServiceVolumeBackupNotFound) {
		return "", nil
	}
	if err != nil || cfg.BackupPaused || cfg.BackupSchedule == "" {
		return "", err
	}
	history, err := src.ListServiceVolumeBackupHistory(store.ScheduledBackupsOnly(ctx), v.App, v.Name, backupMissingHistoryLookback, nil)
	if err != nil || len(history) == 0 {
		return "", err
	}
	sched, err := cronexpr.Parse(cfg.BackupSchedule)
	if err != nil {
		return "", err
	}
	first := sched.Next(now)
	interval := sched.Next(first).Sub(first)
	// BackupOverdue already allows one interval, so the grace adds the rest.
	overdue, anchor, ok, err := BackupOverdue(history, cfg.BackupSchedule, "", time.Duration(intervals-1)*interval, now)
	if err != nil || !overdue {
		return "", err
	}
	return backupMissingNotice(v.ID, history[0].Status, anchor, ok, now), nil
}

// VolumeSizeHistory returns used-byte samples for one volume, oldest first, for the size history view.
func VolumeSizeHistory(ctx context.Context, metrics MetricsSource, volumeID string, from, to time.Time) ([]telemetry.Sample, error) {
	return metrics.QueryMetrics(ctx, VolumeResourceID(volumeID), MetricVolumeUsedBytes, from, to)
}
