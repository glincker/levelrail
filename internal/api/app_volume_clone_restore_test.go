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
	"github.com/glincker/levelrail/internal/store"
)

// Hand-written fake for VolumeCloneRestoreRunner, mirroring the database kind's fake.
type fakeVolumeCloneRestoreRunner struct {
	err   error
	calls chan volumeCloneRestoreRunCall
}

type volumeCloneRestoreRunCall struct {
	historyID, sourceServiceName, sourceVolumeName, newVolumeName, backupHistoryID string
}

func newFakeVolumeCloneRestoreRunner() *fakeVolumeCloneRestoreRunner {
	return &fakeVolumeCloneRestoreRunner{calls: make(chan volumeCloneRestoreRunCall, 4)}
}

func (f *fakeVolumeCloneRestoreRunner) RunVolumeCloneRestore(_ context.Context, historyID, sourceServiceName, sourceVolumeName, newVolumeName, backupHistoryID string) error {
	f.calls <- volumeCloneRestoreRunCall{historyID, sourceServiceName, sourceVolumeName, newVolumeName, backupHistoryID}
	return f.err
}

func (f *fakeVolumeCloneRestoreRunner) awaitCall(t *testing.T) volumeCloneRestoreRunCall {
	t.Helper()
	select {
	case c := <-f.calls:
		return c
	case <-time.After(2 * time.Second):
		t.Fatal("RunVolumeCloneRestore was not called within the deadline")
		return volumeCloneRestoreRunCall{}
	}
}

func newTestRouterWithVolumeCloneRestoreRunner(t *testing.T, runner VolumeCloneRestoreRunner) (*Router, *store.DB) {
	t.Helper()
	db := openTestDB(t)
	logger := slog.New(slog.NewTextHandler(discardWriter{}, nil))
	return NewRouter(logger, testBrand(), db, WithVolumeCloneRestoreRunner(runner)), db
}

// Seeds a succeeded backup of web's volume, since every test here uses the fixed service name.
func seedSucceededVolumeBackupForCloneRestore(t *testing.T, db *store.DB, volumeName string) store.BackupHistory {
	t.Helper()
	const serviceName = "web"
	target := seedBackupTargetForAPI(t, db)
	h := store.BackupHistory{
		ID: "bkh_1", ResourceKind: store.BackupResourceKindVolume, ServiceName: serviceName, VolumeName: volumeName,
		TargetID: target.ID, ObjectKey: "volumes/" + serviceName + "/" + volumeName + "/1.tar", StartedAt: "2026-08-14T00:00:00Z",
	}
	if err := db.StartBackupHistory(context.Background(), h); err != nil {
		t.Fatalf("StartBackupHistory() error = %v", err)
	}
	if err := db.FinishBackupHistory(context.Background(), h.ID, store.BackupStatusSucceeded, 10, "sum", "", "2026-08-14T00:01:00Z"); err != nil {
		t.Fatalf("FinishBackupHistory() error = %v", err)
	}
	return h
}

func TestVolumeCloneRestoreRoutes_RequireAuth(t *testing.T) {
	t.Parallel()
	rt, _ := newTestRouter(t)

	assertRoutesRequireAuth(t, rt, []routeCase{
		{http.MethodPost, "/api/v1/apps/web/volumes/data/restore-as-new"},
		{http.MethodGet, "/api/v1/apps/web/volumes/data/clone-restores"},
	})
}

func TestHandleVolumeCloneRestore_NoRunnerConfigured(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t) // no WithVolumeCloneRestoreRunner
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/volumes/data/restore-as-new", `{"backup_id":"bkh_1"}`))
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotImplemented)
	}
}

func TestHandleVolumeCloneRestore_ServiceNotFound(t *testing.T) {
	t.Parallel()
	runner := newFakeVolumeCloneRestoreRunner()
	rt, db := newTestRouterWithVolumeCloneRestoreRunner(t, runner)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/missing/volumes/data/restore-as-new", `{"backup_id":"bkh_1"}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleVolumeCloneRestore_MissingBackupID(t *testing.T) {
	t.Parallel()
	runner := newFakeVolumeCloneRestoreRunner()
	rt, db := newTestRouterWithVolumeCloneRestoreRunner(t, runner)
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/volumes/data/restore-as-new", `{}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestHandleVolumeCloneRestore_BackupNotFound(t *testing.T) {
	t.Parallel()
	runner := newFakeVolumeCloneRestoreRunner()
	rt, db := newTestRouterWithVolumeCloneRestoreRunner(t, runner)
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/volumes/data/restore-as-new", `{"backup_id":"bkh_missing"}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleVolumeCloneRestore_BackupFromDifferentVolume(t *testing.T) {
	t.Parallel()
	runner := newFakeVolumeCloneRestoreRunner()
	rt, db := newTestRouterWithVolumeCloneRestoreRunner(t, runner)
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
	seedSucceededVolumeBackupForCloneRestore(t, db, "cache")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/volumes/data/restore-as-new", `{"backup_id":"bkh_1"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d (backup belongs to a different volume), body = %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestHandleVolumeCloneRestore_BackupNotSucceeded(t *testing.T) {
	t.Parallel()
	runner := newFakeVolumeCloneRestoreRunner()
	rt, db := newTestRouterWithVolumeCloneRestoreRunner(t, runner)
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)
	target := seedBackupTargetForAPI(t, db)
	if err := db.StartBackupHistory(context.Background(), store.BackupHistory{
		ID: "bkh_1", ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "data",
		TargetID: target.ID, ObjectKey: "volumes/web/data/1.tar", StartedAt: "2026-08-14T00:00:00Z",
	}); err != nil {
		t.Fatalf("seed backup history: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/volumes/data/restore-as-new", `{"backup_id":"bkh_1"}`))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusConflict, rec.Body.String())
	}
}

// Covers the server-minted default name; the source volume is never written to.
func TestHandleVolumeCloneRestore_Success_DefaultsNewVolumeName(t *testing.T) {
	t.Parallel()
	runner := newFakeVolumeCloneRestoreRunner()
	rt, db := newTestRouterWithVolumeCloneRestoreRunner(t, runner)
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)
	seedSucceededVolumeBackupForCloneRestore(t, db, "data")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/volumes/data/restore-as-new", `{"backup_id":"bkh_1"}`))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusAccepted, rec.Body.String())
	}

	var got volumeCloneRestoreResource
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !strings.HasPrefix(got.ID, "vcr_") {
		t.Errorf("ID = %q, want a vcr_-prefixed id", got.ID)
	}
	if got.Status != store.BackupStatusRunning {
		t.Errorf("Status = %q, want %q", got.Status, store.BackupStatusRunning)
	}
	if got.SourceServiceName != "web" || got.SourceVolumeName != "data" || got.BackupHistoryID != "bkh_1" {
		t.Errorf("response = %+v, want source_service_name=web source_volume_name=data backup_history_id=bkh_1", got)
	}
	if !strings.HasPrefix(got.NewVolumeName, "clone-web-data-") {
		t.Errorf("NewVolumeName = %q, want a generated clone-web-data-* name", got.NewVolumeName)
	}

	call := runner.awaitCall(t)
	if call.historyID != got.ID {
		t.Errorf("RunVolumeCloneRestore historyID = %q, want it to match the response id %q", call.historyID, got.ID)
	}
	if call.sourceServiceName != "web" || call.sourceVolumeName != "data" {
		t.Errorf("RunVolumeCloneRestore source = %q/%q, want web/data", call.sourceServiceName, call.sourceVolumeName)
	}
	if call.newVolumeName != got.NewVolumeName {
		t.Errorf("RunVolumeCloneRestore newVolumeName = %q, want %q", call.newVolumeName, got.NewVolumeName)
	}
	if call.backupHistoryID != "bkh_1" {
		t.Errorf("RunVolumeCloneRestore backupHistoryID = %q, want bkh_1", call.backupHistoryID)
	}
}

// TestHandleVolumeCloneRestore_Success_ExplicitNewVolumeName proves an
// operator-supplied new_volume_name with the app's prefix is used unmodified.
func TestHandleVolumeCloneRestore_Success_ExplicitNewVolumeName(t *testing.T) {
	t.Parallel()
	runner := newFakeVolumeCloneRestoreRunner()
	rt, db := newCloneRestoreRouterWithNode(t, runner, &fakeBackupProtection{known: true}, nil)
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)
	seedSucceededVolumeBackupForCloneRestore(t, db, "data")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/volumes/data/restore-as-new", `{"backup_id":"bkh_1","new_volume_name":"app-web-inspect"}`))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusAccepted, rec.Body.String())
	}

	var got volumeCloneRestoreResource
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.NewVolumeName != "app-web-inspect" {
		t.Errorf("NewVolumeName = %q, want the operator-supplied value", got.NewVolumeName)
	}

	call := runner.awaitCall(t)
	if call.newVolumeName != "app-web-inspect" {
		t.Errorf("RunVolumeCloneRestore newVolumeName = %q, want app-web-inspect", call.newVolumeName)
	}
}

func newCloneRestoreRouterWithNode(t *testing.T, runner VolumeCloneRestoreRunner, p *fakeBackupProtection, nodeErr error) (*Router, *store.DB) {
	t.Helper()
	db := openTestDB(t)
	resolver := func(string) (docker.Runtime, error) { return bareRuntime{}, nodeErr }
	return NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db,
		WithVolumeCloneRestoreRunner(runner), WithBackupProtection(p, db), WithExecRuntime(resolver)), db
}

func TestHandleVolumeCloneRestore_RefusesUnusableNewVolumeName(t *testing.T) {
	t.Parallel()
	free := fakeBackupProtection{known: true}
	for name, tc := range map[string]struct {
		volume  string
		node    fakeBackupProtection
		nodeErr error
		want    int
	}{
		"database volume":            {"db-main-data", free, nil, http.StatusBadRequest},
		"another app's prefix":       {"app-api-data", free, nil, http.StatusBadRequest},
		"illegal characters":         {"app-web-a/b", free, nil, http.StatusBadRequest},
		"already on the node":        {"app-web-old", fakeBackupProtection{exists: true, known: true}, nil, http.StatusConflict},
		"declared by a longer name":  {"app-web-admin-data", free, nil, http.StatusConflict},
		"node cannot check the name": {"app-web-new", fakeBackupProtection{}, nil, http.StatusConflict},
		"node is not reachable":      {"app-web-new", free, errors.New("offline"), http.StatusBadGateway},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			runner := newFakeVolumeCloneRestoreRunner()
			rt, db := newCloneRestoreRouterWithNode(t, runner, &tc.node, tc.nodeErr)
			cookie := loginTestSession(t, rt, db)
			seedServiceWithVolume(t, db)
			if err := db.SaveDesiredService(context.Background(), store.DesiredService{
				Name: "web-admin", Image: "levelrail/thesvg:abc1234",
				Volumes: []store.ServiceVolume{{Name: "app-web-admin-data", ContainerPath: "/data"}},
			}); err != nil {
				t.Fatal(err)
			}
			seedSucceededVolumeBackupForCloneRestore(t, db, "data")
			rec := do(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/volumes/data/restore-as-new", `{"backup_id":"bkh_1","new_volume_name":"`+tc.volume+`"}`)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tc.want, rec.Body.String())
			}
			if len(runner.calls) != 0 {
				t.Error("a refused restore reached the runner")
			}
		})
	}
}

func TestHandleListVolumeCloneRestores_ServiceNotFound(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/missing/volumes/data/clone-restores", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleListVolumeCloneRestores_NoRunnerConfigured_StillWorks(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t) // no WithVolumeCloneRestoreRunner
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)
	backup := seedSucceededVolumeBackupForCloneRestore(t, db, "data")
	if err := db.StartVolumeCloneRestore(context.Background(), store.VolumeCloneRestore{
		ID: "vcr_1", SourceServiceName: "web", SourceVolumeName: "data", NewVolumeName: "clone-web-data-abc123",
		BackupHistoryID: backup.ID, StartedAt: "2026-08-14T02:00:00Z",
	}); err != nil {
		t.Fatalf("seed volume clone restore: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/volumes/data/clone-restores", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got []volumeCloneRestoreResource
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(got) != 1 || got[0].ID != "vcr_1" {
		t.Fatalf("history = %+v, want exactly the seeded row", got)
	}
}
