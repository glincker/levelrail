package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func previewWorkerProcs(replicas int) map[string]spec.Process {
	return map[string]spec.Process{"jobs": {Command: []string{"work"}, Replicas: &replicas}}
}

func seedPreviewWorkers(t *testing.T, db *store.DB, name string, procs map[string]spec.Process) {
	t.Helper()
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: name, Image: "img", Port: 80, ProcessUpdate: &procs}); err != nil {
		t.Fatal(err)
	}
}

func previewWorkerReplicas(t *testing.T, db *store.DB, name string) int {
	t.Helper()
	procs, err := db.GetServiceProcesses(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	if procs["jobs"].Replicas == nil {
		return -1
	}
	return *procs["jobs"].Replicas
}

func TestPreviewPolicy_RunWorkersNeedsOwnDatabase(t *testing.T) {
	rt, db, _, _ := setUpPreviewApp(t)
	cookie := loginTestSession(t, rt, db)
	put := func(body string, want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/preview-policy", body))
		if rec.Code != want {
			t.Fatalf("put %s = %d %s, want %d", body, rec.Code, rec.Body.String(), want)
		}
	}
	put(`{"run_workers":true}`, http.StatusBadRequest)
	put(`{"run_workers":true,"database_strategy":"shared"}`, http.StatusBadRequest)
	put(`{"run_workers":true,"database_strategy":"seed"}`, http.StatusBadRequest)
	put(`{"run_workers":true,"database_strategy":"fresh"}`, http.StatusOK)
	put(`{"database_strategy":"shared"}`, http.StatusBadRequest)
	put(`{"database_strategy":"seed"}`, http.StatusBadRequest)

	if err := db.SavePreviewEnvironment(context.Background(), store.PreviewEnvironment{ID: "pv1", AppName: "web", PRNumber: 42, PreviewAppID: "web-pr-42", Status: store.PreviewStatusActive}); err != nil {
		t.Fatal(err)
	}
	seedPreviewWorkers(t, db, "web-pr-42", previewWorkerProcs(1))
	put(`{"run_workers":false}`, http.StatusOK)
	if got := previewWorkerReplicas(t, db, "web-pr-42"); got != 0 {
		t.Fatalf("replicas after switching off = %d, want 0", got)
	}
}

func TestPreviewWorkerSpec(t *testing.T) {
	rt, db, _, _ := setUpPreviewApp(t)
	procs := previewWorkerProcs(3)
	procs[spec.ProcessRelease] = spec.Process{Command: []string{"migrate"}}
	seedPreviewWorkers(t, db, "web", procs)
	on := store.PreviewAppSettings{RunWorkers: true, DatabaseStrategy: store.PreviewDatabaseStrategyFresh, AllowForkSecrets: true}
	tests := []struct {
		name string
		gs   store.GitSource
		vars previewEnvVars
		want []string
	}{
		{"on", store.GitSource{}, previewEnvVars{Policy: on}, []string{"jobs"}},
		{"off", store.GitSource{}, previewEnvVars{Policy: store.PreviewAppSettings{DatabaseStrategy: store.PreviewDatabaseStrategyFresh}}, nil},
		{"fork", store.GitSource{}, previewEnvVars{Policy: on, Fork: true}, nil},
		{"shared database", store.GitSource{}, previewEnvVars{Policy: store.PreviewAppSettings{RunWorkers: true, DatabaseStrategy: store.PreviewDatabaseStrategyShared}}, nil},
		{"seeded database", store.GitSource{}, previewEnvVars{Policy: store.PreviewAppSettings{RunWorkers: true, DatabaseStrategy: store.PreviewDatabaseStrategySeed}}, nil},
		{"compose", store.GitSource{ComposePath: "compose.yml"}, previewEnvVars{Policy: on}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := rt.previewWorkerSpec(context.Background(), "web", tt.gs, tt.vars)
			if err != nil {
				t.Fatal(err)
			}
			if names := spec.WorkerNames(got); got == nil || !slices.Equal(names, tt.want) || len(got) != len(tt.want) {
				t.Fatalf("processes = %+v, want workers %v only", got, tt.want)
			}
		})
	}
}

func TestStartPreviewWorkers(t *testing.T) {
	tests := []struct {
		name     string
		attached string
		parent   int
		fork     bool
		strategy string
		// restored is when a backup was restored into the preview database, status its tracking row.
		restored string
		status   string
		want     int
	}{
		{name: "own database", attached: "web-pr-42-db-preview", parent: 3, want: 1},
		{name: "no database", parent: 3, want: 0},
		{name: "production database", attached: "main", parent: 3, want: 0},
		{name: "worker stopped on the app", attached: "web-pr-42-db-preview", parent: 0, want: 0},
		{name: "fork", attached: "web-pr-42-db-preview", parent: 3, fork: true, want: 0},
		{name: "seed strategy", attached: "web-pr-42-db-preview", parent: 3, strategy: store.PreviewDatabaseStrategySeed, want: 0},
		{name: "half restored seed, then switched to fresh", attached: "web-pr-42-db-preview", parent: 3, restored: "2026-08-14T01:00:00Z", want: 0},
		{name: "failed seed, then switched to fresh", attached: "web-pr-42-db-preview", parent: 3, status: store.PreviewEphemeralDatabaseStatusSeedFailed, want: 0},
		{name: "restore into an earlier database of this name", attached: "web-pr-42-db-preview", parent: 3, restored: "2026-08-13T01:00:00Z", want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, db, _, _ := setUpPreviewApp(t)
			ctx := context.Background()
			policy := store.DefaultPreviewAppSettings("web")
			policy.RunWorkers, policy.DatabaseStrategy = true, cmp.Or(tt.strategy, store.PreviewDatabaseStrategyFresh)
			if err := db.SavePreviewAppSettings(ctx, policy); err != nil {
				t.Fatal(err)
			}
			seedPreviewWorkers(t, db, "web", previewWorkerProcs(tt.parent))
			seedPreviewWorkers(t, db, "web-pr-42", previewWorkerProcs(0))
			preview := store.PreviewEnvironment{ID: "pv1", AppName: "web", PRNumber: 42, PreviewAppID: "web-pr-42", Status: store.PreviewStatusDeploying}
			if err := db.SavePreviewEnvironment(ctx, preview); err != nil {
				t.Fatal(err)
			}
			if err := db.SavePreviewEphemeralDatabase(ctx, store.PreviewEphemeralDatabase{ID: "pdb1", PreviewEnvironmentID: "pv1", DatabaseName: "web-pr-42-db-preview",
				SourceKey: previewDatabaseSourceKey, Engine: "postgres", Version: "16", CreatedAt: "2026-08-14T00:30:00.5Z",
				Status: cmp.Or(tt.status, store.PreviewEphemeralDatabaseStatusProvisioned)}); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"main", "web-pr-42-db-preview"} {
				if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: "postgres", Version: "16"}); err != nil {
					t.Fatal(err)
				}
			}
			if tt.restored != "" {
				backup := seedSucceededBackupForCloneRestore(t, db, "main")
				if err := db.StartCloneRestore(ctx, store.CloneRestore{ID: "clr_1", SourceDatabaseName: "main", NewDatabaseName: "web-pr-42-db-preview",
					BackupHistoryID: backup.ID, StartedAt: tt.restored}); err != nil {
					t.Fatal(err)
				}
			}
			attach := func(app, name string) {
				if err := db.UpdateServiceDatabaseAttachment(ctx, app, &store.DatabaseAttachment{DatabaseName: name, EnvVar: "DATABASE_URL", Field: "url"}); err != nil {
					t.Fatal(err)
				}
			}
			attach("web", "main")
			if tt.attached != "" {
				attach("web-pr-42", tt.attached)
			}
			rt.startPreviewWorkers(ctx, &preview, "web", "web-pr-42", store.GitSource{Branch: "main"}, previewEnvVars{PRNumber: 42, Fork: tt.fork, Policy: policy})
			if got := previewWorkerReplicas(t, db, "web-pr-42"); got != tt.want {
				t.Fatalf("replicas = %d, want %d", got, tt.want)
			}
		})
	}
}

// slowPolicyStore widens the window between a policy read and its save, and can refuse the seed grant after it.
type slowPolicyStore struct {
	PreviewEnvironmentStore
	grantErr error
}

func (s slowPolicyStore) GetPreviewAppSettings(ctx context.Context, app string) (store.PreviewAppSettings, error) {
	got, err := s.PreviewEnvironmentStore.GetPreviewAppSettings(ctx, app)
	time.Sleep(20 * time.Millisecond)
	return got, err
}

func (s slowPolicyStore) SaveDatabaseSeedGrant(ctx context.Context, g store.DatabaseSeedGrant) error {
	if s.grantErr != nil {
		return s.grantErr
	}
	return s.PreviewEnvironmentStore.SaveDatabaseSeedGrant(ctx, g)
}

func TestPreviewPolicy_ConcurrentChangesKeepWorkersOff(t *testing.T) {
	rt, db, _, _ := setUpPreviewApp(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	policy := store.DefaultPreviewAppSettings("web")
	policy.RunWorkers, policy.DatabaseStrategy = true, store.PreviewDatabaseStrategyFresh
	if err := db.SavePreviewAppSettings(ctx, policy); err != nil {
		t.Fatal(err)
	}
	rt.previewEnvironments = slowPolicyStore{PreviewEnvironmentStore: rt.previewEnvironments}

	bodies := []string{`{"run_workers":false}`, `{"max_previews":3}`, `{"ttl_hours":5}`}
	codes := make([]int, len(bodies))
	handler := rt.Handler()
	var wg sync.WaitGroup
	for i, body := range bodies {
		req := authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/preview-policy", body)
		wg.Go(func() {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			codes[i] = rec.Code
		})
	}
	wg.Wait()
	for i, code := range codes {
		if code != http.StatusOK {
			t.Fatalf("put %s = %d", bodies[i], code)
		}
	}
	got, err := db.GetPreviewAppSettings(ctx, "web")
	if err != nil || got.RunWorkers || got.MaxPreviews != 3 || got.TTLHours != 5 {
		t.Fatalf("settings = %+v, %v, want every change kept", got, err)
	}
}

func TestPreviewPolicy_WorkersStopEvenWhenALaterStepFails(t *testing.T) {
	rt, db, _, _ := setUpPreviewApp(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	seedDatabase(t, db, "other")
	if err := db.SavePreviewEnvironment(ctx, store.PreviewEnvironment{ID: "pv1", AppName: "web", PRNumber: 42, PreviewAppID: "web-pr-42", Status: store.PreviewStatusActive}); err != nil {
		t.Fatal(err)
	}
	seedPreviewWorkers(t, db, "web-pr-42", previewWorkerProcs(1))
	rt.previewEnvironments = slowPolicyStore{PreviewEnvironmentStore: rt.previewEnvironments, grantErr: errors.New("disk full")}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/preview-policy",
		`{"run_workers":false,"database_strategy":"seed","seed_database":"other"}`))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d %s, want the failed grant reported", rec.Code, rec.Body.String())
	}
	if got := previewWorkerReplicas(t, db, "web-pr-42"); got != 0 {
		t.Fatalf("replicas = %d, want 0", got)
	}
}
