package store

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestSetServiceSecretFileEnv(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	svc := DesiredService{Name: "web", Image: "img:1", Port: 80, SecretEnv: []SecretEnvRef{{Name: "TOKEN"}}}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatalf("save: %v", err)
	}
	flagged := func() []string {
		t.Helper()
		got, err := db.GetDesiredService(ctx, "web")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		return got.SecretFileEnv
	}

	if _, err := db.SetServiceSecretFileEnv(ctx, "web", "PLAIN", true); !errors.Is(err, ErrNotSecretEnv) {
		t.Fatalf("plain key: error = %v, want ErrNotSecretEnv", err)
	}
	if changed, err := db.SetServiceSecretFileEnv(ctx, "web", "TOKEN", true); err != nil || !changed {
		t.Fatalf("on: changed = %v, error = %v", changed, err)
	}
	if got, err := db.GetDesiredService(ctx, "web"); err != nil || !got.EnvDirty {
		t.Fatalf("delivery change did not latch env_dirty: %+v, %v", got, err)
	}

	svc.Image = "img:2"
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatalf("redeploy: %v", err)
	}
	if got := flagged(); !slices.Equal(got, []string{"TOKEN"}) {
		t.Fatalf("after redeploy: %v", got)
	}

	if changed, err := db.SetServiceSecretFileEnv(ctx, "web", "TOKEN", false); err != nil || !changed {
		t.Fatalf("off: changed = %v, error = %v", changed, err)
	}
	if got := flagged(); got != nil {
		t.Fatalf("after off: %v", got)
	}
}
