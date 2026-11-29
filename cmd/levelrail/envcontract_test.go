package main

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/envcontract"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestEnvContractHook_GateByMode(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := db.ReplaceEnvContract(ctx, "web", []store.EnvContractRule{{Key: "NEED_ME", Required: true}}); err != nil {
		t.Fatal(err)
	}
	hookFor := func(mode string) envContractHook {
		env := map[string]string{"APP_ENV_CONTRACT_MODE": mode}
		return newEnvContractHook(db, slog.Default(), func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	}
	events := func() int {
		evs, err := db.ListAppEvents(ctx, "web", nil, time.Time{}, []string{store.AppEventEnvContract}, 50)
		if err != nil {
			t.Fatal(err)
		}
		return len(evs)
	}

	err = hookFor("block").BeforeDeploy(ctx, "web", "a1", map[string]spec.EnvVar{})
	var blocked *envcontract.BlockedError
	if !errors.As(err, &blocked) || !strings.Contains(err.Error(), "NEED_ME") {
		t.Fatalf("block err = %v, want a BlockedError naming NEED_ME", err)
	}
	if events() != 1 {
		t.Fatalf("block events = %d, want 1", events())
	}
	if err := hookFor("block").BeforeDeploy(ctx, "web", "a2", map[string]spec.EnvVar{"NEED_ME": {Value: "x"}}); err != nil {
		t.Fatalf("satisfied block err = %v", err)
	}
	if err := hookFor("warn").BeforeDeploy(ctx, "web", "a3", map[string]spec.EnvVar{}); err != nil {
		t.Fatalf("warn err = %v, want nil", err)
	}
	if events() != 2 {
		t.Fatalf("warn events = %d, want 2 total", events())
	}
}
