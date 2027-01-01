package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/datamigrate"
	"github.com/glincker/levelrail/internal/dbmask"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/scheduledtask"
	"github.com/glincker/levelrail/internal/secretmask"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/probe"
)

const (
	envRehearsalHealthSeconds     = "APP_MIGRATION_REHEARSAL_HEALTH_SECONDS"
	defaultRehearsalHealthSeconds = 90
	envRehearsalLogLines          = "APP_MIGRATION_REHEARSAL_LOG_LINES"
	defaultRehearsalLogLines      = 200
	// The restored data is estimated as the stored backup size times this factor.
	envRehearsalSizeFactor     = "APP_MIGRATION_REHEARSAL_SIZE_FACTOR"
	defaultRehearsalSizeFactor = 10.0
	// An app's ready timeout cannot keep a rehearsal waiting longer than this.
	envRehearsalHealthMaxSeconds     = "APP_MIGRATION_REHEARSAL_HEALTH_MAX_SECONDS"
	defaultRehearsalHealthMaxSeconds = 600

	copyModeBackup           = "backup"
	copyModeBackupAnonymized = "backup_anonymized"

	// rehearsalHealthStatus is accepted when the app declares no expected status.
	rehearsalHealthStatus = "200-399"
)

// rehearsalRestorer keeps a restored backup running on an isolated network.
type rehearsalRestorer interface {
	ReserveRehearsal(backupID string) (func(), error)
	RestoreRehearsalCopy(ctx context.Context, backupID string, c backup.RehearsalCopy) error
}

type bootRehearsal struct {
	*rehearsalJob
	restorer rehearsalRestorer
	backupID string
	env      bootEnv
	target   bootCopy
	plan     *maskingPlan
	check    store.ServiceProbe
	wait     time.Duration
	// restoreTook and startTook stay zero until the step ended.
	restoreTook, startTook time.Duration
}

// bootHealthCheck is the app's readiness check, else its liveness check, else a connection to its port.
func bootHealthCheck(svc *store.DesiredService) (store.ServiceProbe, bool) {
	// ref: 5a0d0d86fa0e
	p := store.ServiceProbe{TCP: true}
	if h := svc.Health; h != nil {
		switch {
		case h.Readiness != nil:
			p = *h.Readiness
		case h.Liveness != nil:
			p = *h.Liveness
		}
	}
	return p, !p.NeedsPort() || svc.Port > 0
}

// errRehearsalRestore says the backup itself did not restore.
var errRehearsalRestore = &rehearsalError{reason: "the backup could not be restored; the control plane log has the cause"}

// errRehearsalLowDisk ends a run that would fill the server's disk.
var errRehearsalLowDisk = &rehearsalError{reason: "the server ran low on disk space, so the rehearsal was stopped and its copy removed"}

// startBootRehearsal restores the newest backup into a copy on a network without a gateway, migrates it,
// starts the release against it and checks its health. Nothing on that network reaches anything else.
func (rt *Router) startBootRehearsal(w http.ResponseWriter, r *http.Request, rs migrationRehearsalStore, builder debugCopyBuilder, runtime docker.Runtime, svc *store.DesiredService, req migrationRehearsalRequest) {
	if rt.refuseAgentBackupRehearsal(w, r) {
		return
	}
	isolator, ok := runtime.(rehearsalIsolator)
	if !ok {
		writeError(w, http.StatusNotImplemented, "this container runtime cannot isolate a rehearsal, so none is started")
		return
	}
	if err := isolator.CheckHostIsolation(r.Context()); err != nil {
		if errors.Is(err, docker.ErrHostIsolationUnsupported) {
			writeError(w, http.StatusNotImplemented, "a rehearsal needs Docker Engine 28 or later: this container engine cannot keep the release from reaching the server itself, so none is started")
			return
		}
		rt.logger.Error("api: backup rehearsal: check engine failed", slog.String("error", err.Error()), slog.String("name", svc.Name))
		writeError(w, http.StatusBadGateway, "the version of the container engine could not be read, so no rehearsal is started")
		return
	}
	restorer, ok := rt.backupProtection.(rehearsalRestorer)
	if !ok {
		writeError(w, http.StatusNotImplemented, "restores are not configured on this control plane")
		return
	}
	if req.TimeoutSeconds < 0 || req.TimeoutSeconds > maxPreviewMigrateSeconds {
		writeError(w, http.StatusBadRequest, "timeout_seconds must be between 0 and "+strconv.Itoa(maxPreviewMigrateSeconds)+" (0 uses the platform default)")
		return
	}
	if len(req.Command) > maxPreviewMigrateCommand {
		writeError(w, http.StatusBadRequest, "command must be at most "+strconv.Itoa(maxPreviewMigrateCommand)+" characters")
		return
	}
	database, ok := rt.rehearsalDatabase(w, r, svc, req.Database)
	if !ok {
		return
	}
	h, ok := rt.newestOwnBackup(w, r, svc, database)
	if !ok || !rt.authorizeDrillBackup(w, r, h) {
		return
	}
	job, release, ok := rt.prepareBootRehearsal(w, r, bootLaunch{
		store: rs, builder: builder, runtime: runtime, isolator: isolator, restorer: restorer,
		svc: svc, req: req, database: database, backup: h, by: rt.accessActor(r).id, audit: r,
	})
	if !ok {
		return
	}
	go func() { //nolint:gosec // the request ends long before the restore and the run do
		defer release()
		job.run(context.Background())
	}()
	writeJSON(w, http.StatusAccepted, toRehearsalResource(job.row, false))
}

// bootLaunch is a rehearsal the caller was already allowed to run; audit is nil for a background run.
type bootLaunch struct {
	store    migrationRehearsalStore
	builder  debugCopyBuilder
	runtime  docker.Runtime
	isolator rehearsalIsolator
	restorer rehearsalRestorer
	svc      *store.DesiredService
	req      migrationRehearsalRequest
	database string
	backup   store.BackupHistory
	by       string
	audit    *http.Request
}

// prepareBootRehearsal saves the run and reserves its slots; the caller runs the job and then calls release.
// It makes no access check, a refusal is written to w.
func (rt *Router) prepareBootRehearsal(w http.ResponseWriter, r *http.Request, l bootLaunch) (*bootRehearsal, func(), bool) {
	rs, builder, runtime, isolator, restorer := l.store, l.builder, l.runtime, l.isolator, l.restorer
	svc, req, database, h := l.svc, l.req, l.database, l.backup
	db, err := rt.databases.GetDesiredDatabase(r.Context(), database)
	if err != nil {
		rt.internalError(w, "api: backup rehearsal: load database failed", err, slog.String("name", database))
		return nil, nil, false
	}
	if db.Engine != store.EnginePostgres {
		writeError(w, http.StatusConflict, "only a PostgreSQL backup can be booted against; restore it without boot to check that it restores")
		return nil, nil, false
	}
	version, ok := rt.rehearsalVersion(w, r, rs, runtime, svc, req)
	if !ok {
		return nil, nil, false
	}
	check, ok := bootHealthCheck(&version)
	if !ok {
		writeError(w, http.StatusConflict, "this app has no port and no command health check, so there is nothing to check after the start")
		return nil, nil, false
	}
	var command rehearsalArgv
	source := rehearsalSourceRequest
	if c := strings.TrimSpace(req.Command); c != "" {
		command = shellArgv(c)
	} else if command, source, err = rt.appMigrationCommand(r.Context(), svc); err != nil {
		rt.internalError(w, "api: backup rehearsal: read command failed", err, slog.String("name", svc.Name))
		return nil, nil, false
	}
	plan, err := rt.maskingPlanFor(r.Context(), database)
	if err != nil {
		rt.internalError(w, "api: backup rehearsal: read masking rules failed", err, slog.String("name", database))
		return nil, nil, false
	}
	mode := copyModeBackup
	if plan != nil {
		mode = copyModeBackupAnonymized
		if rt.databaseMasker == nil {
			writeError(w, http.StatusConflict, "this database has masking rules and this control plane cannot apply them, so its data is not booted against")
			return nil, nil, false
		}
	}

	if err := rt.diskGuard.RefuseBranch(h.SizeBytes, envFloat(envRehearsalSizeFactor, defaultRehearsalSizeFactor), true); err != nil {
		writeError(w, http.StatusInsufficientStorage, err.Error())
		return nil, nil, false
	}

	copyID, err := newDebugCopyID()
	if err != nil {
		rt.internalError(w, "api: backup rehearsal: generate id failed", err)
		return nil, nil, false
	}
	suffix := strings.TrimPrefix(copyID, "dbg")
	password, err := newDebugCopyID()
	if err != nil {
		rt.internalError(w, "api: backup rehearsal: generate password failed", err)
		return nil, nil, false
	}
	target := bootCopy{host: builder.DebugCopyPrefix() + "rdb-" + suffix, database: database, password: password, liveHosts: []string{databaseContainerName(database)}}
	env, refusal, err := buildBootEnv(&version, database, target, req.SkipEnv)
	if err != nil {
		rt.internalError(w, "api: backup rehearsal: build variables failed", err, slog.String("name", svc.Name))
		return nil, nil, false
	}
	if refusal != "" {
		writeError(w, http.StatusConflict, refusal)
		return nil, nil, false
	}

	releaseSlot, ok := rehearsalSlots.acquire(svc.Name, 1)
	if !ok {
		writeError(w, http.StatusConflict, "a rehearsal of app "+svc.Name+" is already running")
		return nil, nil, false
	}
	releaseDrill, err := restorer.ReserveRehearsal(h.ID)
	if err != nil {
		releaseSlot()
		if !rt.writeDrillStartError(w, err) {
			rt.internalError(w, "api: backup rehearsal: reserve failed", err, slog.String("backup_id", h.ID))
		}
		return nil, nil, false
	}
	release := func() { releaseDrill(); releaseSlot() }

	timeout := rt.previewMigratePlatformTimeout(r.Context())
	if req.TimeoutSeconds > 0 {
		timeout = time.Duration(req.TimeoutSeconds) * time.Second
	}
	wait := time.Duration(envInt(envRehearsalHealthSeconds, defaultRehearsalHealthSeconds)) * time.Second
	if version.Health != nil {
		wait = max(wait, version.Health.ReadyTimeout)
	}
	wait = min(wait, time.Duration(envInt(envRehearsalHealthMaxSeconds, defaultRehearsalHealthMaxSeconds))*time.Second)
	row := store.MigrationRehearsal{
		ID: rehearsalIDPrefix + suffix, AppName: svc.Name, DatabaseName: database, CopyMode: mode,
		Image: version.Image, Command: secretmask.Mask(datamigrate.Redact(command.text)), CommandSource: source,
		Status: store.MigrationRehearsalCopying, CreatedBy: l.by, CreatedAt: store.MigrationRehearsalTime(time.Now()),
		BackupID: h.ID, BackupStartedAt: h.StartedAt,
	}
	if err := rs.CreateMigrationRehearsal(r.Context(), row, envInt(envMigrationRehearsalKeep, defaultMigrationRehearsalKeep)); err != nil {
		release()
		rt.internalError(w, "api: backup rehearsal: save failed", err, slog.String("name", svc.Name))
		return nil, nil, false
	}
	mask := bootMasker(env.env, &version, database)
	mask.Add(password)
	job := &bootRehearsal{
		rehearsalJob: &rehearsalJob{
			rt: rt, store: rs, builder: builder, runtime: runtime, isolator: isolator, row: row, copyID: copyID,
			service: version, argv: command.argv, timeout: timeout, copyHost: target.host, mask: mask,
			total: rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyBranchesCloneTimeout) + timeout + wait,
		},
		restorer: restorer, backupID: h.ID, env: env, target: target, plan: plan, check: check, wait: wait,
	}
	job.body = job.execute
	rt.auditRehearsal(r.Context(), l.audit, auditActionRehearsalStart, row)
	return job, release, true
}

// execute runs the steps and stops them when the disk gets low.
func (b *bootRehearsal) execute(ctx context.Context) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	go b.watchDisk(ctx, stop)
	err := b.steps(ctx)
	if errors.Is(context.Cause(ctx), errRehearsalLowDisk) {
		b.row.Status = store.MigrationRehearsalRunning
		return errRehearsalLowDisk
	}
	return err
}

func (b *bootRehearsal) watchDisk(ctx context.Context, stop context.CancelCauseFunc) {
	tick := time.NewTicker(rehearsalPoll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := b.rt.diskGuard.RefuseBranch(0, 1, false); err != nil {
				b.rt.logger.Warn("api: backup rehearsal: stopped for low disk", slog.String("error", err.Error()), slog.String("id", b.row.ID))
				stop(errRehearsalLowDisk)
				return
			}
		}
	}
}

func (b *bootRehearsal) steps(ctx context.Context) error {
	// A restore command keeps running after its context ends, so take its container away to end it.
	stop := context.AfterFunc(ctx, func() {
		b.rt.cleanupRehearsal(context.WithoutCancel(ctx), b.runtime, b.builder, b.row)
	})
	defer stop()

	network := rehearsalNetwork(b.builder, b.row.ID)
	_, created, err := b.isolator.EnsureIsolatedNetwork(ctx, network, docker.IsolatedNetworkOptions{Internal: true, Pooled: true, NoHostAccess: true})
	if err != nil {
		return fmt.Errorf("create isolated network: %w", err)
	}
	if !created {
		return fmt.Errorf("network %q already exists", network)
	}
	began := time.Now()
	if err := b.restore(ctx, network); err != nil {
		return err
	}
	b.restoreTook = time.Since(began)
	b.row.Status = store.MigrationRehearsalRunning
	if err := b.store.UpdateMigrationRehearsal(ctx, b.row); err != nil {
		return fmt.Errorf("mark running: %w", err)
	}
	copyDB, err := b.runtime.InspectByName(ctx, b.target.host)
	if err != nil {
		return fmt.Errorf("inspect copy: %w", err)
	}
	if copyDB == nil || !copyDB.Running || len(copyDB.Networks) != 1 || copyDB.Networks[0].Name != network {
		return rehearsalRefusal("the restored copy is not running on its own network, so the rehearsal was stopped")
	}
	// Masking runs before any app code can reach the copy.
	if err := b.maskCopy(ctx); err != nil {
		return err
	}
	if len(b.argv) > 0 {
		done, err := b.migrateCopy(ctx, copyDB.ID)
		if err != nil || !done {
			return err
		}
	}
	began = time.Now()
	err = b.boot(ctx, copyDB.ID)
	if err == nil {
		b.startTook = time.Since(began)
	}
	return err
}

func (b *bootRehearsal) restore(ctx context.Context, network string) error {
	labels := map[string]string{
		scheduledtask.RehearsalLabel: b.row.ID, scheduledtask.DebugCopyIDLabel: b.copyID,
		scheduledtask.DebugCopyAppLabel:     b.row.AppName,
		scheduledtask.DebugCopyExpiresLabel: strconv.FormatInt(time.Now().Add(b.total+rehearsalCleanupTimeout).Unix(), 10),
	}
	if b.service.Incarnation != "" {
		labels[appspec.IncarnationLabelKey] = b.service.Incarnation
	}
	b.rt.armDebugCopySweep()
	defer b.rt.armDebugCopySweep()
	err := b.restorer.RestoreRehearsalCopy(ctx, b.backupID, backup.RehearsalCopy{Name: b.target.host, Network: network, Password: b.target.password, Labels: labels})
	if err != nil {
		b.rt.logger.Error("api: backup rehearsal: restore failed", slog.String("stage", "restore"), slog.String("error", backup.FailureText(err)), slog.String("id", b.row.ID))
		return errRehearsalRestore
	}
	return nil
}

// maskCopy applies the rules as they are now; rules changed since the start end the run.
func (b *bootRehearsal) maskCopy(ctx context.Context) error {
	latest, err := b.rt.maskingPlanFor(ctx, b.row.DatabaseName)
	if err != nil {
		return rehearsalRefusal("the masking rules of this database could not be read, so nothing was started")
	}
	if (latest == nil) != (b.plan == nil) || (latest != nil && *latest != *b.plan) {
		return rehearsalRefusal("the masking rules of this database changed during the restore, so nothing was started")
	}
	if b.plan == nil {
		return nil
	}
	ms, ok := b.rt.databases.(maskingStore)
	if !ok {
		return rehearsalRefusal("the masking rules of this database could not be read, so nothing was started")
	}
	rs, rows, err := ms.GetMaskingRuleset(ctx, b.plan.root, b.plan.version)
	if err != nil || rs.ID != b.plan.rulesetID {
		return rehearsalRefusal("the masking rules of this database changed or could not be read, so nothing was started")
	}
	rules, err := dbmask.FromStored(rows)
	if err != nil {
		return rehearsalRefusal("the stored masking rules are invalid, so nothing was started")
	}
	if _, err := dbmask.Apply(ctx, b.rt.databaseMasker, store.EnginePostgres, b.target.host, rules); err != nil {
		b.rt.logger.Error("api: backup rehearsal: masking failed", slog.String("stage", "masking"), slog.String("error", backup.FailureText(err)), slog.String("id", b.row.ID))
		return rehearsalRefusal("the masking rules could not be applied to the copy, so nothing was started")
	}
	return nil
}

// containerFor is the release's container with nothing of the live app in it: no resolved variables,
// ports, volumes, devices or networks. idle keeps the command that only waits.
func (b *bootRehearsal) containerFor(ctx context.Context, kind string, idle bool) (docker.ContainerSpec, error) {
	svc := b.service
	svc.Env, svc.SecretEnv, svc.VaultEnv, svc.DatabaseEnv, svc.DatabaseAttachment = nil, nil, nil, nil, nil
	svc.InitContainers, svc.Sidecars, svc.InternalDNSNames, svc.SecretFileEnv = nil, nil, nil, nil
	ttl := b.total + rehearsalCleanupTimeout
	memory := int64(b.rt.runtimeSettings.Int(ctx, runtimesettings.KeyDebugCopyMemoryLimitMB)) << 20
	cpu := int64(b.rt.runtimeSettings.Int(ctx, runtimesettings.KeyDebugCopyCPULimitMillis)) * 1_000_000
	spec, err := b.builder.DebugCopySpec(ctx, b.runtime, scheduledtask.DebugCopyRequest{
		ID: b.copyID, Service: svc, TTLSeconds: int(ttl.Seconds()), ExpiresAt: time.Now().Add(ttl).Unix(),
		Limits: docker.Resources{MemoryBytes: memory, NanoCPUs: cpu}, Isolated: true,
	})
	if err != nil {
		return docker.ContainerSpec{}, fmt.Errorf("build container: %w", err)
	}
	spec.Name = b.builder.DebugCopyPrefix() + kind + "-" + strings.TrimPrefix(b.row.ID, rehearsalIDPrefix)
	spec.Labels[scheduledtask.RehearsalLabel] = b.row.ID
	spec.Env, spec.SecretFiles = maps.Clone(b.env.env), nil
	if spec.Resources != nil {
		spec.Resources.SwapMemoryBytes = spec.Resources.MemoryBytes
	}
	spec.PidsLimit = backup.DrillPidsFromEnv(os.LookupEnv)
	spec.SecurityOpt = []string{"no-new-privileges"}
	network := rehearsalNetwork(b.builder, b.row.ID)
	// Both are needed: with NetworkMode empty Docker also joins the default bridge.
	spec.NetworkMode, spec.Network = network, &docker.NetworkAttachment{Name: network}
	if !idle {
		spec.Entrypoint, spec.Command = b.service.Entrypoint, b.service.Command
	}
	return spec, nil
}

func (b *bootRehearsal) start(ctx context.Context, spec docker.ContainerSpec) error {
	b.rt.armDebugCopySweep()
	defer b.rt.armDebugCopySweep()
	id, err := b.runtime.Create(ctx, spec)
	if err != nil {
		b.rt.logger.Error("api: backup rehearsal: create failed", slog.String("error", err.Error()), slog.String("name", b.row.AppName))
		return rehearsalRefusal("the container could not be created; check that the image can be pulled on this server")
	}
	b.containerID, b.containerName = id, spec.Name
	if err := b.runtime.Start(ctx, id); err != nil {
		if missingShellError(err) {
			return rehearsalRefusal("%s", debugCopyNoShellMessage)
		}
		return fmt.Errorf("start container: %w", err)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(debugCopySettle):
		return nil
	}
}

// migrateCopy runs the migration in its own container; done is false when it did not pass.
func (b *bootRehearsal) migrateCopy(ctx context.Context, copyID string) (bool, error) {
	before, postgres := b.schema(ctx, copyID)
	spec, err := b.containerFor(ctx, "rmig", true)
	if err != nil {
		return false, err
	}
	if err := b.start(ctx, spec); err != nil {
		return false, err
	}
	if err := b.checkIsolation(ctx); err != nil {
		return false, err
	}
	if err := b.migrate(ctx); err != nil {
		return false, err
	}
	if err := b.checkIsolation(ctx); err != nil {
		return false, err
	}
	if b.row.Status != store.MigrationRehearsalPassed {
		return false, nil
	}
	// The verdict is not in until the release is healthy.
	b.row.Status = store.MigrationRehearsalRunning
	b.addSchemaDiff(ctx, copyID, before, postgres)
	if !b.rt.removeDebugCopy(ctx, b.runtime, b.containerID) {
		return false, errors.New("remove the migration container")
	}
	return true, nil
}

func (b *bootRehearsal) boot(ctx context.Context, copyID string) error {
	spec, err := b.containerFor(ctx, "rapp", false)
	if err != nil {
		return err
	}
	if err := b.start(ctx, spec); err != nil {
		return err
	}
	if err := b.checkIsolation(ctx); err != nil {
		return err
	}
	healthy, detail, err := b.waitHealthy(ctx, copyID)
	if err != nil {
		return err
	}
	if err := b.checkIsolation(ctx); err != nil && healthy {
		return err
	}
	if healthy {
		b.row.Status, b.row.Health = store.MigrationRehearsalPassed, detail
		b.row.Reason = joinNotes(b.row.Reason, b.env.note())
		return nil
	}
	b.row.Status, b.row.Health = store.MigrationRehearsalFailed, detail
	b.row.Reason = joinNotes("the release did not become healthy within "+b.wait.String(), b.env.note())
	b.appendLogs(ctx)
	return nil
}

func joinNotes(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + "; " + b
}

// hostHeader is the name the release expects to be asked by, so an allowed hosts check passes.
func (b *bootRehearsal) hostHeader() string {
	for _, h := range append([]string{b.check.Host}, b.service.Domains...) {
		if h != "" && !strings.ContainsAny(h, " \r\n*/") {
			return h
		}
	}
	return b.containerName
}

// waitHealthy probes until the release answers, watching the isolation the whole time.
func (b *bootRehearsal) waitHealthy(ctx context.Context, copyID string) (bool, string, error) {
	limit, cancel := context.WithTimeout(ctx, b.wait)
	defer cancel()
	ctx, stop := context.WithCancelCause(limit)
	defer stop(nil)
	go b.watchIsolation(ctx, stop)
	detail := "the release never answered"
	for {
		state, err := b.runtime.InspectByName(ctx, b.containerName)
		if err != nil && ctx.Err() == nil {
			return false, "", fmt.Errorf("inspect release: %w", err)
		}
		if err == nil && (state == nil || !state.Running) {
			return false, "the release stopped after it started", nil
		}
		ok, got := b.probeOnce(ctx, copyID)
		if ok {
			return true, got, nil
		}
		if got != "" {
			detail = got
		}
		select {
		case <-ctx.Done():
			if cause := context.Cause(ctx); !errors.Is(cause, context.DeadlineExceeded) && !errors.Is(cause, context.Canceled) {
				return false, detail, cause
			}
			return false, detail, nil
		case <-time.After(rehearsalPoll):
		}
	}
}

// bootProbeScript connects from the copy, the one other member of the network. Values are arguments only.
const bootProbeScript = `if command -v bash >/dev/null 2>&1; then
exec bash -c 'exec 3<>"/dev/tcp/$1/$2" || exit 1; [ "$3" = tcp ] && exit 0; printf "GET %s HTTP/1.0\r\nHost: %s\r\nConnection: close\r\n\r\n" "$4" "$5" >&3; IFS= read -r line <&3; printf "%s\n" "$line"' probe "$@"
fi
if [ "$3" = tcp ]; then exec nc -z -w 5 "$1" "$2"; fi
printf 'GET %s HTTP/1.0\r\nHost: %s\r\nConnection: close\r\n\r\n' "$4" "$5" | nc -w 5 "$1" "$2" | head -n 1`

// probeOnce runs one health check. An exec check runs in the release, every other one in the copy.
func (b *bootRehearsal) probeOnce(ctx context.Context, copyID string) (bool, string) {
	timeout := 10 * time.Second
	if b.check.Timeout > 0 {
		timeout = b.check.Timeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if !b.check.NeedsPort() {
		if _, err := b.execRead(ctx, b.containerID, b.check.Exec); err != nil {
			return false, "the health check command failed"
		}
		return true, "the health check command passed"
	}
	mode, path := "tcp", "/"
	// An HTTPS check is only a connection here, since the copy has no TLS client.
	if b.check.Kind() == store.ProbeKindHTTP && !strings.EqualFold(b.check.Scheme, "https") {
		mode = "http"
		if p := b.check.Path; strings.HasPrefix(p, "/") && !strings.ContainsAny(p, " \r\n") {
			path = p
		}
	}
	port := strconv.Itoa(b.service.Port)
	if b.check.Port > 0 {
		port = strconv.Itoa(b.check.Port)
	}
	seconds := strconv.Itoa(max(int(timeout.Seconds()), 1))
	out, err := b.execRead(ctx, copyID, []string{"timeout", seconds, "sh", "-c", bootProbeScript, "probe", b.containerName, port, mode, path, b.hostHeader()})
	if err != nil {
		return false, "nothing answered on port " + port
	}
	if mode == "tcp" {
		return true, "accepted a connection on port " + port
	}
	code := httpStatusOf(out)
	if code == 0 {
		return false, "port " + port + " gave no HTTP answer"
	}
	expected := b.check.ExpectedStatus
	if expected == "" {
		expected = rehearsalHealthStatus
	}
	set, err := probe.ParseStatusSet(expected)
	detail := fmt.Sprintf("GET %s answered %d", path, code)
	return err == nil && set.Contains(code), detail
}

func httpStatusOf(out string) int {
	f := strings.Fields(out)
	if len(f) < 2 || !strings.HasPrefix(f[0], "HTTP/") {
		return 0
	}
	code, err := strconv.Atoi(f[1])
	if err != nil || code < 100 || code > 599 {
		return 0
	}
	return code
}

func (b *bootRehearsal) execRead(ctx context.Context, containerID string, argv []string) (string, error) {
	rc, err := b.runtime.Exec(ctx, containerID, argv)
	if err != nil {
		return "", err
	}
	defer func() { _ = rc.Close() }()
	out := &tailWriter{limit: 4096}
	_, err = io.Copy(out, rc)
	return out.String(), err
}

// appendLogs adds the end of the release's output, which states why it did not start.
func (b *bootRehearsal) appendLogs(ctx context.Context) {
	tailer, ok := b.runtime.(interface {
		TailLogs(ctx context.Context, name string, lines int) (string, error)
	})
	if !ok {
		return
	}
	logs, err := tailer.TailLogs(ctx, b.containerName, envInt(envRehearsalLogLines, defaultRehearsalLogLines))
	if err != nil {
		b.rt.logger.Warn("api: backup rehearsal: read logs failed", slog.String("error", err.Error()), slog.String("id", b.row.ID))
		return
	}
	b.row.Output = b.masked(strings.TrimSpace(b.row.Output + "\n" + logs))
}
