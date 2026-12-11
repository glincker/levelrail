package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type restoreFakeDoer struct {
	mu      sync.Mutex
	calls   []string
	failFor string
}

func (f *restoreFakeDoer) Do(_ context.Context, method, path string, _, out any) error {
	f.mu.Lock()
	f.calls = append(f.calls, method+" "+path)
	f.mu.Unlock()
	if f.failFor != "" && strings.Contains(path, f.failFor) {
		return errors.New("backup object missing")
	}
	var raw string
	switch {
	case method == http.MethodGet && strings.HasSuffix(path, "/databases"):
		raw = `[{"name":"pg","engine":"postgres"}]`
	case method == http.MethodGet && strings.HasSuffix(path, "/backup-targets"):
		raw = `[{"id":"t1"}]`
	case method == http.MethodGet && (strings.HasSuffix(path, "/backups") || strings.HasSuffix(path, "/restores")):
		raw = `[{"id":"h1","status":"succeeded"}]`
	case method == http.MethodPost && (strings.HasSuffix(path, "/backups") || strings.HasSuffix(path, "/restore")):
		raw = `{"id":"h1"}`
	}
	if raw != "" && out != nil {
		return json.Unmarshal([]byte(raw), out)
	}
	return nil
}

func (f *restoreFakeDoer) index(call string) int {
	for i, c := range f.calls {
		if c == call {
			return i
		}
	}
	return -1
}

func restoreFixture(t *testing.T) (*Router, store.Project, store.ProjectRestorePoint) {
	t.Helper()
	rt, _ := newTestRouter(t)
	if rt.projectRestorePoints == nil {
		t.Skip("store has no restore point support")
	}
	p := store.Project{ID: "proj1", Name: "proj1"}
	pt := store.ProjectRestorePoint{ID: "rp_src", ProjectID: p.ID, Status: store.RestorePointReady, Items: []store.ProjectRestorePointItem{
		{Kind: "database", Name: "pg", BackupHistoryID: "h1", Status: store.RestorePointReady},
		{Kind: "volume", Name: "web", Volume: "data", BackupHistoryID: "h2", Status: store.RestorePointReady},
		{Kind: restoreKindEnv, Name: "web", DeployID: "7", Status: store.RestorePointReady},
	}}
	return rt, p, pt
}

func TestRestoreSteps_FailedStepRestartsProjectAndReports(t *testing.T) {
	t.Parallel()
	rt, p, pt := restoreFixture(t)
	d := &restoreFakeDoer{failFor: "/volumes/data/restore"}
	err := rt.restoreSteps(context.Background(), d, p, pt, true, "tester")
	if err == nil {
		t.Fatal("expected the failed step to surface")
	}
	for _, want := range []string{"restore volume web", "database pg", "project restarted", "safety point rp_"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err.Error(), want)
		}
	}
	stop, start := d.index("POST /api/v1/projects/proj1/stop"), -1
	for i := len(d.calls) - 1; i >= 0; i-- {
		if d.calls[i] == "POST /api/v1/projects/proj1/start" {
			start = i
			break
		}
	}
	if stop < 0 || start < stop {
		t.Errorf("project must be started again after the stop: stop=%d start=%d", stop, start)
	}
	if d.index("POST /api/v1/apps/web/env/revisions/7/restore") >= 0 {
		t.Error("env restore must not run after a failed step")
	}
}

func TestRestoreSteps_StartsDatabaseBeforeSafetyCaptureAndRestoresEnv(t *testing.T) {
	t.Parallel()
	rt, p, pt := restoreFixture(t)
	d := &restoreFakeDoer{}
	if err := rt.restoreSteps(context.Background(), d, p, pt, true, "tester"); err != nil {
		t.Fatalf("restoreSteps() error = %v", err)
	}
	first := d.index("POST /api/v1/projects/proj1/start")
	capture := d.index("POST /api/v1/databases/pg/backups")
	if first < 0 || capture < 0 || first > capture {
		t.Errorf("project start must precede the safety capture: start=%d capture=%d", first, capture)
	}
	if d.index("POST /api/v1/apps/web/env/revisions/7/restore") < 0 {
		t.Error("env revision was not restored")
	}
}
