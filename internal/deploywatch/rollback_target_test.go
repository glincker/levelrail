package deploywatch

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type noReload struct{ *store.DB }

func (n noReload) GetDeployAttempt(ctx context.Context, id string) (*store.DeployAttempt, error) {
	if id == "dep_v1" {
		return nil, errors.New("boom")
	}
	return n.DB.GetDeployAttempt(ctx, id)
}

func TestWatcher_HistoryRollbackReloadsSnapshot(t *testing.T) {
	for _, reloads := range []bool{true, false} {
		f := newWatchFixture(t, false)
		ctx := context.Background()
		if _, err := f.db.ExecContext(ctx, `UPDATE deploy_attempts SET image_digest = 'sha256:v1', config_snapshot = json_set(config_snapshot, '$.processes', json('{"worker":{"command":["work"]}}'), '$.processes_recorded', json('true')) WHERE id = 'dep_v1'`); err != nil {
			t.Fatal(err)
		}
		f.watcher.Resolver = fakeLocalImages{"app:v1": "sha256:v1"}
		f.watcher.Restarts = fakeRestarts(3)
		if !reloads {
			f.watcher.Store = noReload{f.db}
		}
		f.watcher.Tick(ctx)
		svc, err := f.db.GetDesiredService(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		if !reloads {
			if svc.Image != "app:v2" || hasEvent(f.events(t), deploysafety.PhaseRollback, deploysafety.StatusPassed, "") {
				t.Errorf("image = %q, want no rollback when the target cannot be reloaded", svc.Image)
			}
			continue
		}
		procs, err := f.db.GetServiceProcesses(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		if want := map[string]spec.Process{"worker": {Command: []string{"work"}}}; svc.Image != "app:v1" || !reflect.DeepEqual(procs, want) {
			t.Errorf("image = %q processes = %+v, want app:v1 with %+v", svc.Image, procs, want)
		}
	}
}

type noHistory struct{ *store.DB }

func (noHistory) ListDeployAttemptsLightByService(context.Context, []string) (map[string][]store.DeployAttempt, error) {
	return nil, errors.New("boom")
}

func TestWatcher_UnreadableHistorySkipsRollback(t *testing.T) {
	f := newWatchFixture(t, true)
	ctx := context.Background()
	f.watcher.Store = noHistory{f.db}
	f.watcher.Restarts = fakeRestarts(3)
	f.watcher.Tick(ctx)
	if svc, err := f.db.GetDesiredService(ctx, "web"); err != nil || svc.Image != "app:v2" {
		t.Errorf("service = %+v, %v, want no rollback", svc, err)
	}
	marked := &store.DeployAttempt{ServiceName: "web", Reason: "RollbackTo:dep_v1"}
	if chosen, err := f.watcher.operatorChose(ctx, marked); err != nil || !chosen {
		t.Errorf("operatorChose = %v, %v, want the attempt's own mark to count", chosen, err)
	}
}
