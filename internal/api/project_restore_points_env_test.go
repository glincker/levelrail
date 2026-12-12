package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// envDoer serves the real env revisions body; envBody overrides it per test.
type envDoer struct {
	mu      sync.Mutex
	calls   []string
	envBody string
}

func (f *envDoer) Do(_ context.Context, method, path string, _, out any) error {
	f.mu.Lock()
	f.calls = append(f.calls, method+" "+path)
	f.mu.Unlock()
	raw := ""
	switch {
	case method == http.MethodGet && strings.Contains(path, "/env/revisions"):
		raw = f.envBody
	case method == http.MethodGet && strings.HasSuffix(path, "/databases"):
		raw = `[]`
	case method == http.MethodGet && strings.HasSuffix(path, "/deploy-attempts"):
		raw = `[{"id":"d1","status":"succeeded","started_at":"2026-12-10T10:00:00Z"}]`
	}
	if raw != "" && out != nil {
		return json.Unmarshal([]byte(raw), out)
	}
	return nil
}

func (f *envDoer) called(call string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c == call {
			return true
		}
	}
	return false
}

const realEnvRevisions = `{"revisions":[{"rev":9,"at":"2026-12-10T10:00:00Z","actor":"x","names":["A"]},{"rev":8,"at":"2026-12-09T10:00:00Z","actor":"x","names":[]}]}`

func TestCurrentEnvRevision_RealShape(t *testing.T) {
	t.Parallel()
	d := &envDoer{envBody: realEnvRevisions}
	rev, err := currentEnvRevision(context.Background(), d, "web")
	if err != nil || rev != 9 {
		t.Fatalf("rev=%d err=%v, want 9", rev, err)
	}
	d.envBody = `{"revisions":[]}`
	if rev, err = currentEnvRevision(context.Background(), d, "web"); err != nil || rev != 0 {
		t.Fatalf("empty list: rev=%d err=%v", rev, err)
	}
	for _, bad := range []string{`{"other":[]}`, `"nope"`, `{}`} {
		d.envBody = bad
		if _, err = currentEnvRevision(context.Background(), d, "web"); err == nil {
			t.Errorf("body %s must be an explicit error", bad)
		}
	}
}

func TestCapture_EnvItemPresentAndRestoredWithoutRedeploy(t *testing.T) {
	t.Parallel()
	rt, p, _ := restoreFixture(t)
	ctx := context.Background()
	pt := store.ProjectRestorePoint{ID: "rp_env", ProjectID: p.ID, Status: store.RestorePointRunning, Items: []store.ProjectRestorePointItem{}}
	if err := rt.projectRestorePoints.CreateProjectRestorePoint(ctx, pt); err != nil {
		t.Fatal(err)
	}
	d := &envDoer{envBody: realEnvRevisions}
	status, msg := rt.captureItems(ctx, d, pt, "", restorePointScope{apps: []store.DesiredService{{Name: "web"}}})
	if status != store.RestorePointReady {
		t.Fatalf("status=%s msg=%s", status, msg)
	}
	got, err := rt.projectRestorePoints.GetProjectRestorePoint(ctx, p.ID, pt.ID)
	if err != nil {
		t.Fatal(err)
	}
	var env *store.ProjectRestorePointItem
	for i := range got.Items {
		if got.Items[i].Kind == restoreKindEnv {
			env = &got.Items[i]
		}
	}
	if env == nil || env.DeployID != "9" || env.Status != store.RestorePointReady {
		t.Fatalf("env item missing or wrong: %+v", got.Items)
	}
	// Env changed after capture without a redeploy: restore must roll back to rev 9.
	if err := rt.restoreSteps(ctx, d, p, got, true, "tester"); err != nil {
		t.Fatalf("restoreSteps() error = %v", err)
	}
	if !d.called("POST /api/v1/apps/web/env/revisions/9/restore") {
		t.Error("env revision 9 was not restored")
	}
}

func TestCapture_UndecodableEnvIsVisibleFailure(t *testing.T) {
	t.Parallel()
	rt, p, _ := restoreFixture(t)
	ctx := context.Background()
	pt := store.ProjectRestorePoint{ID: "rp_bad", ProjectID: p.ID, Status: store.RestorePointRunning, Items: []store.ProjectRestorePointItem{}}
	if err := rt.projectRestorePoints.CreateProjectRestorePoint(ctx, pt); err != nil {
		t.Fatal(err)
	}
	d := &envDoer{envBody: `{"unexpected":true}`}
	status, _ := rt.captureItems(ctx, d, pt, "", restorePointScope{apps: []store.DesiredService{{Name: "web"}}})
	if status != store.RestorePointPartial {
		t.Fatalf("status=%s, want partial", status)
	}
}
