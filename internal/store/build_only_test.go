package store

import (
	"context"
	"errors"
	"testing"
)

func TestBuildOnlyRepoIsNeverListedForReconcile(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if err := db.CreateBuildOnlyService(ctx, "repo"); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateBuildOnlyService(ctx, "repo"); !errors.Is(err, ErrServiceExists) {
		t.Fatalf("second create = %v, want ErrServiceExists", err)
	}
	svc, err := db.GetDesiredService(ctx, "repo")
	if err != nil || !svc.BuildOnly() {
		t.Fatalf("get = %+v, %v, want a build only service", svc, err)
	}
	// An ordinary save must not turn it into a deployable app.
	svc.Kind, svc.Image = "", "nginx:1"
	if err := db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatal(err)
	}
	all, err := db.ListDesiredServices(ctx)
	if err != nil || len(all) != 0 {
		t.Fatalf("ListDesiredServices = %d, %v, want none", len(all), err)
	}
	local, err := db.ListDesiredServicesByNode(ctx, "")
	if err != nil || len(local) != 0 {
		t.Fatalf("ListDesiredServicesByNode = %d, %v, want none", len(local), err)
	}
	_, total, err := db.ListDesiredServicesFiltered(ctx, AppListFilter{})
	if err != nil || total != 0 {
		t.Fatalf("filtered total = %d, %v, want 0", total, err)
	}
	repos, err := db.ListBuildOnlyServices(ctx)
	if err != nil || len(repos) != 1 {
		t.Fatalf("ListBuildOnlyServices = %d, %v, want 1", len(repos), err)
	}
	if err := db.ConvertBuildOnlyService(ctx, "repo", 8081); err != nil {
		t.Fatal(err)
	}
	all, err = db.ListDesiredServices(ctx)
	if err != nil || len(all) != 1 || !all[0].Suspended || all[0].Port != 8081 {
		t.Fatalf("after convert = %+v, %v, want one suspended app", all, err)
	}
	if err := db.ConvertBuildOnlyService(ctx, "repo", 8081); !errors.Is(err, ErrNotBuildOnly) {
		t.Fatalf("second convert = %v, want ErrNotBuildOnly", err)
	}
}
