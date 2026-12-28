package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/store"
)

// loginLinkHost seeds a data dir with one root account and points APP_DATA_DIR at it.
func loginLinkHost(t *testing.T) func(context.Context) (*store.DB, error) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("APP_DATA_DIR", dir)
	dbPath := filepath.Join(dir, storeFilename)
	open := func(ctx context.Context) (*store.DB, error) { return store.Open(ctx, dbPath) }
	seed, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := recoverAdminUser(ctx, seed, "admin@example.test", "correct horse battery staple", false); err != nil {
		t.Fatal(err)
	}
	if err := seed.SetDashboardURL(ctx, "https://dash.example.test/"); err != nil {
		t.Fatal(err)
	}
	_ = seed.Close()
	return open
}

func mintHostLink(t *testing.T, open func(context.Context) (*store.DB, error), args ...string) hostLoginLinkResult {
	t.Helper()
	var out, errOut bytes.Buffer
	if err := runLoginLink(context.Background(), append([]string{"--json"}, args...), &out, &errOut, open); err != nil {
		t.Fatalf("login-link: %v", err)
	}
	var res hostLoginLinkResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("decode %q: %v", out.String(), err)
	}
	return res
}

func TestLoginLinkHostMintsSingleUseAuditedLink(t *testing.T) {
	ctx := context.Background()
	open := loginLinkHost(t)
	res := mintHostLink(t, open)
	if res.Email != "admin@example.test" || !strings.HasPrefix(res.URL, "https://dash.example.test/login#link=") {
		t.Fatalf("result = %+v", res)
	}
	token := strings.TrimPrefix(res.Path, "/login#link=")

	db, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	link, err := db.LoginLinkByID(ctx, res.ID)
	if err != nil {
		t.Fatal(err)
	}
	if link.TokenHash == "" || strings.Contains(link.TokenHash, token) {
		t.Fatal("the token must be stored hashed only")
	}
	if link.MintedBy != link.UserID {
		t.Errorf("a root target must be its own minter, got minted_by %q for %q", link.MintedBy, link.UserID)
	}
	if err := db.ClaimLoginLink(ctx, res.ID, time.Now()); err != nil {
		t.Fatalf("first use: %v", err)
	}
	if err := db.ClaimLoginLink(ctx, res.ID, time.Now()); !errors.Is(err, store.ErrLoginLinkUnusable) {
		t.Fatalf("second use = %v, want unusable", err)
	}

	entries, err := db.ListAuditEntries(ctx, 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		if e.Path == "/api/v1/auth/login-links/"+res.ID {
			found = e.ActorID == api.HostLoginLinkActor && e.Action == store.AuditActionLoginLinkMint
			if strings.Contains(e.Detail, token) || strings.Contains(e.Path, token) {
				t.Fatal("the audit row must not carry the token")
			}
		}
	}
	if !found {
		t.Fatal("no host audit row for the minted link")
	}
}

func TestLoginLinkHostTTLCap(t *testing.T) {
	open := loginLinkHost(t)
	if res := mintHostLink(t, open); res.ExpiresIn != 300 {
		t.Errorf("default expires_in = %d, want the setting's 300", res.ExpiresIn)
	}
	if res := mintHostLink(t, open, "--ttl", "10m"); res.ExpiresIn != 300 {
		t.Errorf("a ttl over the setting must be capped, got %d", res.ExpiresIn)
	}
	if res := mintHostLink(t, open, "--ttl", "90s"); res.ExpiresIn != 90 {
		t.Errorf("a shorter ttl must be kept, got %d", res.ExpiresIn)
	}
	for _, ttl := range []string{"16m", "500ms", "-1m"} {
		err := runLoginLink(context.Background(), []string{"--ttl", ttl}, &bytes.Buffer{}, &bytes.Buffer{}, open)
		if !errors.Is(err, api.ErrHostLoginLinkTTL) {
			t.Errorf("ttl %s: err = %v, want refused", ttl, err)
		}
	}
}

func TestLoginLinkHostRefusedWithoutHostAccess(t *testing.T) {
	open := loginLinkHost(t)
	t.Setenv("APP_DATA_DIR", filepath.Join(t.TempDir(), "elsewhere"))
	var out bytes.Buffer
	if err := runLoginLink(context.Background(), nil, &out, &bytes.Buffer{}, open); err == nil || out.Len() != 0 {
		t.Fatalf("no readable data dir must refuse and print nothing, err=%v out=%q", err, out.String())
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads any directory")
	}
	locked := t.TempDir()
	if err := os.WriteFile(filepath.Join(locked, storeFilename), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) //nolint:gosec // the temp dir must be traversable again for cleanup
	t.Setenv("APP_DATA_DIR", locked)
	if err := runLoginLink(context.Background(), nil, &out, &bytes.Buffer{}, open); err == nil || out.Len() != 0 {
		t.Fatalf("an unreadable data dir must refuse, err=%v", err)
	}
}

func TestLoginLinkHostRefusedUnderEmergencyLock(t *testing.T) {
	ctx := context.Background()
	open := loginLinkHost(t)
	db, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetEmergencyLock(ctx, "test", "drill", time.Now()); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if err := runLoginLink(ctx, nil, &bytes.Buffer{}, &bytes.Buffer{}, open); !errors.Is(err, api.ErrHostLoginLinkLocked) {
		t.Fatalf("err = %v, want the lock refusal", err)
	}
}

func TestLoginLinkHostBaseChoice(t *testing.T) {
	public := func() SetupLink { return SetupLink{URL: "http://203.0.113.7:8180"} }
	cases := []struct {
		name     string
		in       loginLinkBaseInput
		base     string
		insecure bool
	}{
		{"flag wins", loginLinkBaseInput{Flag: "https://dash.example.test/", Saved: "https://saved.example.test", ListenAddr: "127.0.0.1:8180", Fallback: public}, "https://dash.example.test", false},
		{"saved url", loginLinkBaseInput{Saved: "https://saved.example.test/", ListenAddr: "127.0.0.1:8180", Fallback: public}, "https://saved.example.test", false},
		{"loopback listen", loginLinkBaseInput{ListenAddr: "127.0.0.1:8180", Fallback: public}, "http://127.0.0.1:8180", false},
		{"ipv6 loopback listen", loginLinkBaseInput{ListenAddr: "[::1]:8180", Fallback: public}, "http://[::1]:8180", false},
		{"localhost listen", loginLinkBaseInput{ListenAddr: "localhost:8180", Fallback: public}, "http://localhost:8180", false},
		{"public plain http is flagged", loginLinkBaseInput{ListenAddr: ":8180", Fallback: public}, "http://203.0.113.7:8180", true},
		{"plain http flag to a public host is flagged", loginLinkBaseInput{Flag: "http://203.0.113.7:8180", Fallback: public}, "http://203.0.113.7:8180", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := chooseLoginLinkBase(c.in)
			if got.Base != c.base || got.Insecure != c.insecure {
				t.Errorf("got base %q insecure %t, want %q %t", got.Base, got.Insecure, c.base, c.insecure)
			}
		})
	}
	for _, bad := range []string{"ftp://dash.example.test", "https://dash.example.test/login", "https://", "dash.example.test", "https://dash.example.test/?x=1"} {
		if validLoginLinkBase(bad) == nil {
			t.Errorf("--url %q must be refused", bad)
		}
	}
}
