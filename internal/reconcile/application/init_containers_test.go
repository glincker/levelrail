package application

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type initRuntime struct {
	*fakeRuntime
	order  []string
	failOn string
}

func (r *initRuntime) RunToCompletion(_ context.Context, spec docker.ContainerSpec, _ int) (docker.RunOutcome, error) {
	r.order = append(r.order, spec.Name)
	if r.failOn != "" && strings.HasSuffix(spec.Name, r.failOn) {
		return docker.RunOutcome{ExitCode: 3, Output: "line1\nconnection refused", OutputCaptured: true}, nil
	}
	return docker.RunOutcome{Output: "ok", OutputCaptured: true}, nil
}

func saveInit(t *testing.T, db *store.DB, ics []appspec.InitContainer) {
	t.Helper()
	svc := store.DesiredService{Name: "shop", Image: "shop:v1", Port: 3000, InitContainers: ics}
	if err := db.SaveDesiredService(context.Background(), svc); err != nil {
		t.Fatalf("save: %v", err)
	}
}

func TestInitContainersRunInOrderBeforeApp(t *testing.T) {
	ctx := context.Background()
	db, base := processFixture(t)
	rt := &initRuntime{fakeRuntime: base.fakeRuntime}
	saveInit(t, db, []appspec.InitContainer{{Name: "wait", Command: []string{"wait"}}, {Name: "migrate", Command: []string{"migrate"}, Env: map[string]string{"X": "1"}}})
	got, err := db.GetDesiredService(ctx, "shop")
	if err != nil || len(got.InitContainers) != 2 {
		t.Fatalf("init containers did not round trip: %+v %v", got, err)
	}
	if _, err := New("shop", db, rt).Reconcile(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	want := []string{"shop" + processSep + "init-wait", "shop" + processSep + "init-migrate"}
	if !slices.Equal(rt.order, want) {
		t.Fatalf("init order = %v, want %v", rt.order, want)
	}
}

func TestInitFailureFailsDeployWithLogTail(t *testing.T) {
	ctx := context.Background()
	db, base := processFixture(t)
	rt := &initRuntime{fakeRuntime: base.fakeRuntime, failOn: "migrate"}
	saveInit(t, db, []appspec.InitContainer{{Name: "migrate", Command: []string{"migrate"}}})
	res, err := New("shop", db, rt).Reconcile(ctx)
	if err == nil || isReady(res) {
		t.Fatalf("result = %+v, err = %v, want failure", res, err)
	}
	if !strings.Contains(err.Error(), "connection refused") || !strings.Contains(err.Error(), "exited 3") {
		t.Fatalf("error lacks the log tail: %v", err)
	}
	if names := containerNames(t, &releaseRuntime{fakeRuntime: base.fakeRuntime}, "shop"); len(names) != 0 {
		t.Fatalf("app container started after a failed init: %v", names)
	}
}
