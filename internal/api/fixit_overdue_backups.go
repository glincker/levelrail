package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/store"
)

type overdueVolumeLister interface {
	ListScheduledServiceVolumes(ctx context.Context) ([]store.ServiceVolumeBackupConfig, error)
}

type overdueVolume struct {
	cfg    store.ServiceVolumeBackupConfig
	docker string
	item   attention.Item
}

func backupGrace() time.Duration {
	// ref: b25c051bcd25
	return envDuration(envAttentionBackupGrace, alerting.DefaultBackupMissingGracePeriod)
}

// overdueVolumeBackups returns the late volume schedules and how many are active; paused and stopped apps are left out.
func (rt *Router) overdueVolumeBackups(ctx context.Context, grace time.Duration, now time.Time) ([]overdueVolume, int, error) {
	lister, ok := rt.serviceVolumeBackupSchedule.(overdueVolumeLister)
	if !ok {
		return nil, 0, nil
	}
	cfgs, err := lister.ListScheduledServiceVolumes(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("list scheduled volumes: %w", err)
	}
	var out []overdueVolume
	scheduled := 0
	for _, cfg := range cfgs {
		svc, err := rt.apps.GetDesiredService(ctx, cfg.ServiceName)
		if errors.Is(err, store.ErrServiceNotFound) {
			continue
		}
		if err != nil {
			return nil, 0, fmt.Errorf("load app %q: %w", cfg.ServiceName, err)
		}
		docker, found := store.ServiceVolumeDockerName(*svc, cfg.VolumeName)
		if !found || cfg.BackupPaused || svc.Suspended || svc.Replicas == 0 {
			continue
		}
		scheduled++
		history, err := rt.serviceVolumeBackupHistory.ListServiceVolumeBackupHistory(store.ScheduledBackupsOnly(ctx), cfg.ServiceName, cfg.VolumeName, attentionBackupLookback, nil)
		if err != nil {
			return nil, 0, fmt.Errorf("list volume history %q: %w", cfg.ServiceName, err)
		}
		if len(history) == 0 {
			continue
		}
		overdue, anchor, succeeded, err := alerting.BackupOverdue(history, cfg.BackupSchedule, cfg.BackupTimezone, grace, now)
		if err != nil || !overdue {
			continue
		}
		since := anchor.UTC().Format(time.RFC3339)
		detail := "no successful backup since " + since + ", later than its schedule expects"
		if !succeeded {
			detail = "every recent backup attempt failed, the oldest was " + since
		}
		item := feedItem(attention.Warning, attention.KindBackupOverdue, cfg.ServiceName+"/"+cfg.VolumeName, detail,
			map[string]string{"since": since, "resource": "volume", "app": cfg.ServiceName, "volume": cfg.VolumeName})
		// The kind's own link and advice are for databases.
		item.Link, item.Action, item.Command = "/apps/"+cfg.ServiceName, "Open the app and back up the volume", ""
		out = append(out, overdueVolume{cfg: cfg, docker: docker, item: item})
	}
	return out, scheduled, nil
}

func (rt *Router) volumeBackupAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	if !hasAbility(abilities, AbilityRead) {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	vols, _, err := rt.overdueVolumeBackups(r.Context(), backupGrace(), now)
	if err != nil {
		rt.logger.Warn("api: attention feed: late volume backups failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, v := range vols {
		if canSee(v.cfg.ServiceName) {
			items = append(items, v.item)
		}
	}
	return items
}

func (rt *Router) overdueBackups(ctx context.Context) ([]fixit.OverdueBackup, error) {
	grace, now := backupGrace(), time.Now()
	var out []fixit.OverdueBackup
	if rt.databases != nil {
		dbs, err := rt.databases.ListDesiredDatabases(ctx)
		if err != nil {
			return nil, fmt.Errorf("list databases: %w", err)
		}
		for _, d := range rt.withoutPendingDatabases(ctx, dbs) {
			if it, ok := rt.backupOverdueItem(ctx, d, grace, now); ok {
				out = append(out, fixit.OverdueBackup{Name: d.Name, Detail: it.Detail})
			}
		}
	}
	vols, _, err := rt.overdueVolumeBackups(ctx, grace, now)
	if err != nil {
		return nil, err
	}
	for _, v := range vols {
		out = append(out, fixit.OverdueBackup{Name: v.cfg.ServiceName, Volume: v.cfg.VolumeName, Detail: v.item.Detail})
	}
	return out, nil
}

// runOverdueBackup takes one late backup on its assigned target and waits for it to finish.
func (rt *Router) runOverdueBackup(ctx context.Context, b fixit.OverdueBackup) error {
	if err := rt.diskGuard.Refuse(diskguard.OpBackup); err != nil {
		return err
	}
	if err := backup.CheckWorkDirSpace(); err != nil {
		return err
	}
	historyID, err := randomBackupHistoryID()
	if err != nil {
		return fmt.Errorf("generate backup id: %w", err)
	}
	if b.Volume != "" {
		return rt.runOverdueVolumeBackup(ctx, historyID, b)
	}
	return rt.runOverdueDatabaseBackup(ctx, historyID, b.Name)
}

func (rt *Router) runOverdueDatabaseBackup(ctx context.Context, historyID, name string) error {
	if rt.backupRunner == nil {
		return fixit.ErrCannotFixHere
	}
	d, err := rt.databases.GetDesiredDatabase(ctx, name)
	if err != nil {
		return fmt.Errorf("load database: %w", err)
	}
	endRun, free := backup.TryClaimBackup(name)
	if !free {
		return fmt.Errorf("a restore or import is running: %w", fixit.ErrBackupRunning)
	}
	defer endRun()
	if _, busy := rt.databaseBackups.LoadOrStore(name, struct{}{}); busy {
		return fixit.ErrBackupRunning
	}
	defer rt.databaseBackups.Delete(name)
	history, err := rt.backupHistory.ListBackupHistory(ctx, name, defaultBackupHistoryLimit, nil)
	if err != nil {
		return fmt.Errorf("list backup history: %w", err)
	}
	for _, h := range history {
		if backupStillRunning(h) && d.OwnsBackup(h.InstanceID, h.StartedAt) {
			return fixit.ErrBackupRunning
		}
	}
	return rt.backupRunner.RunBackup(ctx, historyID, name, d.Engine, databaseContainerName(name), d.BackupTargetID)
}

func (rt *Router) runOverdueVolumeBackup(ctx context.Context, historyID string, b fixit.OverdueBackup) error {
	if rt.serviceVolumeBackupRunner == nil {
		return fixit.ErrCannotFixHere
	}
	if busy, ok := rt.serviceVolumeBackupRunner.(volumeBackupBusyChecker); ok && busy.VolumeBackupRunning(b.Name, b.Volume) {
		return fixit.ErrBackupRunning
	}
	restores, _ := rt.interruptedStore()
	if err := backup.CheckVolumeSettled(ctx, restores, b.Name, b.Volume); errors.Is(err, backup.ErrVolumeUnsettled) {
		return fmt.Errorf("a restore or import is unfinished: %w", fixit.ErrBackupRunning)
	} else if err != nil {
		return err
	}
	history, err := rt.serviceVolumeBackupHistory.ListServiceVolumeBackupHistory(ctx, b.Name, b.Volume, defaultBackupHistoryLimit, nil)
	if err != nil {
		return fmt.Errorf("list backup history: %w", err)
	}
	for _, h := range history {
		if backupStillRunning(h) {
			return fixit.ErrBackupRunning
		}
	}
	cfg, err := rt.serviceVolumeBackupSchedule.GetServiceVolumeBackupSchedule(ctx, b.Name, b.Volume)
	if err != nil {
		return fmt.Errorf("load volume schedule: %w", err)
	}
	svc, err := rt.apps.GetDesiredService(ctx, b.Name)
	if err != nil {
		return fmt.Errorf("load app: %w", err)
	}
	docker, found := store.ServiceVolumeDockerName(*svc, b.Volume)
	if !found {
		return errors.New("the app no longer has this volume")
	}
	return rt.serviceVolumeBackupRunner.RunVolumeBackup(ctx, historyID, b.Name, b.Volume, docker, cfg.BackupTargetID, cfg.SqlitePath)
}

func backupStillRunning(h store.BackupHistory) bool {
	at, err := time.Parse(time.RFC3339, h.StartedAt)
	return h.Status == store.BackupStatusRunning && err == nil && at.After(time.Now().Add(-backup.StaleRunningFromEnv(os.LookupEnv)))
}

type overdueViewerKey struct{}

type overdueReportKey struct{}

// withOverdueViewer lets the fix name only what this caller may read; on error it names nothing.
func (rt *Router) withOverdueViewer(ctx context.Context, r *http.Request) context.Context {
	canApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: late backups: app visibility failed", slog.String("error", err.Error()))
		return ctx
	}
	canDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: late backups: database visibility failed", slog.String("error", err.Error()))
		return ctx
	}
	return context.WithValue(ctx, overdueViewerKey{}, func(b fixit.OverdueBackup) bool {
		if b.Volume != "" {
			return canApp(b.Name)
		}
		return canDB(b.Name)
	})
}

// redactOverdueAttempts drops per item results, which name resources, for callers below root.
func (rt *Router) redactOverdueAttempts(r *http.Request, v *fixit.View) {
	if v.ID != fixit.OverdueBackupsFixID || rt.callerIsRoot(r) {
		return
	}
	attempts := make([]fixit.Attempt, len(v.Attempts))
	for i, a := range v.Attempts {
		a.Detail = ""
		attempts[i] = a
	}
	v.Attempts = attempts
	if v.LastTried != nil {
		last := *v.LastTried
		last.Detail = ""
		v.LastTried = &last
	}
}

func (rt *Router) overdueBackupsFix() fixit.Fix {
	return fixit.OverdueBackupsFix(fixit.OverdueBackupsDeps{
		List: rt.overdueBackups,
		Visible: func(ctx context.Context) func(fixit.OverdueBackup) bool {
			see, _ := ctx.Value(overdueViewerKey{}).(func(fixit.OverdueBackup) bool)
			return see
		},
		Run: rt.runOverdueBackup,
		Report: func(ctx context.Context, summary string) {
			if out, ok := ctx.Value(overdueReportKey{}).(*string); ok {
				*out = summary
			}
		},
		Blocked: func() string {
			if rt.backupRunner == nil && rt.serviceVolumeBackupRunner == nil {
				return "backups are not configured on this control plane: set a master key"
			}
			return ""
		},
	})
}
