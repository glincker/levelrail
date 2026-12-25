package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/rehydrate"
	"github.com/glincker/levelrail/internal/store"
)

type fakeVolumeRestoreRunner struct {
	err   error
	calls chan volumeRestoreRunCall
}

type volumeRestoreRunCall struct {
	historyID, serviceName, volumeName, dockerVolumeName, backupHistoryID string
}

func newFakeVolumeRestoreRunner() *fakeVolumeRestoreRunner {
	return &fakeVolumeRestoreRunner{calls: make(chan volumeRestoreRunCall, 4)}
}

func (f *fakeVolumeRestoreRunner) RunVolumeRestore(_ context.Context, historyID, serviceName, volumeName, dockerVolumeName, backupHistoryID string) error {
	f.calls <- volumeRestoreRunCall{historyID, serviceName, volumeName, dockerVolumeName, backupHistoryID}
	return f.err
}

func (f *fakeVolumeRestoreRunner) awaitCall(t *testing.T) volumeRestoreRunCall {
	t.Helper()
	select {
	case c := <-f.calls:
		return c
	case <-time.After(2 * time.Second):
		t.Fatal("RunVolumeRestore was not called within the deadline")
		return volumeRestoreRunCall{}
	}
}

func newTestRouterWithVolumeRestoreRunner(t *testing.T, runner ServiceVolumeRestoreRunner) (*Router, *store.DB) {
	t.Helper()
	db := openTestDB(t)
	logger := slog.New(slog.NewTextHandler(discardWriter{}, nil))
	return NewRouter(logger, testBrand(), db, WithServiceVolumeRestoreRunner(runner)), db
}

func TestHandleTriggerVolumeRestore_NoRunnerConfigured(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/volumes/data/restore", `{"backup_id":"bkh_1"}`))
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotImplemented)
	}
}

func TestHandleTriggerVolumeRestore_BackupNotFound(t *testing.T) {
	t.Parallel()
	runner := newFakeVolumeRestoreRunner()
	rt, db := newTestRouterWithVolumeRestoreRunner(t, runner)
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/volumes/data/restore", `{"backup_id":"bkh_missing"}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleTriggerVolumeRestore_BackupBelongsToDifferentVolume(t *testing.T) {
	t.Parallel()
	runner := newFakeVolumeRestoreRunner()
	rt, db := newTestRouterWithVolumeRestoreRunner(t, runner)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{
		Name:  "web",
		Image: "levelrail/thesvg:abc1234",
		Volumes: []store.ServiceVolume{
			{Name: "app-web-data", ContainerPath: "/data"},
			{Name: "app-web-cache", ContainerPath: "/cache"},
		},
	}); err != nil {
		t.Fatalf("seed service: %v", err)
	}
	target := seedBackupTargetForAPI(t, db)

	if err := db.StartBackupHistory(context.Background(), store.BackupHistory{
		ID: "bkh_1", ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "cache",
		TargetID: target.ID, ObjectKey: "volumes/web/cache/1.tar", StartedAt: "2026-08-14T00:00:00Z",
	}); err != nil {
		t.Fatalf("seed backup history: %v", err)
	}
	if err := db.FinishBackupHistory(context.Background(), "bkh_1", store.BackupStatusSucceeded, 10, "sum", "", "2026-08-14T00:01:00Z"); err != nil {
		t.Fatalf("finish backup history: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/volumes/data/restore", `{"backup_id":"bkh_1"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d (backup belongs to a different volume), body = %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestHandleTriggerVolumeRestore_RefusesUnsuccessfulBackup(t *testing.T) {
	t.Parallel()
	runner := newFakeVolumeRestoreRunner()
	rt, db := newTestRouterWithVolumeRestoreRunner(t, runner)
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)
	target := seedBackupTargetForAPI(t, db)

	if err := db.StartBackupHistory(context.Background(), store.BackupHistory{
		ID: "bkh_1", ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "data",
		TargetID: target.ID, ObjectKey: "volumes/web/data/1.tar", StartedAt: "2026-08-14T00:00:00Z",
	}); err != nil {
		t.Fatalf("seed backup history: %v", err)
	}
	// Left running, never finished: not eligible to restore from.

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/volumes/data/restore", `{"backup_id":"bkh_1"}`))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusConflict)
	}
}

func TestHandleTriggerVolumeRestore_Success(t *testing.T) {
	t.Parallel()
	runner := newFakeVolumeRestoreRunner()
	rt, db := newTestRouterWithVolumeRestoreRunner(t, runner)
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)
	target := seedBackupTargetForAPI(t, db)

	if err := db.StartBackupHistory(context.Background(), store.BackupHistory{
		ID: "bkh_1", ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "data",
		TargetID: target.ID, ObjectKey: "volumes/web/data/1.tar", StartedAt: "2026-08-14T00:00:00Z",
	}); err != nil {
		t.Fatalf("seed backup history: %v", err)
	}
	if err := db.FinishBackupHistory(context.Background(), "bkh_1", store.BackupStatusSucceeded, 10, "sum", "", "2026-08-14T00:01:00Z"); err != nil {
		t.Fatalf("finish backup history: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/volumes/data/restore", `{"backup_id":"bkh_1"}`))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusAccepted, rec.Body.String())
	}

	var got restoreHistoryResource
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !strings.HasPrefix(got.ID, "rsh_") {
		t.Errorf("ID = %q, want an rsh_-prefixed id", got.ID)
	}
	if got.ServiceName != "web" || got.VolumeName != "data" {
		t.Errorf("response = %+v, want service_name=web volume_name=data", got)
	}

	call := runner.awaitCall(t)
	if call.serviceName != "web" || call.volumeName != "data" || call.dockerVolumeName != "app-web-data" || call.backupHistoryID != "bkh_1" {
		t.Errorf("RunVolumeRestore call = %+v, want service=web volume=data dockerVolume=app-web-data backupID=bkh_1", call)
	}
}

func TestHandleTriggerVolumeRestore_ExcludedPathsNeedAcceptance(t *testing.T) {
	t.Parallel()
	runner := newFakeVolumeRestoreRunner()
	rt, db := newTestRouterWithVolumeRestoreRunner(t, runner)
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)
	seedVolumeBackup(t, db, "bkh_1", store.BackupStatusSucceeded)
	if err := db.SetBackupExcludes(context.Background(), "bkh_1", []string{"cache", "tmp"}); err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/apps/web/volumes/data/restore"

	for _, body := range []string{`{"backup_id":"bkh_1"}`, `{"backup_id":"bkh_1","accept_excluded":false}`} {
		rec := do(t, rt, cookie, http.MethodPost, path, body)
		var got volumeRestoreRefusal
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusConflict {
			t.Fatalf("%s = %d %s", body, rec.Code, rec.Body.String())
		}
		if got.Code != codeBackupExcludedPaths || strings.Join(got.ExcludedPaths, ",") != "cache,tmp" {
			t.Fatalf("refusal = %+v", got)
		}
	}
	if len(runner.calls) != 0 {
		t.Fatal("a refused restore reached the runner")
	}
	if rec := do(t, rt, cookie, http.MethodPost, path, `{"backup_id":"bkh_1","accept_excluded":true}`); rec.Code != http.StatusAccepted {
		t.Fatalf("accepted = %d %s", rec.Code, rec.Body.String())
	}
	runner.awaitCall(t)
}

// emptyVolumeNode reports that the volume does not exist yet.
type emptyVolumeNode struct{ compareNode }

func (emptyVolumeNode) VolumeExists(context.Context, string) (bool, error) { return false, nil }

func TestRehydrateRestoreVolume_ExcludedBackupNeverWipesData(t *testing.T) {
	t.Parallel()
	node := func(n docker.Runtime, err error) func(string) (docker.Runtime, error) {
		return func(string) (docker.Runtime, error) { return n, err }
	}
	for name, c := range map[string]struct {
		excludes []string
		node     func(string) (docker.Runtime, error)
		restored bool
	}{
		"full backup over data":      {node: node(compareNode{}, nil), restored: true},
		"excludes over data":         {excludes: []string{"cache"}, node: node(compareNode{}, nil)},
		"excludes, no volume yet":    {excludes: []string{"cache"}, node: node(emptyVolumeNode{}, nil), restored: true},
		"excludes, node offline":     {excludes: []string{"cache"}, node: node(nil, errors.New("offline"))},
		"excludes, nothing to check": {excludes: []string{"cache"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			runner := newFakeVolumeRestoreRunner()
			rt, db := newTestRouterWithVolumeRestoreRunner(t, runner)
			rt.execRuntime = c.node
			seedServiceWithVolume(t, db)
			seedVolumeBackup(t, db, "bkh_1", store.BackupStatusSucceeded)
			if err := db.SetBackupExcludes(context.Background(), "bkh_1", c.excludes); err != nil {
				t.Fatal(err)
			}
			_, err := rehydrateRestorer{rt}.RestoreVolume(context.Background(), rehydrate.Volume{App: "web", Name: "data"}, "bkh_1")
			if (err == nil) != c.restored || (len(runner.calls) == 1) != c.restored {
				t.Fatalf("err = %v, runner calls = %d, want restored %v", err, len(runner.calls), c.restored)
			}
		})
	}
}

func TestHandleListVolumeRestoreHistory_Success(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)
	target := seedBackupTargetForAPI(t, db)

	if err := db.StartBackupHistory(context.Background(), store.BackupHistory{
		ID: "bkh_1", ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "data",
		TargetID: target.ID, ObjectKey: "volumes/web/data/1.tar", StartedAt: "2026-08-14T00:00:00Z",
	}); err != nil {
		t.Fatalf("seed backup history: %v", err)
	}
	if err := db.StartRestoreHistory(context.Background(), store.RestoreHistory{
		ID: "rsh_1", ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "data",
		BackupHistoryID: "bkh_1", StartedAt: "2026-08-14T00:02:00Z",
	}); err != nil {
		t.Fatalf("seed restore history: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/volumes/data/restores", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var got []restoreHistoryResource
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(got) != 1 || got[0].ID != "rsh_1" {
		t.Fatalf("got = %+v, want exactly one row for rsh_1", got)
	}
}

func TestHandleGetVolumeRestoreVerification(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	seedServiceWithVolume(t, db)
	target := seedBackupTargetForAPI(t, db)
	if err := db.StartBackupHistory(ctx, store.BackupHistory{
		ID: "bkh_1", ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "data",
		TargetID: target.ID, ObjectKey: "volumes/web/data/1.tar", StartedAt: "2026-08-14T00:00:00Z",
	}); err != nil {
		t.Fatalf("seed backup history: %v", err)
	}
	if err := db.StartRestoreHistory(ctx, store.RestoreHistory{
		ID: "rsh_1", ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "data",
		BackupHistoryID: "bkh_1", StartedAt: "2026-08-14T00:02:00Z",
	}); err != nil {
		t.Fatalf("seed restore history: %v", err)
	}
	if err := db.SaveRestoreVerification(ctx, store.RestoreVerification{
		RestoreHistoryID: "rsh_1", Verdict: store.RestoreVerdictPass, Reason: "volume restored: 2 files, 8 bytes",
		ChecksumState: store.RestoreChecksumUnchecked, TableCount: -1, RowEstimate: -1, Kind: store.RestoreKindVolume,
		FileCount: 2, TotalBytes: 8, DurationMS: 30, CreatedAt: "2026-08-14T00:03:00Z",
	}); err != nil {
		t.Fatalf("seed verification: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/volumes/data/restores/rsh_1/verification", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got volumeRestoreVerificationResource
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Kind != store.RestoreKindVolume || got.FileCount != 2 || got.TotalBytes != 8 || got.NotInspected || got.Verdict != store.RestoreVerdictPass {
		t.Errorf("got = %+v", got)
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/volumes/other/restores/rsh_1/verification", ""))
	if rec.Code != http.StatusNotFound {
		t.Errorf("other volume status = %d, want 404", rec.Code)
	}

	// A token without the read ability is refused exactly as on the database route.
	plain := "deploy-only-volume-report-token"
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "dep", Name: "dep", TokenHash: hashToken(plain), Abilities: []string{AbilityDeploy}}); err != nil {
		t.Fatal(err)
	}
	refuse := func(path string) (int, string) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+plain)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		var body struct{ Error, Code string }
		_ = json.NewDecoder(rec.Body).Decode(&body)
		return rec.Code, body.Code + ": " + body.Error
	}
	volCode, volBody := refuse("/api/v1/apps/web/volumes/data/restores/rsh_1/verification")
	dbCode, dbBody := refuse("/api/v1/databases/pg1/restores/rsh_1/verification")
	if volCode != http.StatusForbidden || volCode != dbCode || volBody != dbBody {
		t.Errorf("volume refusal = %d %q, database refusal = %d %q", volCode, volBody, dbCode, dbBody)
	}
}
