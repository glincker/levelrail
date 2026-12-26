package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"filippo.io/age"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// drillSchedulerInterval is how often the drill scheduler looks for due work;
// each resource is drilled on its own, much longer, interval.
const drillSchedulerInterval = 15 * time.Minute

// processStartedAt predates every run this process can own.
var processStartedAt = time.Now()

func backupDataDir() string {
	if d := os.Getenv("APP_DATA_DIR"); d != "" {
		return d
	}
	return defaultDataDir
}

// newVolumeBackupOptions builds the sealed volume backup behavior: encryption
// key, budgets and pre/post hooks resolved against the app's own container.
func newVolumeBackupOptions(db *store.DB, local docker.Runtime, registry *agent.Registry, logger *slog.Logger, settings func() *runtimesettings.Service) (*backup.VolumeBackupOptions, error) {
	sealer, err := backup.LoadSealer(os.LookupEnv, backupDataDir())
	if err != nil {
		return nil, fmt.Errorf("load backup encryption key: %w", err)
	}
	opts := &backup.VolumeBackupOptions{Sealer: sealer, Policies: db, Logger: logger}
	opts.OptionsFromEnv(os.LookupEnv)
	quiescer := &backup.ContainerQuiescer{Logger: logger, Owed: db, Resolve: func(ctx context.Context, serviceName string) (docker.Runtime, string, error) {
		svc, err := db.GetDesiredService(ctx, serviceName)
		if err != nil {
			return nil, "", fmt.Errorf("load app %q: %w", serviceName, err)
		}
		rt, err := resolveNodeTransport(local, registry, svc.NodeID)
		if err != nil {
			return nil, "", fmt.Errorf("reach node of %q: %w", serviceName, err)
		}
		name := application.ContainerName(svc.Name, application.NameImage(*svc), svc.RestartNonce)
		st, err := rt.InspectByName(ctx, name)
		if err != nil {
			return nil, "", fmt.Errorf("inspect container of %q: %w", serviceName, err)
		}
		if st == nil || !st.Running {
			return nil, "", fmt.Errorf("app %q is not running", serviceName)
		}
		return rt, st.ID, nil
	}}
	quiescer.HookBudgetsFromEnv(os.LookupEnv)
	quiescer.Budgets = func(ctx context.Context) (time.Duration, int64) {
		rs := settings()
		if rs == nil {
			return 0, 0
		}
		return time.Duration(rs.Int(ctx, runtimesettings.KeyBackupHookTimeoutSeconds)) * time.Second,
			int64(rs.Int(ctx, runtimesettings.KeyBackupHookMaxOutputBytes))
	}
	opts.Quiesce = quiescer
	return opts, nil
}

// appVolumeNodes finds the runtime of the node each app's volumes are on.
func appVolumeNodes(db *store.DB, local docker.Runtime, registry *agent.Registry) backup.VolumeNodeFunc {
	return backup.AppVolumeNodes(db, func(nodeID string) (docker.Runtime, error) {
		return resolveNodeTransport(local, registry, nodeID)
	})
}

// backupIdentities returns the age identities that decrypt sealed backups.
func backupIdentities(r *backup.Runner) []age.Identity {
	if r == nil || r.Volume == nil || r.Volume.Sealer == nil {
		return nil
	}
	return r.Volume.Sealer.Identities
}

// backupCreds lets backup work follow a target's saved connection. The interface stays nil without
// a master key, so callers can keep comparing it to nil. Never hand it to the application
// reconciler: that would put an account wide key into app env.
func backupCreds(db *store.DB, mgr *secrets.Manager) backup.SecretsResolver {
	if mgr == nil {
		return nil
	}
	return &objectstore.StorageCreds{Store: db, Secrets: mgr}
}

// runCancels is the one registry backups, restores and drills share, so the API can cancel any of them.
func runCancels(runner *backup.Runner) *backup.RunCancels {
	if runner == nil {
		return nil
	}
	return runner.Cancels
}

// newBackupProtection builds the health, drill and restore-to service shared
// by the API and the drill scheduler.
func newBackupProtection(db *store.DB, creds backup.SecretsResolver, client *docker.Client, storage backup.Routed, runner *backup.Runner, logger *slog.Logger) *backup.Protection {
	var sealer *backup.Sealer
	if runner != nil && runner.Volume != nil {
		sealer = runner.Volume.Sealer
	}
	drills := &backup.DrillRunner{
		Store:      db,
		Secrets:    creds,
		Downloader: storage,
		Prober:     storage,
		Restorer:   &backup.ContainerVolumeRestorer{Runtime: client},
		Archiver:   &backup.ContainerVolumeArchiver{Runtime: client},
		Volumes:    client,
		Remover:    client,
		Runtime:    client,
		DBRestorer: &backup.ContainerRestorer{Runtime: client, Fences: db},
		DBInfo: func(ctx context.Context, name string) (string, string, error) {
			d, err := db.GetDesiredDatabase(ctx, name)
			if err != nil {
				return "", "", err
			}
			return d.Engine, d.Version, nil
		},
		ImageFor: database.ImageRef,
		Logger:   logger,
	}
	drills.Cancels = runCancels(runner)
	drills.ScratchMemoryBytes, drills.ScratchNanoCPUs = backup.DrillLimitsFromEnv(os.LookupEnv)
	drills.PidsLimit = backup.DrillPidsFromEnv(os.LookupEnv)
	drillSettings := runtimesettings.New(db, nil)
	backup.SetDocumentDBToolImage(func() string {
		return drillSettings.String(context.Background(), runtimesettings.KeyDocumentDBToolImage)
	})
	drills.MaxConcurrentFn = func() int {
		return drillSettings.Int(context.Background(), runtimesettings.KeyBackupsDrillMaxConcurrent)
	}
	drills.ReservedScheduledFn = func() int {
		return drillSettings.Int(context.Background(), runtimesettings.KeyBackupsDrillReservedScheduled)
	}
	drills.TimeoutFn = func() time.Duration {
		return drillSettings.Duration(context.Background(), runtimesettings.KeyBackupsDrillTimeout)
	}
	if sealer != nil {
		drills.Identities = sealer.Identities
	}
	return &backup.Protection{
		Store:           db,
		Drills:          drills,
		Prober:          backup.S3ProtectionProber{},
		Secrets:         creds,
		Downloader:      storage,
		RestoreStore:    db,
		Sealer:          sealer,
		DrillInterval:   backup.DrillIntervalFromEnv(os.LookupEnv),
		DrillIntervalFn: drillIntervalSetting(db),
		Logger:          logger,
	}
}

// drillIntervalSetting reads the saved drill interval on each call so a dashboard change applies without a restart.
func drillIntervalSetting(db *store.DB) func() time.Duration {
	rs := runtimesettings.New(db, nil)
	return func() time.Duration {
		return time.Duration(rs.Int(context.Background(), runtimesettings.KeyBackupsDrillIntervalHours)) * time.Hour
	}
}

// startBackupDrills runs the restore drill scheduler and registers the
// restore drill alert source.
func startBackupDrills(ctx context.Context, logger *slog.Logger, db *store.DB, prot *backup.Protection, engine *alerting.Engine) {
	rs := runtimesettings.New(db, nil)
	engine.SetRestoreDrills(restoreDrillAlertSource{prot: prot, windowFn: func() time.Duration {
		return time.Duration(rs.Int(context.Background(), runtimesettings.KeyBackupsDrillAlertWindowHours)) * time.Hour
	}, log: logger, skipTarget: func(id string) bool {
		t, err := db.GetBackupTarget(context.Background(), id)
		return err == nil && (strings.HasPrefix(t.Endpoint, backup.LocalEndpointScheme) || strings.HasPrefix(t.Endpoint, backup.AgentEndpointScheme))
	}})
	sched := &backup.DrillScheduler{
		Store:      db,
		Secrets:    prot.Secrets,
		Runner:     prot.Drills,
		Prober:     prot.Drills.Prober,
		Downloader: prot.Downloader,
		Protection: prot.Prober,
		Interval:   prot.DrillInterval,
		IntervalFn: prot.DrillIntervalFn,
		TimeoutFn:  func() time.Duration { return rs.Duration(context.Background(), runtimesettings.KeyBackupsDrillTimeout) },
		RetentionFn: func() int {
			return rs.Int(context.Background(), runtimesettings.KeyBackupsDrillRetentionDays)
		},
		TrendKeepFn: func() int {
			return rs.Int(context.Background(), runtimesettings.KeyBackupsDrillTrendKeep)
		},
		StaleAfter: backup.StaleRunningFromEnv(os.LookupEnv),
		BootedAt:   processStartedAt,
		Logger:     logger,
	}
	go func() {
		if err := sched.Run(ctx, drillSchedulerInterval); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("backup drill scheduler stopped", slog.String("error", err.Error()))
		}
	}()
}

type restoreDrillAlertSource struct {
	prot     *backup.Protection
	windowFn func() time.Duration
	log      *slog.Logger
	// skipTarget reports a target a drill cannot read back, so its rows never go stale.
	skipTarget func(targetID string) bool
}

// RestoreDrillProblems implements alerting.RestoreDrillSource.
func (s restoreDrillAlertSource) RestoreDrillProblems(ctx context.Context) ([]alerting.RestoreDrillProblem, error) {
	failed, err := s.prot.FailedDrills(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]alerting.RestoreDrillProblem, 0, len(failed))
	for _, f := range failed {
		at, _ := time.Parse(time.RFC3339, f.At)
		out = append(out, alerting.RestoreDrillProblem{Resource: f.Resource, Reason: f.Reason, At: at})
	}
	if s.windowFn == nil {
		return out, nil
	}
	rows, err := s.prot.Health(ctx)
	if err != nil {
		// Known failed drills must still alert when the stale check cannot run.
		if s.log != nil {
			s.log.Warn("restore drill alerts: health read failed, reporting known failures only", slog.String("error", err.Error()))
		}
		return out, nil
	}
	now := time.Now()
	failing := map[string]bool{}
	for _, f := range failed {
		failing[f.Resource] = true
	}
	for _, f := range backup.StaleDrills(rows, now, s.windowFn(), s.skipTarget) {
		if !failing[f.Resource] {
			out = append(out, alerting.RestoreDrillProblem{Resource: f.Resource, Reason: f.Reason, At: now})
		}
	}
	return out, nil
}
