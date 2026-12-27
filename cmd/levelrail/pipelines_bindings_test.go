package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/release"
	"github.com/glincker/levelrail/internal/store"
)

const pipelineDigest = "sha256:2222222222222222222222222222222222222222222222222222222222222222"

type nopNudger struct{}

func (nopNudger) Nudge() {}

func seedPipelinePromotion(t *testing.T) (*pipelineActions, *store.DB, *store.Release) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "levelrail.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	release.Install(db, release.ModeOn, nil)
	for _, svc := range []store.DesiredService{
		{Name: "web-staging", Image: "levelrail/web:2", Port: 3000},
		{Name: "web-prod", Image: "levelrail/web:1", Port: 3000},
	} {
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "src1", ServiceName: "web-staging", Image: "levelrail/web:2", Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusRunning, StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDeployAttemptDigest(ctx, "src1", pipelineDigest, store.DigestReasonResolved); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishDeployAttempt(ctx, "src1", store.DeployAttemptStatusSucceeded, time.Now(), ""); err != nil {
		t.Fatal(err)
	}
	rel, err := db.GetReleaseByAttempt(ctx, "src1")
	if err != nil || rel == nil {
		t.Fatalf("release = %v, %v", rel, err)
	}
	a := &pipelineActions{db: db, nudger: nopNudger{}, logger: slog.New(slog.NewTextHandler(io.Discard, nil)), runImageCheck: anyRunImage}
	return a, db, rel
}

func anyRunImage(context.Context, string, string) error { return nil }

func TestPipelineDeployChecksRunImage(t *testing.T) {
	a, db, _ := seedPipelinePromotion(t)
	ctx := t.Context()
	refused := errors.New("built for another app")
	for name, check := range map[string]func(context.Context, string, string) error{
		"refused": func(_ context.Context, app, image string) error {
			if app == "web-prod" && image == "other:1" {
				return refused
			}
			return nil
		},
		"not configured": nil,
	} {
		a.runImageCheck = check
		err := a.Deploy(ctx, pipeline.DeployRequest{Service: "web-prod", Image: "other:1"}, func(string) {})
		if err == nil || check != nil && !errors.Is(err, refused) {
			t.Fatalf("%s: deploy = %v", name, err)
		}
		if svc, err := db.GetDesiredService(ctx, "web-prod"); err != nil || svc.Image != "levelrail/web:1" {
			t.Fatalf("%s: service changed: %+v %v", name, svc, err)
		}
	}
}

func TestPipelinePromoteBindingsOnRetargetsAndDeploysPinnedRef(t *testing.T) {
	t.Setenv(release.EnvBindings, "on")
	a, db, rel := seedPipelinePromotion(t)
	ctx := context.Background()

	image, err := a.Promote(ctx, "web-staging", "web-prod", func(string) {})
	if err != nil {
		t.Fatalf("promote: %v", err)
	}
	if image != rel.ImageRef || !strings.Contains(image, "@"+pipelineDigest) {
		t.Errorf("image = %q, want pinned ref %q", image, rel.ImageRef)
	}
	b, _ := db.GetEnvironmentBinding(ctx, "web-prod")
	if b == nil || b.ReleaseID != rel.ID {
		t.Errorf("binding = %+v, want release %s", b, rel.ID)
	}
	svc, _ := db.GetDesiredService(ctx, "web-prod")
	if svc.Image != rel.ImageRef {
		t.Errorf("desired image = %q, want %q", svc.Image, rel.ImageRef)
	}
}

func TestPipelinePromoteBindingsOffKeepsTag(t *testing.T) {
	t.Setenv(release.EnvBindings, "off")
	a, db, _ := seedPipelinePromotion(t)
	ctx := context.Background()

	image, err := a.Promote(ctx, "web-staging", "web-prod", func(string) {})
	if err != nil {
		t.Fatalf("promote: %v", err)
	}
	if image != "levelrail/web:2" {
		t.Errorf("image = %q, want the tag", image)
	}
	if b, _ := db.GetEnvironmentBinding(ctx, "web-prod"); b != nil {
		t.Errorf("binding written while off: %+v", b)
	}
}

func TestPipelinePromoteGatesRunBeforeRetarget(t *testing.T) {
	t.Setenv(release.EnvBindings, "on")
	ctx := context.Background()

	t.Run("protected target", func(t *testing.T) {
		a, db, _ := seedPipelinePromotion(t)
		if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "p", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_p", ProjectID: "proj_1", Name: "prod", Protected: true, CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetServiceEnvironment(ctx, "web-prod", "env_p"); err != nil {
			t.Fatal(err)
		}
		if _, err := a.Promote(ctx, "web-staging", "web-prod", func(string) {}); err == nil {
			t.Fatal("promote into a protected environment succeeded")
		}
		if b, _ := db.GetEnvironmentBinding(ctx, "web-prod"); b != nil {
			t.Errorf("binding retargeted before the protected gate: %+v", b)
		}
	})

	t.Run("frozen target", func(t *testing.T) {
		a, db, _ := seedPipelinePromotion(t)
		if _, err := db.ReplaceDeployFreezeWindows(ctx, store.DeployFreezeScopeApp("web-prod"), []store.DeployFreezeWindow{{Cron: "* * * * *", Duration: 2 * time.Hour}}); err != nil {
			t.Fatal(err)
		}
		_, _ = a.Promote(ctx, "web-staging", "web-prod", func(string) {})
		if b, _ := db.GetEnvironmentBinding(ctx, "web-prod"); b != nil {
			t.Errorf("binding retargeted for a held deploy: %+v", b)
		}
	})
}
