package main

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestPipelineDeployRefusesBuildOnlyRepo(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.CreateBuildOnlyService(ctx, "onlybuilds"); err != nil {
		t.Fatal(err)
	}
	actions := &pipelineActions{db: db, logger: slog.New(slog.DiscardHandler), runImageCheck: anyRunImage}
	err = actions.Deploy(ctx, pipeline.DeployRequest{Service: "onlybuilds", Image: "nginx:1"}, func(string) {})
	if !errors.Is(err, store.ErrBuildOnly) {
		t.Fatalf("deploy = %v, want ErrBuildOnly", err)
	}
	svc, err := db.GetDesiredService(ctx, "onlybuilds")
	if err != nil || svc.Image != "" {
		t.Fatalf("service changed: %+v %v", svc, err)
	}
}

func TestPipelineRefusesAnAppUnderApproval(t *testing.T) {
	t.Setenv("APP_APPROVALS_RISKY_PROJECTS", "proj_1")
	a, db, _ := seedPipelinePromotion(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "p"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_1", ProjectID: "proj_1", Name: "production"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web-prod", "env_1"); err != nil {
		t.Fatal(err)
	}
	a.approvalSettings = runtimesettings.New(db, nil)
	err := a.Deploy(ctx, pipeline.DeployRequest{Service: "web-prod", Image: "nginx:1"}, func(string) {})
	if err == nil || !strings.Contains(err.Error(), "need approval") {
		t.Fatalf("deploy = %v, want a refusal", err)
	}
}
