package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// ProjectRestorePointStore is optional on the Store: a nil value makes the routes answer 501.
type ProjectRestorePointStore interface {
	CreateProjectRestorePoint(ctx context.Context, p store.ProjectRestorePoint) error
	SaveProjectRestorePointItem(ctx context.Context, it store.ProjectRestorePointItem) error
	SetProjectRestorePointStatus(ctx context.Context, id, status, errMsg string) error
	SetProjectRestorePointRestore(ctx context.Context, id, status, errMsg string) error
	SetProjectRestorePointItemRestore(ctx context.Context, it store.ProjectRestorePointItem) error
	GetProjectRestorePoint(ctx context.Context, projectID, id string) (store.ProjectRestorePoint, error)
	ListProjectRestorePoints(ctx context.Context, projectID string) ([]store.ProjectRestorePoint, error)
	DeleteProjectRestorePoint(ctx context.Context, projectID, id string) error
	FailInterruptedProjectRestorePoints(ctx context.Context) error
}

func projectRestorePointStoreOf(s Store) ProjectRestorePointStore {
	// ref: 61495b1fff22
	p, _ := s.(ProjectRestorePointStore)
	return p
}

type createRestorePointRequest struct {
	Label    string `json:"label,omitempty"`
	TargetID string `json:"target_id,omitempty"`
}

type restoreRestorePointRequest struct {
	Confirm      string `json:"confirm"`
	AllowPartial bool   `json:"allow_partial,omitempty"`
}

// restorePointScope is what one project holds that a point can capture.
type restorePointScope struct {
	apps      []store.DesiredService
	databases []string
}

func (rt *Router) restorePointSetting(ctx context.Context, key string) time.Duration {
	return time.Duration(rt.runtimeSettings.Limit(ctx, key)) * time.Second
}

func newRestorePointID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate restore point id: %w", err)
	}
	return "rp_" + hex.EncodeToString(buf), nil
}

// listOf decodes either a bare array or an {items:[...]} envelope.
func listOf[T any](raw json.RawMessage) ([]T, error) {
	var arr []T
	if err := json.Unmarshal(raw, &arr); err == nil {
		return arr, nil
	}
	var env struct {
		Items []T `json:"items"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("decode list: %w", err)
	}
	return env.Items, nil
}

func doList[T any](ctx context.Context, d iac.Doer, path string) ([]T, error) {
	var raw json.RawMessage
	if err := d.Do(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return nil, err
	}
	return listOf[T](raw)
}

// restorePointEngine reports engines whose dumps the backup runner can restore.
func restorePointEngine(engine string) bool {
	return slices.Contains([]string{store.EnginePostgres, store.EngineMySQL, store.EngineMariaDB}, engine)
}

func (rt *Router) loadRestorePointScope(ctx context.Context, d iac.Doer, projectID string) (restorePointScope, error) {
	var sc restorePointScope
	apps, err := rt.apps.ListDesiredServicesByProject(ctx, projectID)
	if err != nil {
		return sc, fmt.Errorf("list apps: %w", err)
	}
	sc.apps = apps
	dbs, err := doList[struct {
		Name   string `json:"name"`
		Engine string `json:"engine"`
	}](ctx, d, "/api/v1/projects/"+url.PathEscape(projectID)+"/databases")
	if err != nil {
		return sc, fmt.Errorf("list databases: %w", err)
	}
	for _, db := range dbs {
		if restorePointEngine(db.Engine) {
			sc.databases = append(sc.databases, db.Name)
		}
	}
	return sc, nil
}

// needsBackup is true when the point must run a volume or database backup, and so needs a target.
func (sc restorePointScope) needsBackup() bool {
	for _, a := range sc.apps {
		if len(toAppVolumeResources(a)) > 0 {
			return true
		}
	}
	return len(sc.databases) > 0
}

func (sc restorePointScope) refs(projectID string) []resourceRef {
	names := make([]string, 0, len(sc.apps))
	for _, a := range sc.apps {
		names = append(names, a.Name)
	}
	return append(append([]resourceRef{projectRef(projectID)}, appRefs(names)...), databaseRefs(sc.databases)...)
}

func (rt *Router) loadRestorePointProject(w http.ResponseWriter, r *http.Request) (store.Project, bool) {
	if rt.projectRestorePoints == nil || rt.projects == nil {
		writeError(w, http.StatusNotImplemented, "restore points are not available on this control plane")
		return store.Project{}, false
	}
	id := r.PathValue("id")
	p, err := rt.projects.GetProject(r.Context(), id)
	if errors.Is(err, store.ErrProjectNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return store.Project{}, false
	}
	if err != nil {
		rt.internalError(w, "api: restore point: get project failed", err, slog.String("id", id))
		return store.Project{}, false
	}
	return p, true
}

// handleCreateRestorePoint captures the latest deploy, database backups and volume backups of a project together, in the background (POST .../restore-points).
func (rt *Router) handleCreateRestorePoint(w http.ResponseWriter, r *http.Request) {
	p, ok := rt.loadRestorePointProject(w, r)
	if !ok {
		return
	}
	var req createRestorePointRequest
	if r.ContentLength != 0 {
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	d := rt.iacDoer(r)
	sc, err := rt.loadRestorePointScope(r.Context(), d, p.ID)
	if err != nil {
		rt.internalError(w, "api: create restore point: scope failed", err, slog.String("id", p.ID))
		return
	}
	if !rt.authorizeRefs(w, r, AbilityWriteSensitive, notFoundAs(http.StatusNotFound, "project not found"), sc.refs(p.ID)...) || !rt.authorizeAgentRefs(w, r, sc.refs(p.ID)...) {
		return
	}
	pt, err := rt.startRestorePoint(r.Context(), d, p.ID, req.Label, rt.actorLabel(r), req.TargetID, sc)
	if err != nil {
		rt.internalError(w, "api: create restore point failed", err, slog.String("id", p.ID))
		return
	}
	writeJSON(w, http.StatusAccepted, pt)
}

// startRestorePoint records the point and captures it in the background; the caller has already authorized.
func (rt *Router) startRestorePoint(ctx context.Context, d iac.Doer, projectID, label, actor, targetID string, sc restorePointScope) (store.ProjectRestorePoint, error) {
	id, err := newRestorePointID()
	if err != nil {
		return store.ProjectRestorePoint{}, err
	}
	pt := store.ProjectRestorePoint{ID: id, ProjectID: projectID, Label: label, Status: store.RestorePointRunning, CreatedBy: manualRestoreActor(actor), CreatedAt: time.Now().UTC().Format(time.RFC3339), Items: []store.ProjectRestorePointItem{}}
	if err := rt.projectRestorePoints.CreateProjectRestorePoint(ctx, pt); err != nil {
		return pt, err
	}
	go rt.captureRestorePoint(d, pt, targetID, sc) //nolint:gosec // outlives the request on purpose, bounded by the restore point time limit
	return pt, nil
}

func (rt *Router) captureRestorePoint(d iac.Doer, pt store.ProjectRestorePoint, targetID string, sc restorePointScope) {
	bg := context.Background()
	ctx, cancel := context.WithTimeout(bg, rt.restorePointSetting(bg, runtimesettings.KeyProjectRestorePointTimeoutSec))
	defer cancel()
	status, msg := rt.captureItems(ctx, d, pt, targetID, sc)
	if err := rt.projectRestorePoints.SetProjectRestorePointStatus(bg, pt.ID, status, msg); err != nil {
		rt.logger.Error("api: restore point: save status failed", slog.String("error", err.Error()), slog.String("id", pt.ID))
	}
	rt.trimRestorePoints(bg, d, pt.ProjectID)
}

func (rt *Router) saveRestoreItem(ctx context.Context, it store.ProjectRestorePointItem) {
	if err := rt.projectRestorePoints.SaveProjectRestorePointItem(ctx, it); err != nil {
		rt.logger.Error("api: restore point: save item failed", slog.String("error", err.Error()), slog.String("id", it.PointID), slog.String("name", it.Name))
	}
}

func (rt *Router) captureItems(ctx context.Context, d iac.Doer, pt store.ProjectRestorePoint, targetID string, sc restorePointScope) (string, string) {
	bg := context.WithoutCancel(ctx)
	failed, okCount := 0, 0
	record := func(it store.ProjectRestorePointItem, err error) {
		it.PointID = pt.ID
		if err != nil {
			it.Status, it.Error = store.RestorePointFailed, err.Error()
			failed++
		} else {
			it.Status = store.RestorePointReady
			okCount++
		}
		rt.saveRestoreItem(bg, it)
	}
	label := "restore-point:" + pt.ID
	var target string
	if sc.needsBackup() {
		var err error
		if target, err = rt.pickBackupTarget(ctx, d, targetID); err != nil {
			record(store.ProjectRestorePointItem{Kind: "database", Name: "backup-target"}, err)
			return store.RestorePointFailed, err.Error()
		}
	}
	for _, a := range sc.apps {
		deployID, err := latestSucceededDeploy(ctx, d, a.Name)
		record(store.ProjectRestorePointItem{Kind: "app", Name: a.Name, DeployID: deployID}, err)
		if err == nil {
			_ = d.Do(ctx, http.MethodPut, "/api/v1/apps/"+url.PathEscape(a.Name)+"/deploys/"+url.PathEscape(deployID)+"/pin", nil, nil)
		}
		// A deploy snapshot misses env edits made without a redeploy, so the current env revision is kept too.
		if rev, err := currentEnvRevision(ctx, d, a.Name); err != nil || rev > 0 {
			record(store.ProjectRestorePointItem{Kind: restoreKindEnv, Name: a.Name, DeployID: strconv.Itoa(rev)}, err)
		}
		for _, v := range toAppVolumeResources(a) {
			base := "/api/v1/apps/" + url.PathEscape(a.Name) + "/volumes/" + url.PathEscape(v.Name)
			// Restoring the point replaces the whole volume, so it must hold everything.
			hid, err := rt.runPinnedBackup(ctx, d, base, triggerVolumeBackupRequest{TargetID: target, IncludeExcluded: true})
			record(store.ProjectRestorePointItem{Kind: "volume", Name: a.Name, Volume: v.Name, BackupHistoryID: hid}, err)
		}
	}
	for _, db := range sc.databases {
		hid, err := rt.runPinnedBackup(ctx, d, "/api/v1/databases/"+url.PathEscape(db), triggerBackupRequest{TargetID: target, Label: label})
		record(store.ProjectRestorePointItem{Kind: "database", Name: db, BackupHistoryID: hid}, err)
	}
	switch {
	case failed == 0 && okCount > 0:
		return store.RestorePointReady, ""
	case okCount == 0:
		return store.RestorePointFailed, "nothing could be captured"
	}
	return store.RestorePointPartial, fmt.Sprintf("%d items failed", failed)
}

// restoreKindEnv items carry the env revision number in DeployID; values are never stored on the point.
const restoreKindEnv = "env"

// currentEnvRevision is 0 when the app has no revision yet. A body without the revisions key is an error, never an empty list.
func currentEnvRevision(ctx context.Context, d iac.Doer, app string) (int, error) {
	var raw json.RawMessage
	if err := d.Do(ctx, http.MethodGet, "/api/v1/apps/"+url.PathEscape(app)+"/env/revisions?limit=1", nil, &raw); err != nil {
		return 0, fmt.Errorf("read env revisions: %w", err)
	}
	var resp struct {
		Revisions *[]envRevisionResource `json:"revisions"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil || resp.Revisions == nil {
		return 0, errors.New("read env revisions: unexpected response shape")
	}
	best := 0
	for _, r := range *resp.Revisions {
		best = max(best, r.Rev)
	}
	return best, nil
}

func (rt *Router) pickBackupTarget(ctx context.Context, d iac.Doer, requested string) (string, error) {
	if requested != "" {
		return requested, nil
	}
	targets, err := doList[struct {
		ID string `json:"id"`
	}](ctx, d, "/api/v1/backup-targets")
	if err != nil {
		return "", fmt.Errorf("list backup targets: %w", err)
	}
	if len(targets) == 0 {
		return "", errors.New("no backup target is configured")
	}
	return targets[0].ID, nil
}

func latestSucceededDeploy(ctx context.Context, d iac.Doer, app string) (string, error) {
	attempts, err := doList[struct {
		ID        string    `json:"id"`
		Status    string    `json:"status"`
		StartedAt time.Time `json:"started_at"`
	}](ctx, d, "/api/v1/apps/"+url.PathEscape(app)+"/deploy-attempts")
	if err != nil {
		return "", err
	}
	best, bestAt := "", time.Time{}
	for _, a := range attempts {
		if a.Status == "succeeded" && (best == "" || a.StartedAt.After(bestAt)) {
			best, bestAt = a.ID, a.StartedAt
		}
	}
	if best == "" {
		return "", errors.New("no succeeded deploy to return to")
	}
	return best, nil
}

// waitHistory polls a history list until the entry with this id leaves the running state.
func (rt *Router) waitHistory(ctx context.Context, d iac.Doer, path, id string) error {
	poll := rt.restorePointSetting(ctx, runtimesettings.KeyProjectRestorePointPollSeconds)
	for {
		rows, err := doList[struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Error  string `json:"error"`
		}](ctx, d, path)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if row.ID != id {
				continue
			}
			switch row.Status {
			case store.BackupStatusSucceeded:
				return nil
			case store.BackupStatusCanceled:
				return errors.New(row.Error)
			case store.BackupStatusFailed:
				return errors.New(strings.TrimSpace("failed " + row.Error))
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timed out: %w", ctx.Err())
		case <-time.After(poll):
		}
	}
}

func (rt *Router) runPinnedBackup(ctx context.Context, d iac.Doer, base string, body any) (string, error) {
	var started backupHistoryResource
	if err := d.Do(ctx, http.MethodPost, base+"/backups", body, &started); err != nil {
		return "", err
	}
	if err := rt.waitHistory(ctx, d, base+"/backups", started.ID); err != nil {
		return started.ID, err
	}
	if err := d.Do(ctx, http.MethodPut, base+"/backups/"+url.PathEscape(started.ID)+"/pin", nil, nil); err != nil {
		return started.ID, fmt.Errorf("pin backup: %w", err)
	}
	return started.ID, nil
}

// trimRestorePoints drops the oldest points past the cap and unpins what they held.
func (rt *Router) trimRestorePoints(ctx context.Context, d iac.Doer, projectID string) {
	keep := rt.runtimeSettings.Limit(ctx, runtimesettings.KeyProjectRestorePointsMax)
	all, err := rt.projectRestorePoints.ListProjectRestorePoints(ctx, projectID)
	// Scheduled points have their own retention, so they never push a manual point out.
	points := slices.DeleteFunc(slices.Clone(all), func(p store.ProjectRestorePoint) bool { return p.CreatedBy == restoreScheduleCreator })
	if err != nil || len(points) <= keep {
		return
	}
	for _, old := range points[keep:] {
		if old.Status == store.RestorePointRunning || old.RestoreStatus == store.RestorePointRunning {
			continue
		}
		rt.releaseRestorePoint(ctx, d, old)
		if err := rt.projectRestorePoints.DeleteProjectRestorePoint(ctx, projectID, old.ID); err != nil {
			rt.logger.Warn("api: restore point: trim failed", slog.String("error", err.Error()), slog.String("id", old.ID))
		}
	}
}

// deployPinHeldElsewhere reports whether another point of the project still
// references the same deploy, since two points can share one pin.
func (rt *Router) deployPinHeldElsewhere(ctx context.Context, pt store.ProjectRestorePoint, app, deployID string) bool {
	all, err := rt.projectRestorePoints.ListProjectRestorePoints(ctx, pt.ProjectID)
	if err != nil {
		return true
	}
	for _, other := range all {
		if other.ID == pt.ID {
			continue
		}
		for _, it := range other.Items {
			if it.Kind == "app" && it.Name == app && it.DeployID == deployID {
				return true
			}
		}
	}
	return false
}

func (rt *Router) releaseRestorePoint(ctx context.Context, d iac.Doer, pt store.ProjectRestorePoint) {
	for _, it := range pt.Items {
		var path string
		switch {
		case it.Kind == "database" && it.BackupHistoryID != "":
			path = "/api/v1/databases/" + url.PathEscape(it.Name) + "/backups/" + url.PathEscape(it.BackupHistoryID) + "/pin"
		case it.Kind == "volume" && it.BackupHistoryID != "":
			path = "/api/v1/apps/" + url.PathEscape(it.Name) + "/volumes/" + url.PathEscape(it.Volume) + "/backups/" + url.PathEscape(it.BackupHistoryID) + "/pin"
		case it.Kind == "app" && it.DeployID != "":
			if rt.deployPinHeldElsewhere(ctx, pt, it.Name, it.DeployID) {
				continue
			}
			path = "/api/v1/apps/" + url.PathEscape(it.Name) + "/deploys/" + url.PathEscape(it.DeployID) + "/pin"
		default:
			continue
		}
		_ = d.Do(ctx, http.MethodDelete, path, nil, nil)
	}
}

// handleListRestorePoints lists the project restore points, newest first (GET .../restore-points).
func (rt *Router) handleListRestorePoints(w http.ResponseWriter, r *http.Request) {
	p, ok := rt.loadRestorePointProject(w, r)
	if !ok {
		return
	}
	if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "project not found"), projectRef(p.ID)) {
		return
	}
	points, err := rt.projectRestorePoints.ListProjectRestorePoints(r.Context(), p.ID)
	if err != nil {
		rt.internalError(w, "api: list restore points failed", err, slog.String("id", p.ID))
		return
	}
	if points == nil {
		points = []store.ProjectRestorePoint{}
	}
	writeJSON(w, http.StatusOK, points)
}

func (rt *Router) loadRestorePoint(w http.ResponseWriter, r *http.Request, ability string) (store.Project, store.ProjectRestorePoint, bool) {
	p, ok := rt.loadRestorePointProject(w, r)
	if !ok {
		return p, store.ProjectRestorePoint{}, false
	}
	if !rt.authorizeRefs(w, r, ability, notFoundAs(http.StatusNotFound, "project not found"), projectRef(p.ID)) {
		return p, store.ProjectRestorePoint{}, false
	}
	pt, err := rt.projectRestorePoints.GetProjectRestorePoint(r.Context(), p.ID, r.PathValue("pointId"))
	if errors.Is(err, store.ErrProjectRestorePointNotFound) {
		writeError(w, http.StatusNotFound, "restore point not found")
		return p, pt, false
	}
	if err != nil {
		rt.internalError(w, "api: get restore point failed", err, slog.String("id", p.ID))
		return p, pt, false
	}
	return p, pt, true
}

// handleGetRestorePoint returns one restore point with its items (GET .../restore-points/{pointId}).
func (rt *Router) handleGetRestorePoint(w http.ResponseWriter, r *http.Request) {
	if _, pt, ok := rt.loadRestorePoint(w, r, AbilityRead); ok {
		writeJSON(w, http.StatusOK, pt)
	}
}

// handleDeleteRestorePoint handles DELETE .../restore-points/{pointId}: it unpins, the backups stay.
func (rt *Router) handleDeleteRestorePoint(w http.ResponseWriter, r *http.Request) {
	p, pt, ok := rt.loadRestorePoint(w, r, AbilityWriteSensitive)
	if !ok {
		return
	}
	if pt.Status == store.RestorePointRunning || pt.RestoreStatus == store.RestorePointRunning {
		writeError(w, http.StatusConflict, "restore point is still running")
		return
	}
	rt.releaseRestorePoint(r.Context(), rt.iacDoer(r), pt)
	if err := rt.projectRestorePoints.DeleteProjectRestorePoint(r.Context(), p.ID, pt.ID); err != nil {
		rt.internalError(w, "api: delete restore point failed", err, slog.String("id", pt.ID))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleRestoreRestorePoint handles POST .../restore-points/{pointId}/restore.
func (rt *Router) handleRestoreRestorePoint(w http.ResponseWriter, r *http.Request) {
	p, pt, ok := rt.loadRestorePoint(w, r, AbilityRoot)
	if !ok {
		return
	}
	var req restoreRestorePointRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Confirm != p.Name {
		writeError(w, http.StatusBadRequest, "confirm must be the project name")
		return
	}
	if pt.Status == store.RestorePointPartial && !req.AllowPartial {
		writeError(w, http.StatusConflict, "restore point is partial: set allow_partial to restore what it holds")
		return
	}
	if pt.Status != store.RestorePointReady && pt.Status != store.RestorePointPartial {
		writeError(w, http.StatusConflict, "restore point is not ready")
		return
	}
	if pt.RestoreStatus == store.RestorePointRunning {
		writeError(w, http.StatusConflict, "a restore is already running")
		return
	}
	var names, dbs []string
	for _, it := range pt.Items {
		if it.Status != store.RestorePointReady {
			continue
		}
		switch it.Kind {
		case "app", "volume", restoreKindEnv:
			names = append(names, it.Name)
		case "database":
			dbs = append(dbs, it.Name)
		}
	}
	refs := append(append([]resourceRef{projectRef(p.ID)}, appRefs(names)...), databaseRefs(dbs)...)
	if !rt.authorizeRefs(w, r, AbilityRoot, notFoundAs(http.StatusNotFound, "project not found"), refs...) || !rt.authorizeAgentRefs(w, r, refs...) {
		return
	}
	if err := rt.verifyRestorePointBackups(r.Context(), pt); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	// One restore per project: a second job would restart workloads the first is still restoring.
	if _, busy := projectRestoreSlots.LoadOrStore(p.ID, struct{}{}); busy {
		writeError(w, http.StatusConflict, "a restore is already running for this project")
		return
	}
	if rt.otherRestoreRunning(r.Context(), p.ID, pt.ID) {
		projectRestoreSlots.Delete(p.ID)
		writeError(w, http.StatusConflict, "a restore is already running for this project")
		return
	}
	if err := rt.projectRestorePoints.SetProjectRestorePointRestore(r.Context(), pt.ID, store.RestorePointRunning, ""); err != nil {
		projectRestoreSlots.Delete(p.ID)
		rt.internalError(w, "api: restore point: mark restore failed", err, slog.String("id", pt.ID))
		return
	}
	d := rt.iacDoer(r)
	actor := rt.actorLabel(r)
	go func() { //nolint:gosec // outlives the request on purpose, bounded by the restore point time limit
		defer projectRestoreSlots.Delete(p.ID)
		rt.runProjectRestore(d, p, pt, req.AllowPartial, actor)
	}() //nolint:gosec // outlives the request on purpose, bounded by the restore point time limit
	pt.RestoreStatus = store.RestorePointRunning
	writeJSON(w, http.StatusAccepted, pt)
}

// projectRestoreSlots holds the project ids with a restore in flight.
var projectRestoreSlots sync.Map

// otherRestoreRunning covers a restore another point of the project still shows as running.
func (rt *Router) otherRestoreRunning(ctx context.Context, projectID, exceptID string) bool {
	all, err := rt.projectRestorePoints.ListProjectRestorePoints(ctx, projectID)
	if err != nil {
		return true
	}
	for _, p := range all {
		if p.ID != exceptID && p.RestoreStatus == store.RestorePointRunning {
			return true
		}
	}
	return false
}

// verifyRestorePointBackups refuses a point whose recorded backup is gone or belongs to another resource.
func (rt *Router) verifyRestorePointBackups(ctx context.Context, pt store.ProjectRestorePoint) error {
	if rt.backupHistory == nil {
		return errors.New("backups are not available on this control plane")
	}
	for _, it := range pt.Items {
		if it.Status != store.RestorePointReady || it.BackupHistoryID == "" {
			continue
		}
		h, err := rt.backupHistory.GetBackupHistory(ctx, it.BackupHistoryID)
		if err != nil {
			return fmt.Errorf("backup for %s is no longer available", it.Name)
		}
		owns := (it.Kind == "database" && h.DatabaseName == it.Name) || (it.Kind == "volume" && h.ServiceName == it.Name && h.VolumeName == it.Volume)
		if !owns || h.Status != store.BackupStatusSucceeded {
			return fmt.Errorf("backup for %s does not match this restore point", it.Name)
		}
		if err := backup.RefuseEmptyBackup(h); err != nil {
			return fmt.Errorf("%s: %w", it.Name, err)
		}
	}
	return nil
}

func (rt *Router) runProjectRestore(d iac.Doer, p store.Project, pt store.ProjectRestorePoint, allowPartial bool, actor string) {
	bg := context.Background()
	ctx, cancel := context.WithTimeout(bg, rt.restorePointSetting(bg, runtimesettings.KeyProjectRestorePointTimeoutSec))
	defer cancel()
	err := rt.restoreSteps(ctx, d, p, pt, allowPartial, actor)
	status, msg := store.RestorePointSucceeded, ""
	if err != nil {
		status, msg = store.RestorePointFailed, err.Error()
	}
	if serr := rt.projectRestorePoints.SetProjectRestorePointRestore(bg, pt.ID, status, msg); serr != nil {
		rt.logger.Error("api: restore point: save restore status failed", slog.String("error", serr.Error()), slog.String("id", pt.ID))
	}
}

func (rt *Router) restoreSteps(ctx context.Context, d iac.Doer, p store.Project, pt store.ProjectRestorePoint, allowPartial bool, actor string) error {
	bg := context.WithoutCancel(ctx)
	if err := rt.verifyRestorePointEnv(ctx, d, pt); err != nil {
		return err
	}
	sc, err := rt.loadRestorePointScope(ctx, d, p.ID)
	if err != nil {
		return err
	}
	// A project stopped by an earlier failed restore has no database to back up, so bring it up first.
	if len(sc.databases) > 0 {
		_ = d.Do(ctx, http.MethodPost, "/api/v1/projects/"+url.PathEscape(p.ID)+"/start", nil, nil)
	}
	// A safety point first, so a bad restore can itself be undone.
	safetyID, err := newRestorePointID()
	if err != nil {
		return err
	}
	safety := store.ProjectRestorePoint{ID: safetyID, ProjectID: p.ID, Label: "pre-restore:" + pt.ID, Status: store.RestorePointRunning, CreatedBy: manualRestoreActor(actor), CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	if err := rt.projectRestorePoints.CreateProjectRestorePoint(bg, safety); err != nil {
		return err
	}
	status, msg := rt.captureItems(ctx, d, safety, "", sc)
	_ = rt.projectRestorePoints.SetProjectRestorePointStatus(bg, safety.ID, status, msg)
	if status != store.RestorePointReady && !allowPartial {
		return fmt.Errorf("safety restore point %s is %s: %s", safety.ID, status, msg)
	}
	if err := d.Do(ctx, http.MethodPost, "/api/v1/projects/"+url.PathEscape(p.ID)+"/stop", nil, nil); err != nil {
		return fmt.Errorf("stop project: %w", err)
	}
	done, err := rt.restoreItems(ctx, d, pt)
	if err != nil {
		// Restarting is the smaller safe option: a roll forward would need a second full restore on top of a half restored state.
		return rt.recoverAfterFailedRestore(bg, d, p.ID, safety.ID, done, err)
	}
	if err := d.Do(ctx, http.MethodPost, "/api/v1/projects/"+url.PathEscape(p.ID)+"/start", nil, nil); err != nil {
		return fmt.Errorf("start project: %w", err)
	}
	return nil
}

// recoverAfterFailedRestore restarts the stopped project and says what was and was not restored.
func (rt *Router) recoverAfterFailedRestore(bg context.Context, d iac.Doer, projectID, safetyID string, done []string, cause error) error {
	ctx, cancel := context.WithTimeout(bg, rt.restorePointSetting(bg, runtimesettings.KeyProjectRestorePointTimeoutSec))
	defer cancel()
	state := "project restarted"
	if err := d.Do(ctx, http.MethodPost, "/api/v1/projects/"+url.PathEscape(projectID)+"/start", nil, nil); err != nil {
		state = "project could not be restarted (" + err.Error() + ")"
	}
	restored := "nothing"
	if len(done) > 0 {
		restored = strings.Join(done, ", ")
	}
	return fmt.Errorf("%w; restored before the failure: %s; the rest was not restored; %s; undo with safety point %s", cause, restored, state, safetyID)
}

// restoreItems runs the steps in order and returns the labels of the ones that finished.
func (rt *Router) restoreItems(ctx context.Context, d iac.Doer, pt store.ProjectRestorePoint) ([]string, error) {
	bg := context.WithoutCancel(ctx)
	var done []string
	step := func(it store.ProjectRestorePointItem, do func() error) error {
		it.RestoreStatus = store.RestorePointRunning
		_ = rt.projectRestorePoints.SetProjectRestorePointItemRestore(bg, it)
		err := do()
		it.RestoreStatus, it.RestoreError = store.RestorePointSucceeded, ""
		if err != nil {
			it.RestoreStatus, it.RestoreError = store.RestorePointFailed, err.Error()
		}
		_ = rt.projectRestorePoints.SetProjectRestorePointItemRestore(bg, it)
		if err != nil {
			return fmt.Errorf("restore %s %s: %w", it.Kind, it.Name, err)
		}
		done = append(done, it.Kind+" "+it.Name)
		return nil
	}
	body := func(id string) triggerRestoreRequest { return triggerRestoreRequest{BackupID: id} }
	// Env goes last so it wins over whatever env the rolled back deploy carried.
	for _, kind := range []string{"database", "volume", "app", restoreKindEnv} {
		for _, it := range pt.Items {
			if it.Kind != kind || it.Status != store.RestorePointReady {
				continue
			}
			err := step(it, func() error {
				switch it.Kind {
				case "database":
					base := "/api/v1/databases/" + url.PathEscape(it.Name)
					var started restoreHistoryResource
					if err := d.Do(ctx, http.MethodPost, base+"/restore", body(it.BackupHistoryID), &started); err != nil {
						return err
					}
					return rt.waitHistory(ctx, d, base+"/restores", started.ID)
				case "volume":
					base := "/api/v1/apps/" + url.PathEscape(it.Name) + "/volumes/" + url.PathEscape(it.Volume)
					var started restoreHistoryResource
					if err := d.Do(ctx, http.MethodPost, base+"/restore", body(it.BackupHistoryID), &started); err != nil {
						return err
					}
					return rt.waitHistory(ctx, d, base+"/restores", started.ID)
				case restoreKindEnv:
					return d.Do(ctx, http.MethodPost, "/api/v1/apps/"+url.PathEscape(it.Name)+"/env/revisions/"+url.PathEscape(it.DeployID)+"/restore", envRevisionRestoreRequest{Confirm: it.Name}, nil)
				}
				return d.Do(ctx, http.MethodPost, "/api/v1/apps/"+url.PathEscape(it.Name)+"/deploys/"+url.PathEscape(it.DeployID)+"/rollback", nil, nil)
			})
			if err != nil {
				return done, err
			}
		}
	}
	return done, nil
}

func (rt *Router) initProjectRestorePoints() {
	// Once, because the loopback handler is built mid-run and must not fail live runs.
	rt.restorePointBootOnce.Do(func() {
		if rt.projectRestorePoints != nil {
			if err := rt.projectRestorePoints.FailInterruptedProjectRestorePoints(context.Background()); err != nil {
				rt.logger.Warn("api: restore points: mark interrupted failed", slog.String("error", err.Error()))
			}
		}
	})
}

// manualRestoreActor keeps a user or token name from posing as the schedule worker, which retention trusts.
func manualRestoreActor(actor string) string {
	if actor == restoreScheduleCreator {
		return actor + " (user)"
	}
	return actor
}

// verifyRestorePointEnv refuses a restore whose saved env revision is gone, before any live data changes.
func (rt *Router) verifyRestorePointEnv(ctx context.Context, d iac.Doer, pt store.ProjectRestorePoint) error {
	for _, it := range pt.Items {
		if it.Kind != restoreKindEnv || it.Status != store.RestorePointReady {
			continue
		}
		want, err := strconv.Atoi(it.DeployID)
		if err != nil {
			return fmt.Errorf("env revision for %s is not valid", it.Name)
		}
		var raw json.RawMessage
		if err := d.Do(ctx, http.MethodGet, "/api/v1/apps/"+url.PathEscape(it.Name)+"/env/revisions?limit="+strconv.Itoa(envRevisionsListMax), nil, &raw); err != nil {
			return fmt.Errorf("read env revisions for %s: %w", it.Name, err)
		}
		// An empty body carries nothing to check; the env restore step still fails on a missing revision.
		if len(raw) == 0 {
			continue
		}
		var resp struct {
			Revisions []envRevisionResource `json:"revisions"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return fmt.Errorf("read env revisions for %s: unexpected response shape", it.Name)
		}
		found, oldest := false, 0
		for _, r := range resp.Revisions {
			found = found || r.Rev == want
			if oldest == 0 || r.Rev < oldest {
				oldest = r.Rev
			}
		}
		// A full page that starts above the wanted number only says the list is capped.
		if !found && (len(resp.Revisions) < envRevisionsListMax || want >= oldest) {
			return fmt.Errorf("env revision %d for %s is no longer available", want, it.Name)
		}
	}
	return nil
}
