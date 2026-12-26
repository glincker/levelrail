package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/store"
)

func TestRunSetupToken(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("APP_DATA_DIR", dataDir)
	t.Setenv("APP_PUBLIC_HOST", "203.0.113.7")
	t.Setenv("APP_HTTP_ADDR", ":9090")
	openFresh := func(context.Context) (*store.DB, error) {
		return store.Open(context.Background(), filepath.Join(dataDir, "levelrail.db"))
	}

	if err := runSetupToken(context.Background(), &bytes.Buffer{}, false, false, openFresh); err == nil {
		t.Fatal("runSetupToken() with no database = nil, want an error pointing at APP_DATA_DIR")
	}
	initDB, err := openFresh(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_ = initDB.Close()

	var first bytes.Buffer
	if err := runSetupToken(context.Background(), &first, false, false, openFresh); err != nil {
		t.Fatalf("runSetupToken() error = %v", err)
	}
	token, err := api.ReadSetupToken(dataDir)
	if err != nil || token == "" {
		t.Fatalf("ReadSetupToken() = %q, %v", token, err)
	}
	want := "http://203.0.113.7:9090/login#setup=" + token
	if !strings.Contains(first.String(), token) || !strings.Contains(first.String(), want) {
		t.Errorf("output = %q, want token and %s", first.String(), want)
	}

	var second bytes.Buffer
	if err := runSetupToken(context.Background(), &second, false, false, openFresh); err != nil {
		t.Fatal(err)
	}
	if second.String() != first.String() {
		t.Errorf("second run printed %q, want the same token as %q", second.String(), first.String())
	}

	adminDB, err := openFresh(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := api.BootstrapAdmin(context.Background(), adminDB, "admin", "a-real-password"); err != nil {
		t.Fatal(err)
	}
	_ = adminDB.Close()
	if err := runSetupToken(context.Background(), &bytes.Buffer{}, false, false, openFresh); !errors.Is(err, errAdminExists) {
		t.Errorf("runSetupToken() with an admin = %v, want errAdminExists", err)
	}
	if _, err := os.Stat(api.SetupTokenPath(dataDir)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("setup token file should be gone once an admin exists: %v", err)
	}
}

func TestEnsureSetupTokenNeverLogsToken(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("APP_DATA_DIR", dataDir)
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(dataDir, "levelrail.db"))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	// First call creates the token, second reuses it: neither may log it.
	ensureSetupToken(ctx, logger, db)
	ensureSetupToken(ctx, logger, db)

	token, err := api.ReadSetupToken(dataDir)
	if err != nil || token == "" {
		t.Fatalf("ReadSetupToken() = %q, %v", token, err)
	}
	if strings.Contains(logs.String(), token) {
		t.Fatalf("setup token leaked into log output: %s", logs.String())
	}
	if !strings.Contains(logs.String(), "setup-token") {
		t.Fatalf("log output does not point at the setup-token subcommand: %s", logs.String())
	}
}

func TestRunSetupTokenPlain(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("APP_DATA_DIR", dataDir)
	open := func(context.Context) (*store.DB, error) {
		return store.Open(context.Background(), filepath.Join(dataDir, "levelrail.db"))
	}
	db, err := open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	var out bytes.Buffer
	if err := runSetupToken(context.Background(), &out, true, false, open); err != nil {
		t.Fatal(err)
	}
	token, _ := api.ReadSetupToken(dataDir)
	if out.String() != token+"\n" {
		t.Errorf("plain output = %q, want only the token", out.String())
	}
}

func TestSetupTokenExpiresAndRotates(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("APP_DATA_DIR", dataDir)
	db, err := store.Open(context.Background(), filepath.Join(dataDir, "levelrail.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	first, _, err := api.EnsureSetupTokenTTL(context.Background(), db, dataDir, time.Hour)
	if err != nil || first == "" {
		t.Fatalf("first token = %q, %v", first, err)
	}
	same, created, err := api.EnsureSetupTokenTTL(context.Background(), db, dataDir, time.Hour)
	if err != nil || created || same != first {
		t.Fatalf("fresh token should be kept: %q created=%v err=%v", same, created, err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(api.SetupTokenPath(dataDir), old, old); err != nil {
		t.Fatal(err)
	}
	if !api.SetupTokenExpired(dataDir, time.Hour, time.Now()) {
		t.Fatal("token older than the ttl should be expired")
	}
	next, created, err := api.EnsureSetupTokenTTL(context.Background(), db, dataDir, time.Hour)
	if err != nil || !created || next == first {
		t.Fatalf("expired token should be replaced: %q created=%v err=%v", next, created, err)
	}
	rotated, err := api.RotateSetupToken(context.Background(), db, dataDir)
	if err != nil || rotated == "" || rotated == next {
		t.Fatalf("rotate = %q, %v", rotated, err)
	}
}

func TestRunSetupTokenProbesSavedDashboard(t *testing.T) {
	answer := func(status int) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/" {
				t.Errorf("probe path = %q, want the origin only", r.URL.Path)
			}
			w.WriteHeader(status)
		}))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()

	for _, tc := range []struct {
		name, saved string
		alive       bool
	}{
		{"answers", answer(http.StatusOK), true},
		{"bad gateway", answer(http.StatusBadGateway), false},
		{"refused", closed.URL, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dataDir := t.TempDir()
			t.Setenv("APP_DATA_DIR", dataDir)
			t.Setenv("APP_HTTP_ADDR", ":9090")
			open := func(context.Context) (*store.DB, error) {
				return store.Open(context.Background(), filepath.Join(dataDir, "levelrail.db"))
			}
			db, err := open(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if err := db.SetDashboardURL(context.Background(), tc.saved); err != nil {
				t.Fatal(err)
			}
			_ = db.Close()

			var out bytes.Buffer
			if err := runSetupToken(context.Background(), &out, false, false, open); err != nil {
				t.Fatal(err)
			}
			token, err := api.ReadSetupToken(dataDir)
			if err != nil || token == "" {
				t.Fatalf("ReadSetupToken() = %q, %v", token, err)
			}
			base := tc.saved
			if !tc.alive {
				base = "http://127.0.0.1:9090"
			}
			if want := "open: " + base + "/login#setup=" + token + "\n"; !strings.Contains(out.String(), want) {
				t.Errorf("output = %q, want %q", out.String(), want)
			}
			if got := strings.Contains(out.String(), tc.saved+" did not answer"); got == tc.alive {
				t.Errorf("output = %q, did-not-answer note = %v", out.String(), got)
			}
		})
	}
}
