package application

import (
	"context"
	"fmt"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

func TestWorkerRecreatedWhenSecretFilesAreGone(t *testing.T) {
	ctx := context.Background()
	db, rt := processFixture(t)
	deployWithProcesses(t, db, "shop:v2")
	if _, err := New("shop", db, rt).Reconcile(ctx); err != nil {
		t.Fatalf("first pass: %v", err)
	}
	workers := containerNames(t, rt, "shop"+processSep+"worker-")
	if len(workers) != 1 {
		t.Fatalf("workers = %v", workers)
	}
	before, err := rt.InspectByName(ctx, workers[0])
	if err != nil || before == nil {
		t.Fatalf("inspect: %v", err)
	}
	oldID := before.ID
	if err := rt.Stop(ctx, oldID, 0); err != nil {
		t.Fatalf("stop: %v", err)
	}
	rt.startErrOnce = fmt.Errorf("start: %w", docker.ErrSecretFilesMissing)
	if _, err := New("shop", db, rt).Reconcile(ctx); err != nil {
		t.Fatalf("after reboot: %v", err)
	}
	after, err := rt.InspectByName(ctx, workers[0])
	if err != nil || after == nil || !after.Running || after.ID == oldID {
		t.Fatalf("worker not recreated: %+v %v", after, err)
	}
}
