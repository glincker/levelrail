package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/network"
)

func TestSetupAgentMesh_OffForgetsSavedPeers(t *testing.T) {
	t.Setenv("APP_AGENT_IDENTITY_FILE", filepath.Join(t.TempDir(), "identity.json"))
	t.Setenv(network.EnvMeshEnabled, "")
	if err := os.WriteFile(meshStatePath(), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := setupAgentMesh(context.Background(), "self", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if got != nil || err != nil {
		t.Fatalf("setupAgentMesh = %v, %v, want mesh off", got, err)
	}
	if _, err := os.Stat(meshStatePath()); !os.IsNotExist(err) {
		t.Errorf("saved peers are still on disk: %v", err)
	}
}
