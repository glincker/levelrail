package deploy

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func processTestDB(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// buildDeploy mimics a build: attempt saved first, desired written by the deploy, then finished.
func buildDeploy(t *testing.T, db *store.DB, id, image string, procs map[string]spec.Process) {
	t.Helper()
	ctx := context.Background()
	svc := store.DesiredService{Name: "app", Image: image, Port: 80}
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: id, ServiceName: "app", Image: image,
		Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusRunning, StartedAt: time.Now(),
		Snapshot: store.NewDeployAttemptSnapshot(svc)}); err != nil {
		t.Fatalf("save attempt: %v", err)
	}
	svc.ProcessUpdate = &procs
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatalf("save desired: %v", err)
	}
	if err := db.FinishDeployAttempt(ctx, id, store.DeployAttemptStatusSucceeded, time.Now(), ""); err != nil {
		t.Fatalf("finish: %v", err)
	}
}

func rollbackTo(t *testing.T, db *store.DB, id string) {
	t.Helper()
	ctx := context.Background()
	cur, err := db.GetDesiredService(ctx, "app")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	target, err := db.GetDeployAttempt(ctx, id)
	if err != nil {
		t.Fatalf("get attempt: %v", err)
	}
	restored, ref, _ := RollbackDesired(*cur, *target, nil, nil)
	if _, err := (ImageTrigger{Store: db}).Deploy(ctx, restored, ref); err != nil {
		t.Fatalf("rollback: %v", err)
	}
}

func TestRollbackRestoresProcesses(t *testing.T) {
	one, three := 1, 3
	v1 := map[string]spec.Process{
		"worker":            {Command: []string{"work", "v1"}, Replicas: &one},
		"mailer":            {Command: []string{"mail"}},
		spec.ProcessRelease: {Command: []string{"migrate"}},
	}
	v2 := map[string]spec.Process{
		"worker":            {Command: []string{"work", "v2"}, Replicas: &three},
		"added":             {Command: []string{"extra"}},
		spec.ProcessRelease: {Command: []string{"migrate", "v2"}},
	}
	tests := []struct {
		name   string
		v1, v2 map[string]spec.Process
	}{
		{"changed, added and removed", v1, v2},
		{"target had none", map[string]spec.Process{}, v2},
		{"current has none", v1, map[string]spec.Process{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db := processTestDB(t)
			buildDeploy(t, db, "dep_1", "app:1", tc.v1)
			buildDeploy(t, db, "dep_2", "app:2", tc.v2)
			rollbackTo(t, db, "dep_1")
			got, err := db.GetServiceProcesses(context.Background(), "app")
			if err != nil {
				t.Fatalf("processes: %v", err)
			}
			if len(got) != len(tc.v1) || (len(got) > 0 && !reflect.DeepEqual(got, tc.v1)) {
				t.Fatalf("processes = %+v, want %+v", got, tc.v1)
			}
		})
	}
}

func TestRollbackLegacySnapshotKeepsProcesses(t *testing.T) {
	db := processTestDB(t)
	ctx := context.Background()
	procs := map[string]spec.Process{"worker": {Command: []string{"work"}}}
	buildDeploy(t, db, "dep_2", "app:2", procs)
	cur, err := db.GetDesiredService(ctx, "app")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	old := store.DeployAttempt{ID: "dep_0", Image: "app:0", Snapshot: store.DeployAttemptSnapshot{Port: 80}}
	restored, ref, _ := RollbackDesired(*cur, old, nil, nil)
	if _, err := (ImageTrigger{Store: db}).Deploy(ctx, restored, ref); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	got, err := db.GetServiceProcesses(ctx, "app")
	if err != nil || !reflect.DeepEqual(got, procs) {
		t.Fatalf("processes = %+v, %v, want kept", got, err)
	}
	attempts, err := db.ListDeployAttempts(ctx, "app")
	if err != nil || !strings.Contains(attempts[0].Reason, "processes kept") {
		t.Fatalf("reason = %q, %v", attempts[0].Reason, err)
	}
}

func TestRollbackToServedPinSkipsRelease(t *testing.T) {
	db := processTestDB(t)
	ctx := context.Background()
	procs := map[string]spec.Process{spec.ProcessRelease: {Command: []string{"migrate"}}}
	buildDeploy(t, db, "dep_1", "app:1", procs)
	buildDeploy(t, db, "dep_2", "app:2", procs)
	cur, err := db.GetDesiredService(ctx, "app")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	target, err := db.GetDeployAttempt(ctx, "dep_1")
	if err != nil {
		t.Fatalf("get attempt: %v", err)
	}
	target.RolloutState = store.RolloutStateSuperseded
	pin := &store.RollbackPin{PinRef: "levelrail-pin/app:dep_1"}
	restored, ref, _ := RollbackDesired(*cur, *target, pin, nil)
	got, err := (ImageTrigger{Store: db}).Deploy(ctx, restored, ref)
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	run, err := db.GetReleaseRun(ctx, "app", got.ReleaseKey())
	if err != nil || run == nil || run.Status != store.ReleaseSkipped {
		t.Fatalf("release run = %+v, %v, want skipped", run, err)
	}
}

// previewLookupFails is a store that cannot say whether a service is a preview.
type previewLookupFails struct{ *store.DB }

func (previewLookupFails) IsPreviewService(context.Context, string) (bool, error) {
	return false, errors.New("disk I/O error")
}

func TestRollbackRefusedWhenPreviewLookupFails(t *testing.T) {
	db := processTestDB(t)
	ctx := context.Background()
	procs := map[string]spec.Process{"worker": {Command: []string{"work"}}}
	buildDeploy(t, db, "dep_1", "app:1", procs)
	buildDeploy(t, db, "dep_2", "app:2", procs)
	cur, err := db.GetDesiredService(ctx, "app")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	target, err := db.GetDeployAttempt(ctx, "dep_1")
	if err != nil {
		t.Fatalf("get attempt: %v", err)
	}
	restored, ref, _ := RollbackDesired(*cur, *target, nil, nil)
	if _, err := (ImageTrigger{Store: previewLookupFails{db}}).Deploy(ctx, restored, ref); err == nil {
		t.Fatal("rollback went ahead without knowing whether the app is a preview")
	}
	if cur, err = db.GetDesiredService(ctx, "app"); err != nil || cur.Image != "app:2" {
		t.Fatalf("image = %+v, %v, want app:2 kept", cur, err)
	}
}
