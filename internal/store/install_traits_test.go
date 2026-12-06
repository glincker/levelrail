package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestInstallIsNew(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		seed string
		want bool
	}{
		{"empty database", "", true},
		{"has a user", `INSERT INTO users (id, email, display_name, password_hash, is_first_user, created_at) VALUES ('u1', 'a@example.com', 'a', 'x', 1, '2026-01-01T00:00:00Z')`, false},
		{"has a saved setting", `INSERT INTO runtime_settings (key, value, actor, updated_at) VALUES ('a.b', '1', '', '2026-01-01T00:00:00Z')`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "traits.db")
			old, err := Open(ctx, path, WithMigrationCeiling(3418))
			if err != nil {
				t.Fatalf("open old schema: %v", err)
			}
			if tc.seed != "" {
				if _, err := old.ExecContext(ctx, tc.seed); err != nil {
					t.Fatalf("seed: %v", err)
				}
			}
			if err := old.Close(); err != nil {
				t.Fatalf("close: %v", err)
			}
			db, err := Open(ctx, path)
			if err != nil {
				t.Fatalf("upgrade: %v", err)
			}
			t.Cleanup(func() { _ = db.Close() })
			got, err := db.InstallIsNew(ctx)
			if err != nil || got != tc.want {
				t.Fatalf("InstallIsNew = %v, %v, want %v", got, err, tc.want)
			}
		})
	}
}

func TestDecideInstallIsNewCountsOutsideHistoryOnce(t *testing.T) {
	ctx := context.Background()
	answer := func(has bool) func(context.Context) (bool, error) {
		return func(context.Context) (bool, error) { return has, nil }
	}
	for _, first := range []bool{false, true} {
		db, err := Open(ctx, filepath.Join(t.TempDir(), "traits.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		// The second call sees rows this boot wrote itself and must not change the answer.
		for _, has := range []bool{first, true} {
			got, err := db.DecideInstallIsNew(ctx, answer(has))
			if err != nil || got == first {
				t.Fatalf("history %v: DecideInstallIsNew = %v, %v, want %v", first, got, err, !first)
			}
		}
	}
}
