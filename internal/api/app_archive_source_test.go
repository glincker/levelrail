package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestArchiveDeployOfAProtectedAppIsRefused(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, nil)
	ctx := context.Background()
	if err := db.SetAppProtection(ctx, "web", "release week", "ops"); err != nil {
		t.Fatal(err)
	}
	_, serr := rt.deployArchive(ctx, store.AppArchiveSource{AppName: "web", Kind: store.ArchiveSourceURL, URL: "https://example.com/a.tgz"})
	if serr == nil || serr.status != http.StatusLocked {
		t.Fatalf("deployArchive = %+v, want 423", serr)
	}
}
