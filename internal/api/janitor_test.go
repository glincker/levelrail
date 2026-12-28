package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/janitor"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type janitorTestDocker struct{ janitor.Docker }

func (janitorTestDocker) DiskUsage(context.Context) (docker.DiskUsage, error) {
	return docker.DiskUsage{ContainersReclaimableBytes: 7}, nil
}

func (janitorTestDocker) ListAllImages(context.Context) ([]docker.ImageRecord, error) {
	return []docker.ImageRecord{{ID: "sha256:abcdef0123456789", SizeBytes: 3}}, nil
}

func (janitorTestDocker) PruneContainers(context.Context, []string) (docker.PruneContainersResult, error) {
	return docker.PruneContainersResult{}, nil
}

func (janitorTestDocker) PruneDanglingImages(context.Context) (docker.PruneImagesResult, error) {
	return docker.PruneImagesResult{}, nil
}

func (janitorTestDocker) PruneAnonymousVolumes(context.Context) (docker.PruneVolumesResult, error) {
	return docker.PruneVolumesResult{}, nil
}

func (janitorTestDocker) PruneBuildCacheOlderThan(context.Context, time.Duration) (docker.PruneBuildCacheResult, error) {
	return docker.PruneBuildCacheResult{}, nil
}

func (janitorTestDocker) BuildCacheRecords(context.Context) ([]docker.BuildCacheRecord, error) {
	return nil, nil
}

func TestJanitorEndpoints(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	do := func(method, target, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, target, body))
		return rec
	}

	if rec := do(http.MethodGet, "/api/v1/system/janitor", ""); rec.Code != http.StatusNotImplemented {
		t.Fatalf("unconfigured status = %d, want 501", rec.Code)
	}

	rt.NewJanitor(db, janitorTestDocker{})

	rec := do(http.MethodGet, "/api/v1/system/janitor", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var st janitorStatusResource
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Policy.DryRun || !st.Policy.Enabled || st.Policy.DeleteOrphanVolumes {
		t.Fatalf("default policy must act on safe stages and keep volumes: %+v", st.Policy)
	}

	if rec := do(http.MethodPut, "/api/v1/system/janitor/policy", `{"interval_minutes":1}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid policy status = %d, want 400", rec.Code)
	}
	if rec := do(http.MethodPut, "/api/v1/system/janitor/policy", `{"attempt_keep_per_app":5}`); rec.Code != http.StatusOK {
		t.Fatalf("policy update status = %d, body = %s", rec.Code, rec.Body.String())
	}

	rec = do(http.MethodPost, "/api/v1/system/janitor/run?dry_run=true", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("run status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var rep janitor.Report
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if !rep.DryRun || len(rep.Stages) != len(janitor.AllStages) {
		t.Fatalf("report = %+v", rep)
	}

	rec = do(http.MethodPost, "/api/v1/system/janitor/run?force=false", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("real run status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}

	rec = do(http.MethodGet, "/api/v1/system/janitor/runs", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), rep.ID) {
		t.Fatalf("runs status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestJanitorRunItemAllowlist(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rt.NewJanitor(db, janitorTestDocker{})
	post := func(target, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, target, body))
		return rec
	}
	cases := []struct {
		name       string
		body       string
		wantStatus int
		wantStages int
		wantIgnore int
	}{
		{"empty items refused", `{"items":[]}`, http.StatusBadRequest, 0, 0},
		{"no body runs everything", ``, http.StatusOK, len(janitor.AllStages), 0},
		{"db volume and unknown reported", `{"items":[{"stage":"volumes","names":["db-x"]},{"stage":"deploy_attempts","names":["ghost"]}]}`, http.StatusOK, 1, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := post("/api/v1/system/janitor/run?dry_run=true", tc.body)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			if tc.wantStatus != http.StatusOK {
				return
			}
			var rep janitor.Report
			if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
				t.Fatal(err)
			}
			if len(rep.Stages) != tc.wantStages || len(rep.Ignored) != tc.wantIgnore {
				t.Errorf("stages=%d ignored=%v", len(rep.Stages), rep.Ignored)
			}
			if rep.Actor == nil || rep.Actor.Kind != janitor.ActorUser {
				t.Errorf("actor = %+v, want a user", rep.Actor)
			}
		})
	}
}

// policyFailsAfterStore serves one policy read, then fails, so the run itself errors.
type policyFailsAfterStore struct {
	*store.DB
	reads *int
}

func (s policyFailsAfterStore) GetJanitorPolicy(context.Context) (string, bool, error) {
	*s.reads++
	if *s.reads > 1 {
		return "", false, errors.New("policy store down")
	}
	return `{"enabled":true}`, true, nil
}

func TestReclaimOnLowDiskRecordsWhyNothingHappened(t *testing.T) {
	cases := []struct {
		name, want string
		store      func(*store.DB) janitor.Store
	}{
		{"cleanup policy off", "cleanup policy is off", func(db *store.DB) janitor.Store { return db }},
		{"run errors", "policy store down", func(db *store.DB) janitor.Store { return policyFailsAfterStore{DB: db, reads: new(int)} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			ctx := context.Background()
			if tc.name == "cleanup policy off" {
				if err := db.SetJanitorPolicy(ctx, `{"enabled":false}`, "test", time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := rt.RuntimeSettings().Set(ctx, runtimesettings.KeyDiskAutoReclaim, json.RawMessage(`true`), "test"); err != nil {
				t.Fatal(err)
			}
			rt.NewJanitor(tc.store(db), janitorTestDocker{})

			rt.ReclaimOnLowDisk(ctx)

			runs, err := db.ListJanitorRuns(ctx, 5)
			if err != nil {
				t.Fatal(err)
			}
			if len(runs) != 1 || !strings.Contains(runs[0].Error, tc.want) {
				t.Fatalf("runs = %+v, want one with error %q", runs, tc.want)
			}
		})
	}
}
