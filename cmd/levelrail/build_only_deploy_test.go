package main

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/pipeline"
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
	actions := &pipelineActions{db: db, logger: slog.New(slog.DiscardHandler)}
	err = actions.Deploy(ctx, pipeline.DeployRequest{Service: "onlybuilds", Image: "nginx:1"}, func(string) {})
	if !errors.Is(err, store.ErrBuildOnly) {
		t.Fatalf("deploy = %v, want ErrBuildOnly", err)
	}
	svc, err := db.GetDesiredService(ctx, "onlybuilds")
	if err != nil || svc.Image != "" {
		t.Fatalf("service changed: %+v %v", svc, err)
	}
}
