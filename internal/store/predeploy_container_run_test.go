package store

import (
	"context"
	"testing"
	"time"
)

func TestPreDeployContainerRuns(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "web:v1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	save := func(id, status string, at time.Time) {
		t.Helper()
		if err := db.SavePreDeployContainerRun(ctx, PreDeployContainerRun{
			ContainerID: id, ServiceName: "web", ReleaseID: "web:v1", CommandHash: "h", Status: status, StartedAt: at, Released: "web-old",
		}); err != nil {
			t.Fatalf("save %s: %v", id, err)
		}
	}
	save("cut", PreDeployStarted, now.Add(-time.Hour))
	if names, err := db.ReleasedContainerNames(ctx); err != nil || len(names) != 1 || names[0] != "web-old" {
		t.Errorf("released = %v, %v, want web-old", names, err)
	}
	if err := db.SaveReleasedContainers(ctx, []ReleasedContainer{{ContainerID: "r1", ServiceName: "web", ContainerName: "web-prev", ReleasedAt: now}}); err != nil {
		t.Fatal(err)
	}
	if names, err := db.ReleasedContainerNames(ctx); err != nil || len(names) != 2 || names[1] != "web-prev" {
		t.Errorf("released = %v, %v, want web-old and web-prev", names, err)
	}
	save("c0", PreDeploySkipped, now)
	save("gone", PreDeploySucceeded, now)
	for _, id := range []string{"gone", "cut"} {
		if err := db.ForgetPreDeployContainerRun(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if run, err := db.GetPreDeployContainerRun(ctx, "gone"); err != nil || run != nil {
		t.Errorf("run of a removed container = %+v, %v, want dropped", run, err)
	}
	if run, err := db.GetPreDeployContainerRun(ctx, "c0"); err != nil || run == nil || !run.Settled() || run.Released != "web-old" {
		t.Errorf("recent run = %+v, %v, want kept and settled", run, err)
	}
	if runs, err := db.UnfinishedPreDeployRuns(ctx, "web", "web:v1"); err != nil || len(runs) != 1 || runs[0].ContainerID != "cut" || runs[0].Released != "web-old" {
		t.Fatalf("unfinished = %+v, %v, want the old started run kept", runs, err)
	}
	if ok, err := db.ClearInterruptedPreDeployRuns(ctx, "web", "web:v1"); err != nil || ok {
		t.Errorf("clear of a started run = %v, %v, want refused", ok, err)
	}
	if err := db.FinishPreDeployContainerRun(ctx, "cut", PreDeployInterrupted); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.ClearInterruptedPreDeployRuns(ctx, "web", "web:v1"); err != nil || !ok {
		t.Errorf("clear of an interrupted run = %v, %v, want cleared", ok, err)
	}
	if run, err := db.GetPreDeployContainerRun(ctx, "cut"); err != nil || run == nil || run.Status != PreDeployPending {
		t.Errorf("cleared run = %+v, %v, want pending", run, err)
	}
	if err := db.FinishPreDeployContainerRun(ctx, "nope", PreDeploySucceeded); err == nil {
		t.Error("finishing a missing run reported no error")
	}
	if err := db.ForgetReleasedContainers(ctx, "other"); err != nil {
		t.Fatal(err)
	}
	if left, err := db.ListReleasedContainers(ctx, "web"); err != nil || len(left) != 1 {
		t.Errorf("released after another app settled = %+v, %v, want one", left, err)
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if left, err := db.ListReleasedContainers(ctx, "web"); err != nil || len(left) != 0 {
		t.Errorf("released after the app was deleted = %+v, %v, want none", left, err)
	}
	if run, err := db.GetPreDeployContainerRun(ctx, "c0"); err != nil || run != nil {
		t.Errorf("run after the app was deleted = %+v, %v, want none", run, err)
	}
}
