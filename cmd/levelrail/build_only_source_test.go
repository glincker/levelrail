package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestDynamicSourceSkipsBuildOnlyRepos(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.CreateBuildOnlyService(ctx, "onlybuilds"); err != nil {
		t.Fatal(err)
	}
	controllers, err := dynamicSource(dynamicSourceDeps{db: db, logger: slog.New(slog.DiscardHandler)})(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range controllers {
		if strings.Contains(c.Name(), "onlybuilds") {
			t.Fatalf("controller %q built for a build only repository", c.Name())
		}
	}
}
