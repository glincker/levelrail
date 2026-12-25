package store

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestMigration3976KeepsTheConnectedAccount(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	old, err := Open(ctx, path, WithMigrationCeiling(3975))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.ExecContext(ctx, `INSERT INTO cloudflare_hub (id, secret_ref, token_type, account_id, last_check, checked_at, expires_at, not_before, created_at, updated_at)
		VALUES (1, 'cloudflare-hub/token', 'account', 'acc1', '{"valid":true}', '2026-12-01T00:00:00Z', '2027-01-01T00:00:00Z', '', '2026-11-01T00:00:00Z', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	h, err := db.GetCloudflareHub(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if h.SecretRef != "cloudflare-hub/token" || h.TokenType != "account" || h.AccountID != "acc1" || h.LastCheck != `{"valid":true}` ||
		h.ExpiresAt.Year() != 2027 || h.CheckedAt.IsZero() || !h.NotBefore.IsZero() || h.CreatedAt.Month() != time.November {
		t.Fatalf("connection changed by the migration: %+v", h)
	}
	var frozen int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM cloudflare_hub`).Scan(&frozen); err != nil || frozen != 1 {
		t.Fatalf("the previous release needs its table: %d rows, %v", frozen, err)
	}
	rows, err := db.ListCloudflareAccounts(ctx)
	if err != nil || len(rows) != 1 || rows[0].ID != CloudflarePrimaryAccountID || rows[0].Name != "Cloudflare" || !rows[0].ZonesAt.IsZero() {
		t.Fatalf("accounts = %+v, err = %v", rows, err)
	}
}

func TestCloudflareAccountsNamesZonesAndRemoval(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	hub := CloudflareHub{SecretRef: "r", TokenType: "user"}
	must(db.SaveCloudflareAccount(ctx, CloudflareAccount{ID: "cfa_a", CloudflareHub: hub}))
	must(db.SaveCloudflareHub(ctx, hub))
	must(db.UpsertConnectionMeta(ctx, ConnectionMeta{Ref: ConnectionRefCloudflareHub, ScopeType: ConnectionScopeInstance}))

	rows, err := db.ListCloudflareAccounts(ctx)
	must(err)
	if len(rows) != 2 || rows[0].ID != CloudflarePrimaryAccountID || rows[0].Name != "Cloudflare 2" || rows[1].Name != "Cloudflare" {
		t.Fatalf("want the primary first with a free name, got %+v", rows)
	}
	must(db.RenameCloudflareAccount(ctx, CloudflarePrimaryAccountID, "Work"))
	if err := db.RenameCloudflareAccount(ctx, "cfa_a", "work"); !errors.Is(err, ErrCloudflareAccountExists) {
		t.Fatalf("taken name: %v", err)
	}
	if err := db.RenameCloudflareAccount(ctx, "nope", "x"); !errors.Is(err, ErrCloudflareAccountNotFound) {
		t.Fatalf("unknown id: %v", err)
	}

	must(db.SetCloudflareAccountZones(ctx, CloudflarePrimaryAccountID, []string{"a.com", "b.com"}, time.Now()))
	must(db.SetCloudflareAccountZones(ctx, CloudflarePrimaryAccountID, []string{"b.com", "c.com"}, time.Now()))
	rows, err = db.ListCloudflareAccounts(ctx)
	must(err)
	if !slices.Equal(rows[0].Zones, []string{"b.com", "c.com"}) || rows[0].ZonesAt.IsZero() || len(rows[1].Zones) != 0 {
		t.Fatalf("zones = %+v", rows)
	}
	must(db.SaveCloudflareHub(ctx, hub))
	got, err := db.GetCloudflareAccount(ctx, CloudflarePrimaryAccountID)
	must(err)
	var cached int
	must(db.QueryRowContext(ctx, `SELECT COUNT(*) FROM cloudflare_account_zones WHERE account = ?`, CloudflarePrimaryAccountID).Scan(&cached))
	if cached != 0 {
		t.Fatalf("a new token kept %d cached zones", cached)
	}
	if got.Name != "Work" || !got.ZonesAt.IsZero() {
		t.Fatalf("a new token must keep the name and relist the zones: %+v", got)
	}

	must(db.DeleteCloudflareAccount(ctx, "cfa_a"))
	if _, err := db.GetConnectionMeta(ctx, ConnectionRefCloudflareHub); err != nil {
		t.Fatalf("removing another account dropped the primary's connection ref: %v", err)
	}
	must(db.DeleteCloudflareHub(ctx))
	var left int
	must(db.QueryRowContext(ctx, `SELECT COUNT(*) FROM cloudflare_account_zones`).Scan(&left))
	if left != 0 {
		t.Fatalf("%d zones left after removal", left)
	}
}
