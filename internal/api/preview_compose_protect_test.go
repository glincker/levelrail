package api

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestComposePreviewCarriesVariableProtection(t *testing.T) {
	rt, db, cookie, _, repo := newComposeGitRouter(t)
	ctx := context.Background()
	body := "services:\n  web:\n    image: nginx:1.27\n"
	if err := os.WriteFile(filepath.Join(repo, "docker", "compose.yml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	gs := connectStack(t, rt, db, cookie)
	enableStackPreviews(t, db, &gs)
	rt.builder = &sequencedBuilder{db: db}
	protect := func(app, key string) {
		t.Helper()
		if err := db.SaveAppEnvSettings(ctx, store.AppEnvSettings{AppName: app, SensitiveOverrides: map[string]bool{key: true}}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(key string) {
		t.Helper()
		got, err := db.GetAppEnvSettings(ctx, "stack-pr-7-web")
		if err != nil || !got.SensitiveOverrides[key] {
			t.Fatalf("copy protection of %s = %+v, %v", key, got.SensitiveOverrides, err)
		}
	}

	protect("stack-web", "FIRST")
	if status, msg := stackPullRequest(t, rt, gs, "opened"); status != http.StatusOK {
		t.Fatalf("open = %d %q", status, msg)
	}
	check("FIRST")

	protect("stack-web", "SECOND")
	if status, msg := stackPullRequest(t, rt, gs, "reopened"); status != http.StatusOK {
		t.Fatalf("sync = %d %q", status, msg)
	}
	check("SECOND")
}
