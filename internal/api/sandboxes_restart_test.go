package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestSandboxInterruptedBuildsFailOnStart(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	now := time.Now().Unix()
	before := processStartedAt.Unix() - 60
	cases := []struct {
		id, status       string
		created, expires int64
		want             string
	}{
		{"sbx_old", sandboxStatusBuilding, before, now + 3600, sandboxStatusFailed},
		{"sbx_new", sandboxStatusBuilding, now + 60, now + 3600, sandboxStatusBuilding},
		{"sbx_expired", sandboxStatusBuilding, before, now - 1, sandboxStatusBuilding},
		{"sbx_ready", sandboxStatusReady, before, now + 3600, sandboxStatusReady},
	}
	for _, c := range cases {
		sb := store.Sandbox{ID: c.id, Name: c.id, Kind: store.SandboxKind, Status: c.status, CreatedAt: c.created, ExpiresAt: c.expires}
		if err := db.SaveSandbox(ctx, sb); err != nil {
			t.Fatal(err)
		}
	}

	rt.StartSandboxSweeper(ctx)

	for _, c := range cases {
		got, err := db.GetSandbox(ctx, c.id)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != c.want {
			t.Errorf("%s status = %q, want %q", c.id, got.Status, c.want)
		}
	}
}
