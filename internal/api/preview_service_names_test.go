package api

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

func TestPreviewMultiServiceRefusesForeignName(t *testing.T) {
	rt, db, _, _ := setUpPreviewApp(t)
	ctx := context.Background()
	if err := db.SaveApp(ctx, store.App{ID: "shop-pr-3-api", Name: "shop-pr-3-api", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "shop-pr-3-api", AppID: "shop-pr-3-api", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	gs := store.GitSource{Services: map[string]spec.Service{"api": {}, "web": {}}}
	ev := webhook.PullRequestEvent{Number: 3, HeadRef: "feat", HeadSHA: "abc123"}
	row, done, status, msg := rt.beginPreview(ctx, "shop", gs, ev, false)
	if row != nil || !done || status != http.StatusConflict {
		t.Fatalf("preview onto another app's service name = %d %q, want 409 and no row", status, msg)
	}
	if _, err := rt.lockAdmitPreviewServices(ctx, "shop-pr-3", []string{"api"}); !errors.Is(err, errAppNameTaken) {
		t.Fatalf("lockAdmit err = %v, want taken", err)
	}
}

func TestPreviewShapedAppNamesRefusedForNewApps(t *testing.T) {
	rt, _ := newTestRouter(t)
	ctx := context.Background()
	for _, n := range []string{"web-pr-1", "web-pr-12-api"} {
		if err := rt.appNameFree(ctx, n); !errors.Is(err, errAppNameTaken) {
			t.Fatalf("%s: err = %v, want taken", n, err)
		}
		if err := rt.appNameFree(withPreviewSystem(ctx), n); err != nil {
			t.Fatalf("%s from the preview system: err = %v", n, err)
		}
	}
	if err := rt.appNameFree(ctx, "pr-review"); err != nil {
		t.Fatalf("plain name: err = %v", err)
	}
}

// TestPreviewMultiComposeExpansionRefusesForeignName checks a name only a compose file adds is gated and nothing deploys.
func TestPreviewMultiComposeExpansionRefusesForeignName(t *testing.T) {
	rt, db, _, _ := setUpPreviewApp(t)
	fb := &fakeBuilder{tag: "img:sha"}
	ctx := context.Background()
	if err := db.SaveApp(ctx, store.App{ID: "other", Name: "other", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "shop-pr-3-db", AppID: "other", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	rt.builder = &namesBuilder{fakeBuilder: fb, names: []string{"shop-pr-3-db"}}
	gs := store.GitSource{Services: map[string]spec.Service{"web": {}}}
	_, _, err := rt.deployPreviewMulti(ctx, "shop", "shop-pr-3", gs, "/tmp/src", "abc123", "", previewEnvVars{PRNumber: 3, Branch: "feat"})
	if !errors.Is(err, deploy.ErrServicesRefused) {
		t.Fatalf("err = %v, want ErrServicesRefused", err)
	}
	if fb.multiCalls != 0 {
		t.Errorf("multiCalls = %d, want nothing deployed", fb.multiCalls)
	}
}

// TestPreviewMultiComposeExpansionFreshNamesDeploy checks one compose key expanding to two fresh names still deploys.
func TestPreviewMultiComposeExpansionFreshNamesDeploy(t *testing.T) {
	rt, _, _, _ := setUpPreviewApp(t)
	fb := &fakeBuilder{tag: "img:sha"}
	rt.builder = &namesBuilder{fakeBuilder: fb, names: []string{"shop-pr-3-web", "shop-pr-3-db"}}
	gs := store.GitSource{Services: map[string]spec.Service{"stack": {}}}
	if _, _, err := rt.deployPreviewMulti(context.Background(), "shop", "shop-pr-3", gs, "/tmp/src", "abc123", "", previewEnvVars{PRNumber: 3, Branch: "feat"}); err != nil {
		t.Fatalf("err = %v, want deploy", err)
	}
	if fb.multiCalls != 1 {
		t.Errorf("multiCalls = %d, want 1", fb.multiCalls)
	}
}
