package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

var errTestOutsideWindow = errors.New("target time is outside the recoverable window")

type fakeBaseBackupRunner struct {
	err   error
	calls chan baseBackupRunCall
}

type baseBackupRunCall struct {
	historyID, databaseName, containerName, targetID string
}

func newFakeBaseBackupRunner() *fakeBaseBackupRunner {
	return &fakeBaseBackupRunner{calls: make(chan baseBackupRunCall, 4)}
}

func (f *fakeBaseBackupRunner) RunBaseBackup(_ context.Context, historyID, databaseName, containerName, targetID string) error {
	f.calls <- baseBackupRunCall{historyID, databaseName, containerName, targetID}
	return f.err
}

func (f *fakeBaseBackupRunner) awaitCall(t *testing.T) baseBackupRunCall {
	t.Helper()
	select {
	case c := <-f.calls:
		return c
	case <-time.After(2 * time.Second):
		t.Fatal("RunBaseBackup was not called within the deadline")
		return baseBackupRunCall{}
	}
}

type fakePITRRestoreRunner struct {
	hasBaseBackup bool
	windowStart   time.Time
	windowEnd     time.Time
	windowErr     error
	validateErr   error
	runErr        error
	calls         chan pitrRestoreRunCall
}

type pitrRestoreRunCall struct {
	historyID, databaseName, containerName, dataVolumeName, baseBackupHistoryID string
	targetTime                                                                  time.Time
}

func newFakePITRRestoreRunner() *fakePITRRestoreRunner {
	return &fakePITRRestoreRunner{calls: make(chan pitrRestoreRunCall, 4)}
}

func (f *fakePITRRestoreRunner) WindowBounds(_ context.Context, _, _ string) (bool, time.Time, time.Time, error) {
	return f.hasBaseBackup, f.windowStart, f.windowEnd, f.windowErr
}

func (f *fakePITRRestoreRunner) ValidateTarget(context.Context, string, string, time.Time) error {
	return f.validateErr
}

func (f *fakePITRRestoreRunner) RunPITRRestore(_ context.Context, historyID, databaseName, containerName, dataVolumeName, baseBackupHistoryID string, targetTime time.Time) error {
	f.calls <- pitrRestoreRunCall{historyID, databaseName, containerName, dataVolumeName, baseBackupHistoryID, targetTime}
	return f.runErr
}

func (f *fakePITRRestoreRunner) awaitCall(t *testing.T) pitrRestoreRunCall {
	t.Helper()
	select {
	case c := <-f.calls:
		return c
	case <-time.After(2 * time.Second):
		t.Fatal("RunPITRRestore was not called within the deadline")
		return pitrRestoreRunCall{}
	}
}

func newTestRouterWithPITR(t *testing.T, baseBackup BaseBackupRunner, pitrRestore PITRRestoreRunner) (*Router, *store.DB) {
	t.Helper()
	db := openTestDB(t)
	logger := slog.New(slog.NewTextHandler(discardWriter{}, nil))
	opts := []Option{}
	if baseBackup != nil {
		opts = append(opts, WithBaseBackupRunner(baseBackup))
	}
	if pitrRestore != nil {
		opts = append(opts, WithPITRRestoreRunner(pitrRestore))
	}
	return NewRouter(logger, testBrand(), db, opts...), db
}

func seedPostgresDatabaseForAPI(t *testing.T, db *store.DB) {
	t.Helper()
	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("seed database: %v", err)
	}
}

func TestPITRRoutes_RequireAuth(t *testing.T) {
	rt, _ := newTestRouter(t)

	assertRoutesRequireAuth(t, rt, []routeCase{
		{http.MethodPost, "/api/v1/databases/main/pitr"},
		{http.MethodDelete, "/api/v1/databases/main/pitr"},
		{http.MethodGet, "/api/v1/databases/main/pitr"},
		{http.MethodPost, "/api/v1/databases/main/base-backups"},
		{http.MethodGet, "/api/v1/databases/main/base-backups"},
		{http.MethodPost, "/api/v1/databases/main/pitr-restore"},
		{http.MethodGet, "/api/v1/databases/main/pitr-restores"},
	})
}

func TestHandleEnablePITR_RejectsNonPostgres(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedRedisDatabaseForTest(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/pitr", ``))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestHandleEnablePITR_DatabaseNotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/missing/pitr", ``))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleEnableThenDisablePITR_Success(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedPostgresDatabaseForAPI(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/pitr", ``))
	if rec.Code != http.StatusOK {
		t.Fatalf("enable status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	got, err := db.GetDesiredDatabase(context.Background(), "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if !got.PITREnabled || got.PITREnabledAt == "" {
		t.Fatalf("after enable: PITREnabled=%v PITREnabledAt=%q, want true and non-empty", got.PITREnabled, got.PITREnabledAt)
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/databases/main/pitr", ``))
	if rec.Code != http.StatusOK {
		t.Fatalf("disable status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	got, err = db.GetDesiredDatabase(context.Background(), "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.PITREnabled {
		t.Fatal("after disable: PITREnabled = true, want false")
	}
}

func TestHandleGetPITRStatus_NotEnabled(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedPostgresDatabaseForAPI(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/databases/main/pitr", ``))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var got pitrStatusResource
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Enabled {
		t.Error("Enabled = true, want false")
	}
}

func TestHandleGetPITRStatus_EnabledWithWindow(t *testing.T) {
	runner := newFakePITRRestoreRunner()
	start := time.Date(2026, 8, 14, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 8, 14, 6, 0, 0, 0, time.UTC)
	runner.hasBaseBackup = true
	runner.windowStart = start
	runner.windowEnd = end

	rt, db := newTestRouterWithPITR(t, nil, runner)
	cookie := loginTestSession(t, rt, db)
	seedPostgresDatabaseForAPI(t, db)
	if err := db.SetDatabasePITR(context.Background(), "main", true, "2026-08-14T00:00:00Z"); err != nil {
		t.Fatalf("SetDatabasePITR() error = %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/databases/main/pitr", ``))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var got pitrStatusResource
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !got.Enabled || !got.HasBaseBackup {
		t.Fatalf("got = %+v, want Enabled and HasBaseBackup true", got)
	}
	if got.WindowStart != start.Format(time.RFC3339) || got.WindowEnd != end.Format(time.RFC3339) {
		t.Errorf("window = [%s, %s], want [%s, %s]", got.WindowStart, got.WindowEnd, start.Format(time.RFC3339), end.Format(time.RFC3339))
	}
}

func TestHandleTriggerBaseBackup_RequiresPITREnabled(t *testing.T) {
	runner := newFakeBaseBackupRunner()
	rt, db := newTestRouterWithPITR(t, runner, nil)
	cookie := loginTestSession(t, rt, db)
	seedPostgresDatabaseForAPI(t, db)
	seedBackupTargetForAPI(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/base-backups", `{"target_id":"bkt_test1"}`))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusConflict, rec.Body.String())
	}
}

func TestHandleTriggerBaseBackup_Success(t *testing.T) {
	runner := newFakeBaseBackupRunner()
	rt, db := newTestRouterWithPITR(t, runner, nil)
	cookie := loginTestSession(t, rt, db)
	seedPostgresDatabaseForAPI(t, db)
	seedBackupTargetForAPI(t, db)
	if err := db.SetDatabasePITR(context.Background(), "main", true, "2026-08-14T00:00:00Z"); err != nil {
		t.Fatalf("SetDatabasePITR() error = %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/base-backups", `{"target_id":"bkt_test1"}`))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusAccepted, rec.Body.String())
	}

	call := runner.awaitCall(t)
	if call.databaseName != "main" || call.containerName != "db-main" || call.targetID != "bkt_test1" {
		t.Errorf("call = %+v, want database=main container=db-main target=bkt_test1", call)
	}
}

func TestHandleListBaseBackupHistory_DatabaseNotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/databases/missing/base-backups", ``))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleTriggerPITRRestore_NotEnabled(t *testing.T) {
	runner := newFakePITRRestoreRunner()
	rt, db := newTestRouterWithPITR(t, nil, runner)
	cookie := loginTestSession(t, rt, db)
	seedPostgresDatabaseForAPI(t, db)

	body := `{"base_backup_id":"bbh_1","target_time":"2026-08-14T03:00:00Z"}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/pitr-restore", body))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusConflict, rec.Body.String())
	}
}

func TestHandleTriggerPITRRestore_InvalidTimestamp(t *testing.T) {
	runner := newFakePITRRestoreRunner()
	rt, db := newTestRouterWithPITR(t, nil, runner)
	cookie := loginTestSession(t, rt, db)
	seedPostgresDatabaseForAPI(t, db)
	if err := db.SetDatabasePITR(context.Background(), "main", true, "2026-08-14T00:00:00Z"); err != nil {
		t.Fatalf("SetDatabasePITR() error = %v", err)
	}
	seedBaseBackup(t, db, "bkt_x", "main", "bbh_1", "2026-08-14T00:00:00Z")

	body := `{"base_backup_id":"bbh_1","target_time":"not-a-timestamp"}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/pitr-restore", body))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestHandleTriggerPITRRestore_OutsideWindow_Rejected(t *testing.T) {
	runner := newFakePITRRestoreRunner()
	runner.validateErr = errTestOutsideWindow
	rt, db := newTestRouterWithPITR(t, nil, runner)
	cookie := loginTestSession(t, rt, db)
	seedPostgresDatabaseForAPI(t, db)
	if err := db.SetDatabasePITR(context.Background(), "main", true, "2026-08-14T00:00:00Z"); err != nil {
		t.Fatalf("SetDatabasePITR() error = %v", err)
	}
	seedBaseBackup(t, db, "bkt_x", "main", "bbh_1", "2026-08-14T00:00:00Z")

	body := `{"base_backup_id":"bbh_1","target_time":"2026-08-14T03:00:00Z"}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/pitr-restore", body))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusConflict, rec.Body.String())
	}
	select {
	case <-runner.calls:
		t.Fatal("RunPITRRestore must never be called when ValidateTarget rejects the request")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestHandleTriggerPITRRestore_Success(t *testing.T) {
	runner := newFakePITRRestoreRunner()
	rt, db := newTestRouterWithPITR(t, nil, runner)
	cookie := loginTestSession(t, rt, db)
	seedPostgresDatabaseForAPI(t, db)
	if err := db.SetDatabasePITR(context.Background(), "main", true, "2026-08-14T00:00:00Z"); err != nil {
		t.Fatalf("SetDatabasePITR() error = %v", err)
	}
	seedBaseBackup(t, db, "bkt_x", "main", "bbh_1", "2026-08-14T00:00:00Z")

	target := time.Date(2026, 8, 14, 3, 0, 0, 0, time.UTC)
	body := `{"base_backup_id":"bbh_1","target_time":"` + target.Format(time.RFC3339) + `"}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/pitr-restore", body))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusAccepted, rec.Body.String())
	}

	var got pitrRestoreHistoryResource
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Status != store.BackupStatusRunning || got.BaseBackupHistoryID != "bbh_1" {
		t.Errorf("got = %+v, want status=running base_backup_id=bbh_1", got)
	}

	call := runner.awaitCall(t)
	if call.databaseName != "main" || call.containerName != "db-main" || call.dataVolumeName != "db-main-data" {
		t.Errorf("call = %+v, want database=main container=db-main volume=db-main-data", call)
	}
	if !call.targetTime.Equal(target) {
		t.Errorf("call.targetTime = %v, want %v", call.targetTime, target)
	}
}

func TestHandleListPITRRestoreHistory_DatabaseNotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/databases/missing/pitr-restores", ``))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleEnablePITR_BaseBackupSchedule(t *testing.T) {
	rt, db := newTestRouterWithPITR(t, nil, nil)
	cookie := loginTestSession(t, rt, db)
	seedPostgresDatabaseForAPI(t, db)
	seedBackupTargetForAPI(t, db)

	do := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/pitr", body))
		return rec
	}

	if rec := do(`{"base_backup_schedule":"not cron","base_backup_target_id":"bkt_test1"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad cron status = %d, want 400, body = %s", rec.Code, rec.Body.String())
	}
	if rec := do(`{"base_backup_schedule":"0 4 * * 0","base_backup_target_id":"bkt_test1"}`); rec.Code != http.StatusOK {
		t.Fatalf("set status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got, err := db.GetDesiredDatabase(context.Background(), "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if !got.PITREnabled || got.BaseBackupSchedule != "0 4 * * 0" || got.BaseBackupTargetID != "bkt_test1" {
		t.Fatalf("stored = %+v, want PITR on with the schedule", got)
	}
	enabledAt := got.PITREnabledAt

	if rec := do(`{"base_backup_schedule":""}`); rec.Code != http.StatusOK {
		t.Fatalf("clear status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got, _ = db.GetDesiredDatabase(context.Background(), "main")
	if got.BaseBackupSchedule != "" || got.BaseBackupTargetID != "" || got.PITREnabledAt != enabledAt {
		t.Fatalf("after clear = %+v, want schedule empty and enabled_at unchanged", got)
	}
}

func TestHandleTriggerPITRRestore_RemoteNode_Refused(t *testing.T) {
	runner := newFakePITRRestoreRunner()
	rt, db := newTestRouterWithPITR(t, nil, runner)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("seed database: %v", err)
	}
	if err := db.UpdateDatabaseNode(context.Background(), "main", "node_far"); err != nil {
		t.Fatalf("UpdateDatabaseNode() error = %v", err)
	}
	if err := db.SetDatabasePITR(context.Background(), "main", true, "2026-08-14T00:00:00Z"); err != nil {
		t.Fatalf("SetDatabasePITR() error = %v", err)
	}
	seedBaseBackup(t, db, "bkt_x", "main", "bbh_1", "2026-08-14T00:00:00Z")

	body := `{"base_backup_id":"bbh_1","target_time":"2026-08-14T03:00:00Z"}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/pitr-restore", body))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusConflict, rec.Body.String())
	}
	if len(runner.calls) != 0 {
		t.Fatal("RunPITRRestore called for a remote database")
	}
}

func TestHandleEnablePITR_AgentTarget(t *testing.T) {
	cases := []struct {
		name, dump, base, body string
		code                   int
		enabled                bool
	}{
		{"agent dump target", "node", "", "", http.StatusBadRequest, false},
		{"agent stored base target", "s3", "node", "", http.StatusBadRequest, false},
		{"agent requested base target", "s3", "", `{"base_backup_schedule":"0 3 * * *","base_backup_target_id":"node"}`, http.StatusBadRequest, false},
		{"new schedule falls back to an agent dump target", "node", "s3", `{"base_backup_schedule":"0 3 * * *"}`, http.StatusBadRequest, false},
		{"unused requested target does not hide the stored one", "s3", "node", `{"base_backup_target_id":"s3"}`, http.StatusBadRequest, false},
		{"s3 base target with agent dumps", "node", "s3", "", http.StatusOK, true},
		{"clear with an agent target", "node", "node", `{"base_backup_schedule":""}`, http.StatusOK, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			cookie := loginTestSession(t, rt, db)
			seedPostgresDatabaseForAPI(t, db)
			ctx := context.Background()
			for id, endpoint := range map[string]string{"node": store.AgentEndpointScheme + "n1", "s3": "https://s3.example.com"} {
				if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: id, Name: id, Provider: store.BackupProviderCustom, Endpoint: endpoint, Bucket: "b"}); err != nil {
					t.Fatalf("SaveBackupTarget() error = %v", err)
				}
			}
			if err := db.SetDatabaseBackupSchedule(ctx, "main", tc.dump, "0 1 * * *", 1, 0); err != nil {
				t.Fatalf("SetDatabaseBackupSchedule() error = %v", err)
			}
			if tc.base != "" {
				if err := db.SetDatabaseBaseBackupSchedule(ctx, "main", "0 2 * * *", tc.base); err != nil {
					t.Fatalf("SetDatabaseBaseBackupSchedule() error = %v", err)
				}
			}

			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/pitr", tc.body))
			if rec.Code != tc.code {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tc.code, rec.Body.String())
			}
			got, err := db.GetDesiredDatabase(ctx, "main")
			if err != nil {
				t.Fatalf("GetDesiredDatabase() error = %v", err)
			}
			if got.PITREnabled != tc.enabled {
				t.Errorf("PITREnabled = %v, want %v", got.PITREnabled, tc.enabled)
			}
		})
	}
}

func TestHandleEnablePITR_ClearChecksDumpTargetWhenEnabled(t *testing.T) {
	cases := []struct {
		name, endpoint string
		code           int
		base           string
	}{
		{"agent dump target", store.AgentEndpointScheme + "n1", http.StatusBadRequest, "s3"},
		{"azure dump target", store.AzureEndpointScheme + "https://a.blob.core.windows.net", http.StatusBadRequest, "s3"},
		{"s3 dump target", "https://s3.example.com", http.StatusOK, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			cookie := loginTestSession(t, rt, db)
			seedPostgresDatabaseForAPI(t, db)
			ctx := context.Background()
			for id, endpoint := range map[string]string{"dump": tc.endpoint, "s3": "https://s3.example.com"} {
				if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: id, Name: id, Provider: store.BackupProviderCustom, Endpoint: endpoint, Bucket: "b"}); err != nil {
					t.Fatalf("SaveBackupTarget() error = %v", err)
				}
			}
			if err := db.SetDatabaseBackupSchedule(ctx, "main", "dump", "0 1 * * *", 1, 0); err != nil {
				t.Fatalf("SetDatabaseBackupSchedule() error = %v", err)
			}
			if err := db.SetDatabaseBaseBackupSchedule(ctx, "main", "0 2 * * *", "s3"); err != nil {
				t.Fatalf("SetDatabaseBaseBackupSchedule() error = %v", err)
			}
			if err := db.SetDatabasePITR(ctx, "main", true, "2026-01-01T00:00:00Z"); err != nil {
				t.Fatalf("SetDatabasePITR() error = %v", err)
			}

			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/pitr", `{"base_backup_schedule":""}`))
			if rec.Code != tc.code {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tc.code, rec.Body.String())
			}
			got, err := db.GetDesiredDatabase(ctx, "main")
			if err != nil {
				t.Fatalf("GetDesiredDatabase() error = %v", err)
			}
			if got.BaseBackupTargetID != tc.base {
				t.Errorf("BaseBackupTargetID = %q, want %q", got.BaseBackupTargetID, tc.base)
			}
		})
	}
}

func TestHandleTriggerPITRRestore_BaseBackupNotOfThisDatabase_NotFound(t *testing.T) {
	for _, tc := range []struct{ name, engine, restoreAs, backup string }{
		{"postgres in place", store.EnginePostgres, "", "base_other"},
		{"postgres new database", store.EnginePostgres, "copy", "base_other"},
		{"mysql new database", store.EngineMySQL, "copy", "base_other"},
		{"postgres unknown id", store.EnginePostgres, "", "base_missing"},
		{"mysql unknown id", store.EngineMySQL, "copy", "base_missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			pg, my := newFakePITRRestoreRunner(), newFakeMySQLPITRRunner()
			db := openTestDB(t)
			rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithPITRRestoreRunner(pg), WithMySQLPITRRestoreRunner(my))
			cookie := loginTestSession(t, rt, db)
			seedPITRDatabase(t, db, tc.engine, true)
			if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "other", Engine: tc.engine, Version: "8.4"}); err != nil {
				t.Fatal(err)
			}
			seedBaseBackup(t, db, "bkt_x", "other", "base_other", "2026-08-14T00:00:00Z")

			body := fmt.Sprintf(`{"base_backup_id":%q,"target_time":"2026-08-14T03:00:00Z","restore_as":%q}`, tc.backup, tc.restoreAs)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/pitr-restore", body))
			if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "backup not found") {
				t.Fatalf("status = %d, body = %s, want 404 backup not found", rec.Code, rec.Body.String())
			}
			if len(pg.calls)+len(my.calls) != 0 {
				t.Error("a restore was started for a backup this database does not have")
			}
			if _, err := db.GetDesiredDatabase(ctx, "copy"); err == nil {
				t.Error("a new database was created despite the refusal")
			}
		})
	}
}

func TestHandleEnablePITR_RemoteNode_Refused(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedPostgresDatabaseForAPI(t, db)
	ctx := context.Background()
	if err := db.UpdateDatabaseNode(ctx, "main", "node_far"); err != nil {
		t.Fatalf("UpdateDatabaseNode() error = %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/pitr", ""))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusConflict, rec.Body.String())
	}
	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.PITREnabled {
		t.Error("PITREnabled = true, want unchanged")
	}
}
