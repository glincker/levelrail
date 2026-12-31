package main

import (
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/store"
)

func TestApplyLocalModeKeepsTLSWhileKeyGateEnabled(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	t.Setenv(localmode.EnvEnabled, "1")
	t.Setenv(localmode.EnvRelayDir, "")
	t.Setenv("APP_PUBLIC_HOST", "localhost")
	for _, env := range []string{"APP_HTTP_ADDR", "APP_INGRESS_HTTP_ADDR", "APP_INGRESS_HTTPS_ADDR", "APP_AGENT_ADDR"} {
		t.Setenv(env, "127.0.0.1:0")
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx", Port: 80, Domains: []string{"a.example.com"}}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDomainKeyGate(ctx, store.DomainKeyGate{Domain: "a.example.com", Enabled: true, HeaderName: "X-API-Key", UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := applyLocalMode(ctx, slog.New(slog.DiscardHandler), db); err != nil {
		t.Fatal(err)
	}
	if s, err := db.GetIngressSettings(ctx); err != nil || s.TLSTerminatedUpstream {
		t.Fatalf("settings = %+v, %v; want TLS kept here", s, err)
	}
}
