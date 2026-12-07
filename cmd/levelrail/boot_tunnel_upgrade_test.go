package main

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/store"
)

func TestSettleTunnelUpgrade(t *testing.T) {
	tests := []struct {
		name, env string
		pending   bool
		want      bool
	}{
		{"switch was off", "", true, false},
		{"switch on by env", "iac, cloudflare-tunnel", true, true},
		{"already settled", "", false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			t.Setenv(experimental.EnvVar, tc.env)
			db, err := store.Open(ctx, filepath.Join(t.TempDir(), "lr.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			if err := db.UpdateCloudflareTunnelSettings(ctx, store.CloudflareTunnelSettings{Enabled: true}); err != nil {
				t.Fatal(err)
			}
			if tc.pending {
				if _, err := db.ExecContext(ctx, `INSERT INTO cloudflare_tunnel_upgrade (id) VALUES (1)`); err != nil {
					t.Fatal(err)
				}
			}
			if err := settleTunnelUpgrade(ctx, db, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
				t.Fatal(err)
			}
			got, err := db.GetCloudflareTunnelSettings(ctx)
			if err != nil || got.Enabled != tc.want {
				t.Fatalf("enabled = %v err = %v, want %v", got.Enabled, err, tc.want)
			}
		})
	}
}
