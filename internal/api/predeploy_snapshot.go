package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envPredeploySnapshotTimeout = "APP_PREDEPLOY_SNAPSHOT_TIMEOUT"
	envPredeploySnapshotMaxMB   = "APP_PREDEPLOY_SNAPSHOT_MAX_SIZE_MB"
	envPredeploySnapshotKeep    = "APP_PREDEPLOY_SNAPSHOT_KEEP"

	defaultPredeploySnapshotTimeout = 2 * time.Minute
	defaultPredeploySnapshotMaxMB   = 2048
	defaultPredeploySnapshotKeep    = 3
)

// PredeploySnapshotStore is the store surface the pre-deploy snapshot feature needs.
// predeploySnapshotPager is the optional bounded read, so the list route never loads a whole history.
type predeploySnapshotPager interface {
	ListPredeploySnapshotsPage(ctx context.Context, app string, limit, offset int) ([]store.PredeploySnapshot, int, error)
}

// PredeploySnapshotStore keeps per-app snapshot settings and the snapshots taken before a deploy.
type PredeploySnapshotStore interface {
	GetPredeploySnapshotSettings(ctx context.Context, app string) (store.PredeploySnapshotSettings, error)
	SetPredeploySnapshotSettings(ctx context.Context, app string, s store.PredeploySnapshotSettings) error
	SavePredeploySnapshot(ctx context.Context, p store.PredeploySnapshot) error
	AttachPredeploySnapshotsToDeploy(ctx context.Context, ids []string, deployID string) error
	SetPredeploySnapshotRestore(ctx context.Context, id, restoredDatabase, status, errMsg string) error
	ListPredeploySnapshots(ctx context.Context, app string) ([]store.PredeploySnapshot, error)
	ListPredeploySnapshotsForDeploy(ctx context.Context, app, deployID string) ([]store.PredeploySnapshot, error)
	DeletePredeploySnapshot(ctx context.Context, id string) error
}

func predeploySnapshotTimeout() time.Duration {
	if d, err := time.ParseDuration(strings.TrimSpace(os.Getenv(envPredeploySnapshotTimeout))); err == nil && d > 0 {
		return d
	}
	return defaultPredeploySnapshotTimeout
}

func predeploySnapshotMaxBytes() int64 {
	mb := int64(defaultPredeploySnapshotMaxMB)
	if n, err := strconv.ParseInt(strings.TrimSpace(os.Getenv(envPredeploySnapshotMaxMB)), 10, 64); err == nil && n > 0 {
		mb = n
	}
	return mb << 20
}

func predeploySnapshotKeep() int {
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(envPredeploySnapshotKeep))); err == nil && n > 0 {
		return n
	}
	return defaultPredeploySnapshotKeep
}

type predeploySnapshotSettingsResource struct {
	Mode     string `json:"mode"`
	TargetID string `json:"target_id"`
}

type predeploySnapshotResource struct {
	ID               string `json:"id"`
	DeployID         string `json:"deploy_id,omitempty"`
	PriorDeployID    string `json:"prior_deploy_id,omitempty"`
	DatabaseName     string `json:"database_name"`
	Engine           string `json:"engine,omitempty"`
	BackupID         string `json:"backup_id,omitempty"`
	Status           string `json:"status"`
	Error            string `json:"error,omitempty"`
	SizeBytes        int64  `json:"size_bytes"`
	CreatedAt        string `json:"created_at"`
	RestoredDatabase string `json:"restored_database,omitempty"`
	RestoreStatus    string `json:"restore_status,omitempty"`
	RestoreError     string `json:"restore_error,omitempty"`
}

func toPredeploySnapshotResource(p store.PredeploySnapshot) predeploySnapshotResource {
	return predeploySnapshotResource{
		ID: p.ID, DeployID: p.DeployID, PriorDeployID: p.PriorDeployID, DatabaseName: p.DatabaseName, Engine: p.Engine,
		BackupID: p.BackupHistoryID, Status: p.Status, Error: p.Error, SizeBytes: p.SizeBytes, CreatedAt: p.CreatedAt,
		RestoredDatabase: p.RestoredDatabase, RestoreStatus: p.RestoreStatus, RestoreError: p.RestoreError,
	}
}

func (rt *Router) refusePredeployUnavailable(w http.ResponseWriter) bool {
	if rt.predeploySnapshots != nil {
		return false
	}
	writeError(w, http.StatusNotImplemented, "pre-deploy snapshots are not available on this control plane")
	return true
}

// handleGetPredeploySnapshotSettings handles GET /api/v1/apps/{name}/predeploy-snapshot.
func (rt *Router) handleGetPredeploySnapshotSettings(w http.ResponseWriter, r *http.Request) {
	if rt.refusePredeployUnavailable(w) {
		return
	}
	name := r.PathValue("name")
	if _, err := rt.apps.GetDesiredService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: get predeploy snapshot settings: load app failed", err, slog.String("name", name))
		return
	}
	s, err := rt.predeploySnapshots.GetPredeploySnapshotSettings(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: get predeploy snapshot settings failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, predeploySnapshotSettingsResource{Mode: s.Mode, TargetID: s.TargetID})
}

// handlePutPredeploySnapshotSettings handles PUT /api/v1/apps/{name}/predeploy-snapshot.
func (rt *Router) handlePutPredeploySnapshotSettings(w http.ResponseWriter, r *http.Request) {
	if rt.refusePredeployUnavailable(w) {
		return
	}
	name := r.PathValue("name")
	var req predeploySnapshotSettingsResource
	if !decodeReq(w, r, &req) {
		return
	}
	switch req.Mode {
	case store.PredeployModeOff, store.PredeployModeOn, store.PredeployModeRequire:
	default:
		writeError(w, http.StatusBadRequest, "mode must be one of: off, on, require")
		return
	}
	if _, err := rt.apps.GetDesiredService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: set predeploy snapshot settings: load app failed", err, slog.String("name", name))
		return
	}
	if req.TargetID != "" {
		current, err := rt.predeploySnapshots.GetPredeploySnapshotSettings(r.Context(), name)
		if err != nil {
			rt.internalError(w, "api: set predeploy snapshot settings: load settings failed", err, slog.String("name", name))
			return
		}
		if !rt.loadBackupTarget(w, r, req.TargetID, "api: set predeploy snapshot settings: load backup target failed", current.TargetID) {
			return
		}
	}
	if req.Mode == store.PredeployModeRequire && rt.backupTargets != nil {
		if _, err := rt.snapshotTargetID(r.Context(), req.TargetID); err != nil {
			writeError(w, http.StatusBadRequest, "mode require needs a backup target, so a deploy is never blocked by a snapshot that cannot run: "+err.Error())
			return
		}
	}
	if err := rt.predeploySnapshots.SetPredeploySnapshotSettings(r.Context(), name, store.PredeploySnapshotSettings{Mode: req.Mode, TargetID: req.TargetID}); err != nil {
		rt.internalError(w, "api: set predeploy snapshot settings failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, req)
}

// handleListPredeploySnapshots handles GET /api/v1/apps/{name}/predeploy-snapshots.
func (rt *Router) handleListPredeploySnapshots(w http.ResponseWriter, r *http.Request) {
	if rt.refusePredeployUnavailable(w) {
		return
	}
	name := r.PathValue("name")
	var rows []store.PredeploySnapshot
	var err error
	bounded := false
	if pg, ok := rt.predeploySnapshots.(predeploySnapshotPager); ok {
		limit, offset := pageWindow(r, ctxListMaxLimit(r.Context()))
		var total int
		if rows, total, err = pg.ListPredeploySnapshotsPage(r.Context(), name, limit, offset); err == nil {
			w.Header().Set("X-Total-Count", strconv.Itoa(total))
			bounded = true
		}
	} else {
		rows, err = rt.predeploySnapshots.ListPredeploySnapshots(r.Context(), name)
	}
	if err != nil {
		rt.internalError(w, "api: list predeploy snapshots failed", err, slog.String("name", name))
		return
	}
	out := make([]predeploySnapshotResource, 0, len(rows))
	for _, p := range rows {
		out = append(out, toPredeploySnapshotResource(p))
	}
	if !bounded {
		out = pageQueryDefault(w, r, out, ctxListMaxLimit(r.Context()))
	}
	writeJSON(w, http.StatusOK, out)
}

// appDatabaseNames lists every managed database the app resolves env from, sorted.
func appDatabaseNames(svc store.DesiredService) []string {
	seen := map[string]bool{}
	for _, ref := range svc.DatabaseEnv {
		seen[ref.Database] = true
	}
	if svc.DatabaseAttachment != nil {
		seen[svc.DatabaseAttachment.DatabaseName] = true
	}
	out := make([]string, 0, len(seen))
	for n := range seen {
		if n != "" {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

func randomPredeploySnapshotID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate predeploy snapshot id: %w", err)
	}
	return "pds_" + hex.EncodeToString(buf), nil
}

// snapshotTargetID picks the settings target, or the only backup target when exactly one exists.
func (rt *Router) snapshotTargetID(ctx context.Context, configured string) (string, error) {
	if configured != "" {
		return configured, nil
	}
	targets, err := rt.backupTargets.ListBackupTargets(ctx)
	if err != nil {
		return "", fmt.Errorf("list backup targets: %w", err)
	}
	if len(targets) != 1 {
		return "", errors.New("no backup target chosen: set one with the snapshot settings")
	}
	return targets[0].ID, nil
}

// priorSucceededDeploy is the deploy a with-data rollback returns the code to.
func (rt *Router) priorSucceededDeploy(ctx context.Context, app string) string {
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, app)
	if err != nil {
		return ""
	}
	for _, a := range attempts {
		if a.Status == store.DeployAttemptStatusSucceeded {
			return a.ID
		}
	}
	return ""
}

// snapshotOneDatabase takes and records one snapshot; the returned row is always persisted.
func (rt *Router) snapshotOneDatabase(ctx context.Context, app, prior, targetID, dbName string) store.PredeploySnapshot {
	row := store.PredeploySnapshot{App: app, PriorDeployID: prior, DatabaseName: dbName, CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	fail := func(msg string) store.PredeploySnapshot {
		row.Status, row.Error = store.PredeploySnapshotFailed, msg
		return row
	}
	id, err := randomPredeploySnapshotID()
	if err != nil {
		return fail(err.Error())
	}
	row.ID = id
	db, err := rt.databases.GetDesiredDatabase(ctx, dbName)
	if err != nil {
		return fail("load database: " + err.Error())
	}
	row.Engine = db.Engine
	if !storeEngineBackable(db.Engine) {
		return fail("engine " + db.Engine + " keeps no data on disk")
	}
	if est := rt.snapshotSizeEstimate(ctx, dbName); est > predeploySnapshotMaxBytes() {
		row.SizeBytes = est
		return fail("estimated snapshot size exceeds " + envPredeploySnapshotMaxMB + ", skipped before backing up")
	}
	historyID, err := randomBackupHistoryID()
	if err != nil {
		return fail(err.Error())
	}
	endRun, free := backup.TryClaimBackup(dbName)
	if !free {
		return fail(msgBackupBusyDatabase)
	}
	defer endRun()
	row.BackupHistoryID = historyID
	runCtx, cancel := context.WithTimeout(ctx, predeploySnapshotTimeout())
	defer cancel()
	if err := rt.backupRunner.RunBackup(runCtx, historyID, dbName, db.Engine, databaseContainerName(dbName), targetID); err != nil {
		return fail("backup: " + err.Error())
	}
	h, err := rt.backupHistory.GetBackupHistory(ctx, historyID)
	if err != nil || h.Status != store.BackupStatusSucceeded {
		return fail("backup did not succeed")
	}
	row.SizeBytes = h.SizeBytes
	if h.SizeBytes > predeploySnapshotMaxBytes() {
		rt.deleteSnapshotBackup(ctx, historyID)
		row.BackupHistoryID = ""
		return fail("snapshot exceeds " + envPredeploySnapshotMaxMB)
	}
	row.Status = store.PredeploySnapshotSucceeded
	return row
}

// snapshotSizeEstimate is the newest succeeded backup size for the database, 0 when none exists.
func (rt *Router) snapshotSizeEstimate(ctx context.Context, dbName string) int64 {
	rows, err := rt.backupHistory.ListBackupHistory(ctx, dbName, 10, nil)
	if err != nil {
		return 0
	}
	for _, h := range rows {
		if h.Status == store.BackupStatusSucceeded && h.SizeBytes > 0 {
			return h.SizeBytes
		}
	}
	return 0
}

func storeEngineBackable(engine string) bool { return store.EngineSupportsBackups(engine) }

func (rt *Router) deleteSnapshotBackup(ctx context.Context, historyID string) {
	if historyID == "" || rt.backupDeleter == nil {
		return
	}
	if err := rt.backupDeleter.DeleteBackup(ctx, historyID); err != nil {
		rt.logger.Warn("api: delete predeploy snapshot backup failed", slog.String("id", historyID), slog.String("error", err.Error()))
	}
}

// BeforeRelease implements deploy.SnapshotHook. Every path that makes a release live calls it: builds,
// image deploys, promotions, compose, canaries and held builds. It refuses only in require mode.
func (rt *Router) BeforeRelease(ctx context.Context, app, attemptID string) (func(context.Context, string), error) {
	finish := func(context.Context, string) {}
	if rt.predeploySnapshots == nil {
		return finish, nil
	}
	settings, err := rt.predeploySnapshots.GetPredeploySnapshotSettings(ctx, app)
	if err != nil {
		// Unreadable settings may mean require, so this fails closed.
		return nil, fmt.Errorf("read pre-deploy snapshot settings: %w", err)
	}
	if settings.Mode == store.PredeployModeOff || settings.Mode == "" {
		return finish, nil
	}
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if errors.Is(err, store.ErrServiceNotFound) {
		return finish, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load app for the pre-deploy snapshot: %w", err)
	}
	before, err := rt.readReleaseGates(ctx, *svc)
	if err != nil {
		return nil, err
	}
	ids, reason := rt.takePredeploySnapshots(ctx, *svc, settings)
	if reason != "" {
		rt.logSnapshotLine(attemptID, "pre-deploy snapshot failed: "+reason, "stderr")
		if settings.Mode == store.PredeployModeRequire {
			rt.prunePredeploySnapshots(context.WithoutCancel(ctx), app)
			return nil, fmt.Errorf("%w: %s", deploy.ErrSnapshotRequired, reason)
		}
	} else if len(ids) > 0 {
		rt.logSnapshotLine(attemptID, fmt.Sprintf("pre-deploy snapshot taken (%d)", len(ids)), "stdout")
	}
	if err := rt.recheckReleaseGates(ctx, app, before); err != nil {
		rt.attachPredeploySnapshots(context.WithoutCancel(ctx), app, ids, "")
		return nil, err
	}
	return func(ctx context.Context, attemptID string) {
		rt.attachPredeploySnapshots(context.WithoutCancel(ctx), app, ids, attemptID)
	}, nil
}

// releaseGates are the reasons an app takes no deploy right now, each empty when that gate is open.
// freezeID tells one freeze from another: the end time in its text moves when a window opens again.
type releaseGates struct{ protection, freeze, freezeID, environment string }

func (rt *Router) readReleaseGates(ctx context.Context, svc store.DesiredService) (releaseGates, error) {
	g := releaseGates{protection: rt.appProtectedReason(ctx, svc.Name)}
	if rt.deploySafety != nil {
		st, err := deploy.CheckFreeze(ctx, rt.deploySafety, svc.Name, time.Now())
		if err != nil {
			return g, fmt.Errorf("check deploy freeze: %w", err)
		}
		if st.Frozen {
			g.freeze, g.freezeID = (&deploy.FrozenError{Status: st}).Error(), st.WindowID
		}
	}
	if svc.EnvironmentID != "" && rt.environments != nil {
		env, err := rt.environments.GetEnvironment(ctx, svc.EnvironmentID)
		if err != nil && !errors.Is(err, store.ErrEnvironmentNotFound) {
			return g, fmt.Errorf("check environment protection: %w", err)
		}
		if err == nil && rt.deployNeedsApproval(ctx, env) {
			g.environment = "environment " + env.Name + " is protected or needs approval now"
		}
	}
	return g, nil
}

// recheckReleaseGates stops a deploy when a gate closed during its snapshot. A gate that was already
// closed was overridden or approved by the caller, so it does not stop it again.
func (rt *Router) recheckReleaseGates(ctx context.Context, app string, before releaseGates) error {
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return fmt.Errorf("reload app after the pre-deploy snapshot: %w", err)
	}
	now, err := rt.readReleaseGates(ctx, *svc)
	if err != nil {
		return err
	}
	if now.freezeID == before.freezeID {
		now.freeze = before.freeze
	}
	for _, g := range [][2]string{{before.protection, now.protection}, {before.freeze, now.freeze}, {before.environment, now.environment}} {
		if g[1] != "" && g[1] != g[0] {
			return fmt.Errorf("%w: %s", deploy.ErrReleaseChanged, g[1])
		}
	}
	return nil
}

// getUnmoved reloads an app for a stale save and refuses when another deploy replaced image meanwhile.
func (rt *Router) getUnmoved(image string) func(context.Context, string) (*store.DesiredService, error) {
	return func(ctx context.Context, name string) (*store.DesiredService, error) {
		fresh, err := rt.apps.GetDesiredService(ctx, name)
		if err == nil && fresh.Image != image {
			return nil, deploy.ErrNewerRelease
		}
		return fresh, err
	}
}

func (rt *Router) logSnapshotLine(attemptID, line, stream string) {
	if attemptID == "" || rt.deployRecorder == nil {
		return
	}
	rt.deployRecorder.Progress(attemptID)(build.ProgressEvent{Step: "snapshot", Log: line, Stream: stream})
}

// snapshotRefusal returns the operator text of a deploy its snapshot step stopped, ok false for other errors.
func snapshotRefusal(err error) (string, bool) {
	for _, cause := range []error{deploy.ErrSnapshotRequired, deploy.ErrReleaseChanged} {
		if errors.Is(err, cause) {
			_, rest, _ := strings.Cut(err.Error(), cause.Error())
			return cause.Error() + rest, true
		}
	}
	return "", false
}

// deployRefusal is the operator text of a deploy a gate stopped before anything changed.
func deployRefusal(err error) (string, bool) {
	if msg, ok := snapshotRefusal(err); ok {
		return msg, true
	}
	if msg, ok := nodeFullRefusal(err); ok {
		return msg, true
	}
	if msg, ok := appLockRefusal(err); ok {
		return msg, true
	}
	if msg, ok := gateRefusal(err); ok {
		return msg, true
	}
	return signatureRefusal(err)
}

// takePredeploySnapshots backs up the app's databases and volumes. The reason is the first failure,
// empty when every snapshot was taken and recorded.
func (rt *Router) takePredeploySnapshots(ctx context.Context, svc store.DesiredService, settings store.PredeploySnapshotSettings) (ids []string, reason string) {
	dbs, volumes := appDatabaseNames(svc), svc.Volumes
	if svc.Image == "" {
		// Before the first release no volume exists yet.
		volumes = nil
	}
	if len(dbs) == 0 && len(volumes) == 0 {
		return nil, ""
	}
	fail := func(msg string) {
		if reason == "" {
			reason = msg
		}
	}
	if len(dbs) > 0 && rt.backupRunner == nil {
		dbs = nil
		fail("database backups are not configured on this control plane")
	}
	if len(volumes) > 0 && rt.serviceVolumeBackupRunner == nil {
		volumes = nil
		fail("volume backups are not configured on this control plane")
	}
	if len(dbs) == 0 && len(volumes) == 0 {
		return nil, reason
	}
	targetID, tErr := rt.snapshotTargetID(ctx, settings.TargetID)
	prior := rt.priorSucceededDeploy(ctx, svc.Name)
	// A canceled deploy must still leave its failed row behind.
	saveCtx := context.WithoutCancel(ctx)
	for _, dbName := range dbs {
		var row store.PredeploySnapshot
		if tErr != nil {
			row = store.PredeploySnapshot{App: svc.Name, PriorDeployID: prior, DatabaseName: dbName, Status: store.PredeploySnapshotFailed, Error: tErr.Error(), CreatedAt: time.Now().UTC().Format(time.RFC3339)}
			if id, idErr := randomPredeploySnapshotID(); idErr == nil {
				row.ID = id
			}
		} else {
			row = rt.snapshotOneDatabase(ctx, svc.Name, prior, targetID, dbName)
		}
		if row.Status == store.PredeploySnapshotFailed {
			rt.logger.Warn("api: predeploy snapshot failed", slog.String("app", svc.Name), slog.String("database", dbName), slog.String("error", row.Error))
			fail(dbName + ": " + row.Error)
		}
		if row.ID == "" {
			continue
		}
		if err := rt.predeploySnapshots.SavePredeploySnapshot(saveCtx, row); err != nil {
			rt.logger.Error("api: record predeploy snapshot failed", slog.String("id", row.ID), slog.String("error", err.Error()))
			fail(dbName + ": the snapshot could not be recorded")
			continue
		}
		ids = append(ids, row.ID)
	}
	if len(volumes) > 0 {
		rows := rt.snapshotVolumes(ctx, svc.Name, prior, targetID, tErr, []store.DesiredService{svc})
		for _, row := range rows {
			if row.ID != "" {
				ids = append(ids, row.ID)
			}
		}
		if msg := failedSnapshots(rows); msg != "" {
			fail(msg)
		}
	}
	return ids, reason
}

// attachPredeploySnapshots links the snapshots to the deploy they preceded and prunes old ones.
func (rt *Router) attachPredeploySnapshots(ctx context.Context, app string, ids []string, deployID string) {
	if rt.predeploySnapshots == nil || len(ids) == 0 {
		return
	}
	if deployID != "" {
		if err := rt.predeploySnapshots.AttachPredeploySnapshotsToDeploy(ctx, ids, deployID); err != nil {
			rt.logger.Warn("api: attach predeploy snapshots failed", slog.String("app", app), slog.String("error", err.Error()))
		}
	}
	rt.prunePredeploySnapshots(ctx, app)
}

// prunePredeploySnapshots keeps the newest snapshot batches per database and deletes the rest.
func (rt *Router) prunePredeploySnapshots(ctx context.Context, app string) {
	rows, err := rt.predeploySnapshots.ListPredeploySnapshots(ctx, app)
	if err != nil {
		return
	}
	keep := predeploySnapshotKeep()
	perDB := map[string]int{}
	for _, p := range rows {
		perDB[p.DatabaseName]++
		if perDB[p.DatabaseName] <= keep {
			continue
		}
		if p.RestoreStatus == store.PredeployRestoreRunning {
			continue
		}
		rt.deleteSnapshotBackup(ctx, p.BackupHistoryID)
		if err := rt.predeploySnapshots.DeletePredeploySnapshot(ctx, p.ID); err != nil {
			rt.logger.Warn("api: prune predeploy snapshot failed", slog.String("id", p.ID), slog.String("error", err.Error()))
		}
	}
}

type rollbackWithDataResource struct {
	DeployID   string                      `json:"deploy_id"`
	RollbackTo string                      `json:"rollback_to"`
	Snapshots  []predeploySnapshotResource `json:"snapshots"`
	// KeptDatabases are the databases the app used before; they are never changed, so the app can be pointed back.
	KeptDatabases []string                  `json:"kept_databases,omitempty"`
	DryRun        bool                      `json:"dry_run,omitempty"`
	Preview       []rollbackDataPreviewItem `json:"preview,omitempty"`
}

// rollbackWithDataRequest is the optional body of the rollback-with-data route.
type rollbackWithDataRequest struct {
	Confirm string `json:"confirm"`
	DryRun  bool   `json:"dry_run"`
}

// rollbackDataPreviewItem says what a data rollback leaves behind for one database.
type rollbackDataPreviewItem struct {
	Database             string `json:"database"`
	SnapshotAt           string `json:"snapshot_at"`
	SnapshotSizeBytes    int64  `json:"snapshot_size_bytes"`
	MinutesSinceSnapshot int64  `json:"minutes_since_snapshot"`
	WritesSince          string `json:"writes_since"`
	NewDatabase          string `json:"new_database"`
}

const (
	errCodeRollbackNoSnapshot      = "rollback_no_snapshot"
	errCodeRollbackConfirmRequired = "rollback_confirm_required"
)

// previewRollbackData lists what is lost per database; row counts are not measurable here, so the
// age of the snapshot stands in for them.
func previewRollbackData(usable []store.PredeploySnapshot, now time.Time) []rollbackDataPreviewItem {
	out := make([]rollbackDataPreviewItem, 0, len(usable))
	for _, p := range usable {
		item := rollbackDataPreviewItem{
			Database: p.DatabaseName, SnapshotAt: p.CreatedAt, SnapshotSizeBytes: p.SizeBytes,
			WritesSince: "unknown", NewDatabase: p.DatabaseName + "-rb-<id>",
		}
		if at, err := time.Parse(time.RFC3339, p.CreatedAt); err == nil && now.After(at) {
			item.MinutesSinceSnapshot = int64(now.Sub(at) / time.Minute)
		}
		out = append(out, item)
	}
	return out
}

// checkRollbackDataRequest refuses a data rollback with no snapshot or without the typed app name.
func checkRollbackDataRequest(app string, usable []store.PredeploySnapshot, req rollbackWithDataRequest) (status int, code, msg string) {
	if len(usable) == 0 {
		return http.StatusConflict, errCodeRollbackNoSnapshot, "no usable pre-deploy snapshot was recorded for this deploy"
	}
	if !req.DryRun && req.Confirm != app {
		return http.StatusBadRequest, errCodeRollbackConfirmRequired, "type the app name in confirm to roll back with data"
	}
	return 0, "", ""
}

// swapDatabaseLinks points the app's env refs from old database names to their restored copies.
func swapDatabaseLinks(svc store.DesiredService, swaps map[string]string) store.DesiredService {
	if len(svc.DatabaseEnv) > 0 {
		env := make(map[string]store.DatabaseEnvRef, len(svc.DatabaseEnv))
		for k, ref := range svc.DatabaseEnv {
			if n, ok := swaps[ref.Database]; ok {
				// The restored copy has no app role of its own.
				ref.Database, ref.Login = n, ""
			}
			env[k] = ref
		}
		svc.DatabaseEnv = env
	}
	if svc.DatabaseAttachment != nil {
		att := *svc.DatabaseAttachment
		if n, ok := swaps[att.DatabaseName]; ok {
			att.DatabaseName = n
		}
		svc.DatabaseAttachment = &att
	}
	return svc
}

func newRestoredDatabaseName(base string) (string, error) {
	buf := make([]byte, 3)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate restored database name: %w", err)
	}
	return base + "-rb-" + hex.EncodeToString(buf), nil
}

// handleRollbackWithData handles POST /api/v1/apps/{name}/deploys/{deployId}/rollback-with-data:
// restores the snapshots taken before deployId as new databases, then swaps the app's links to them
// and redeploys the previous release. The old databases are never touched.
func (rt *Router) handleRollbackWithData(w http.ResponseWriter, r *http.Request) {
	if rt.refusePredeployUnavailable(w) {
		return
	}
	if rt.cloneRestoreRunner == nil {
		writeError(w, http.StatusNotImplemented, "restores are not configured on this control plane (no master key set)")
		return
	}
	name, deployID := r.PathValue("name"), r.PathValue("deployId")
	req, ok := decodeJSON[rollbackWithDataRequest](w, r, 1<<16, decodeAllowEmpty())
	if !ok {
		return
	}
	existing, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: rollback with data: load app failed", err, slog.String("name", name))
		return
	}
	rows, err := rt.predeploySnapshots.ListPredeploySnapshotsForDeploy(r.Context(), name, deployID)
	if err != nil {
		rt.internalError(w, "api: rollback with data: list snapshots failed", err, slog.String("name", name))
		return
	}
	var usable []store.PredeploySnapshot
	for _, p := range rows {
		if p.Engine != snapshotEngineVolume && p.Status == store.PredeploySnapshotSucceeded && p.BackupHistoryID != "" && p.RestoreStatus != store.PredeployRestoreRunning {
			usable = append(usable, p)
		}
	}
	if len(usable) == 0 {
		writeCodedError(w, http.StatusConflict, errCodeRollbackNoSnapshot, "no usable pre-deploy snapshot was recorded for this deploy")
		return
	}
	priorID := usable[0].PriorDeployID
	target, ok := rt.findAttempt(r.Context(), name, priorID)
	if !ok {
		writeError(w, http.StatusConflict, "the release before this deploy is no longer available to roll back to")
		return
	}
	if rt.refuseIfProtectedEnvironment(w, r, name, "use the plain rollback and restore the data by hand") {
		return
	}
	if _, ok := rt.freezeGate(w, r, name, freezeOverride{}); !ok {
		return
	}
	pin := rt.rollbackPin(r.Context(), target)
	ref, status, msg := rt.rollbackImageRef(r.Context(), target, pin)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	if rt.hasRunningDeployAttempt(r.Context(), name) {
		writeError(w, http.StatusConflict, "a deploy for this app is already running")
		return
	}
	// Refuse before any data is restored; the detached redeploy checks again under the app lock.
	shared, err := deploy.SharedSecretKeys(r.Context(), rt.apps, *existing)
	if err != nil {
		rt.internalError(w, "api: rollback with data: list shared secrets failed", err, slog.String("name", name))
		return
	}
	preview := deploy.RestoreSnapshot(*existing, target.Snapshot, shared)
	if !rt.envContractDryRunGuard(w, r, existing, &preview) {
		return
	}

	if req.DryRun {
		writeJSON(w, http.StatusOK, rollbackWithDataResource{DeployID: deployID, RollbackTo: priorID, DryRun: true, Preview: previewRollbackData(usable, time.Now().UTC())})
		return
	}
	if status, code, msg := checkRollbackDataRequest(name, usable, req); status != 0 {
		writeCodedError(w, status, code, msg)
		return
	}

	type job struct {
		snap    store.PredeploySnapshot
		newName string
		cloneID string
		engine  string
	}
	jobs := make([]job, 0, len(usable))
	for _, p := range usable {
		newName, err := newRestoredDatabaseName(p.DatabaseName)
		if err != nil {
			rt.internalError(w, "api: rollback with data: name failed", err)
			return
		}
		src, err := rt.databases.GetDesiredDatabase(r.Context(), p.DatabaseName)
		if err != nil {
			writeError(w, http.StatusConflict, "database "+p.DatabaseName+" no longer exists")
			return
		}
		if !rt.createDesiredDatabase(w, r, databaseResource{Name: newName, Engine: src.Engine, Version: src.Version, ProjectID: src.ProjectID}) {
			return
		}
		cloneID, err := randomCloneRestoreID()
		if err != nil {
			rt.internalError(w, "api: rollback with data: id failed", err)
			return
		}
		if err := rt.predeploySnapshots.SetPredeploySnapshotRestore(r.Context(), p.ID, newName, store.PredeployRestoreRunning, ""); err != nil {
			rt.internalError(w, "api: rollback with data: record restore failed", err)
			return
		}
		p.RestoredDatabase, p.RestoreStatus = newName, store.PredeployRestoreRunning
		jobs = append(jobs, job{snap: p, newName: newName, cloneID: cloneID, engine: src.Engine})
	}

	// The restore outlives the request, so it must not use r.Context().
	go rt.finishRollbackWithData( //nolint:gosec // detached on purpose
		name, target, ref, pin, func(ctx context.Context) map[string]string {
			swaps := map[string]string{}
			for _, j := range jobs {
				err := rt.cloneRestoreRunner.RunCloneRestore(ctx, j.cloneID, j.snap.DatabaseName, j.newName, j.snap.BackupHistoryID, j.engine, databaseContainerName(j.newName), databaseControllerName(j.newName))
				if err != nil {
					rt.logger.Error("api: rollback with data: restore failed", slog.String("app", name), slog.String("database", j.snap.DatabaseName), slog.String("error", err.Error()))
					_ = rt.predeploySnapshots.SetPredeploySnapshotRestore(ctx, j.snap.ID, j.newName, store.PredeployRestoreFailed, err.Error())
					return nil
				}
				_ = rt.predeploySnapshots.SetPredeploySnapshotRestore(ctx, j.snap.ID, j.newName, store.PredeployRestoreSucceeded, "")
				swaps[j.snap.DatabaseName] = j.newName
			}
			return swaps
		})

	out := rollbackWithDataResource{DeployID: deployID, RollbackTo: priorID}
	for _, j := range jobs {
		out.Snapshots = append(out.Snapshots, toPredeploySnapshotResource(j.snap))
		out.KeptDatabases = append(out.KeptDatabases, j.snap.DatabaseName)
	}
	writeJSON(w, http.StatusAccepted, out)
}

// findAttempt returns the app's deploy attempt with this id.
func (rt *Router) findAttempt(ctx context.Context, app, id string) (store.DeployAttempt, bool) {
	if id == "" {
		return store.DeployAttempt{}, false
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, app)
	if err != nil {
		return store.DeployAttempt{}, false
	}
	for _, a := range attempts {
		if a.ID == id {
			return a, true
		}
	}
	return store.DeployAttempt{}, false
}

// finishRollbackWithData runs detached from the request: restores, swaps links, then redeploys.
func (rt *Router) finishRollbackWithData(app string, target store.DeployAttempt, ref string, pin *store.RollbackPin, restore func(ctx context.Context) map[string]string) {
	ctx := context.Background()
	swaps := restore(ctx)
	if swaps == nil {
		return
	}
	unlock := lockAppName(app)
	defer unlock()
	current, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		rt.logger.Error("api: rollback with data: reload app failed", slog.String("app", app), slog.String("error", err.Error()))
		return
	}
	shared, err := deploy.SharedSecretKeys(ctx, rt.apps, *current)
	if err != nil {
		rt.logger.Error("api: rollback with data: list shared secrets failed", slog.String("app", app), slog.String("error", err.Error()))
		return
	}
	restored := swapDatabaseLinks(deploy.RestoreAttempt(*current, target, shared), swaps)
	if deploy.LocalOnlyRef(pin, ref) {
		restored.PullPolicy = ""
	}
	refusal, contractDone := rt.envContractRefusal(ctx, current, &restored)
	if refusal != "" {
		rt.logger.Error("api: rollback with data: refused by the env contract", slog.String("app", app), slog.String("reason", refusal))
		return
	}
	if _, err := rt.executeConfirmedDeploy(ctx, restored, ref, confirmedDeployOptions{reason: "RollbackTo: " + target.ID + " with data", release: unlock, rollback: true}); err != nil {
		rt.logger.Error("api: rollback with data: redeploy failed", slog.String("app", app), slog.String("error", err.Error()))
		return
	}
	contractDone()
	rt.recordOperatorRollback(ctx, app)
}

func predeployStoreOf(s Store) PredeploySnapshotStore {
	p, _ := s.(PredeploySnapshotStore)
	return p
}

func (rt *Router) registerPredeploySnapshotRoutes(mux *http.ServeMux) {
	// Whether databases are snapshotted before each deploy.
	mux.HandleFunc("GET /api/v1/apps/{name}/predeploy-snapshot", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetPredeploySnapshotSettings))
	// Turns database snapshots before deploys on or off.
	mux.HandleFunc("PUT /api/v1/apps/{name}/predeploy-snapshot", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handlePutPredeploySnapshotSettings))
	// Snapshots taken before recent deploys.
	mux.HandleFunc("GET /api/v1/apps/{name}/predeploy-snapshots", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListPredeploySnapshots))
	// Restores the pre-deploy snapshot into new databases and redeploys the earlier release.
	mux.HandleFunc("POST /api/v1/apps/{name}/deploys/{deployId}/rollback-with-data", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.idempotentCost(rt.handleRollbackWithData)))
}
