package store

import (
	"context"
	"maps"
	"testing"
)

func TestEnvRename_MovesNote(t *testing.T) {
	ctx := context.Background()
	for label, tc := range map[string]struct{ before, want map[string]string }{
		"note follows the variable":           {map[string]string{"A": "from the vendor", "OTHER": "kept"}, map[string]string{"B2": "from the vendor", "OTHER": "kept"}},
		"leftover under the new name is lost": {map[string]string{"A": "current", "B2": "orphan"}, map[string]string{"B2": "current"}},
	} {
		t.Run(label, func(t *testing.T) {
			db := openTestDB(t)
			seedEnvApp(t, db)
			for k, n := range tc.before {
				if err := db.SaveVariableNote(ctx, "web", k, n); err != nil {
					t.Fatal(err)
				}
			}
			plan := EnvPlan{Rename: map[string]string{"A": "B2"}, Set: map[string]string{"B2": "1"}, Unset: []string{"A"}}
			for _, dry := range []bool{true, false} {
				plan.DryRun = dry
				if _, err := db.ApplyEnvPlan(ctx, "web", plan); err != nil {
					t.Fatal(err)
				}
				want := tc.want
				if dry {
					want = tc.before
				}
				if got, err := db.ListVariableNotes(ctx, "web"); err != nil || !maps.Equal(got, want) {
					t.Fatalf("dry run %v: notes = %v, %v, want %v", dry, got, err, want)
				}
			}
		})
	}
}

func TestEnvDelete_DropsNote(t *testing.T) {
	ctx := context.Background()
	unset := func(db *DB) error {
		_, err := db.ApplyEnvPlan(ctx, "web", EnvPlan{Unset: []string{"A"}})
		return err
	}
	declareSecret := func(db *DB) error {
		_, err := db.SetServiceSecretEnvDeclared(ctx, "web", "A", true)
		return err
	}
	storeSecret := func(db *DB) error { return db.SaveSecretValue(ctx, "web", "A", []byte("ct")) }
	removePlain := func(db *DB) error {
		_, err := db.RemoveServicePlainEnvKey(ctx, "web", "A")
		return err
	}
	undeclare := func(db *DB) error {
		_, err := db.SetServiceSecretEnvDeclared(ctx, "web", "A", false)
		return err
	}
	deleteSecret := func(db *DB) error {
		_, err := db.DeleteSecretValue(ctx, "web", "A")
		return err
	}
	vault := func(ref *VaultEnvRef) func(*DB) error {
		return func(db *DB) error { return db.SetServiceVaultEnvVar(ctx, "web", "A", ref) }
	}
	database := func(ref *DatabaseEnvRef) func(*DB) error {
		return func(db *DB) error { return db.SetServiceDatabaseEnvVar(ctx, "web", "A", ref) }
	}
	for label, tc := range map[string]struct {
		steps []func(*DB) error
		kept  bool
	}{
		"plan unset": {[]func(*DB) error{unset}, false},
		"plan dry run": {[]func(*DB) error{func(db *DB) error {
			_, err := db.ApplyEnvPlan(ctx, "web", EnvPlan{Unset: []string{"A"}, DryRun: true})
			return err
		}}, true},
		"plan convert to secret": {[]func(*DB) error{func(db *DB) error {
			_, err := db.ApplyEnvPlan(ctx, "web", EnvPlan{Convert: []string{"A"}, SecretSet: map[string][]byte{"A": []byte("ct")}})
			return err
		}}, true},
		"plan secret delete": {[]func(*DB) error{removePlain, func(db *DB) error {
			return db.SaveVariableNote(ctx, "web", "A", "gone")
		}, storeSecret, declareSecret, func(db *DB) error {
			_, err := db.ApplyEnvPlan(ctx, "web", EnvPlan{SecretDelete: []string{"A"}})
			return err
		}}, false},
		"merge unset": {[]func(*DB) error{func(db *DB) error {
			_, err := db.MergeServiceEnv(ctx, "web", nil, []string{"A"})
			return err
		}}, false},
		"replace": {[]func(*DB) error{func(db *DB) error {
			_, err := db.ReplaceServiceEnv(ctx, "web", map[string]string{"B": "1"})
			return err
		}}, false},
		"plain copy of a secret":       {[]func(*DB) error{storeSecret, declareSecret, removePlain}, true},
		"plain copy of an undeclared":  {[]func(*DB) error{storeSecret, removePlain}, true},
		"secret deleted":               {[]func(*DB) error{storeSecret, declareSecret, removePlain, undeclare, deleteSecret}, false},
		"moved to vault":               {[]func(*DB) error{vault(&VaultEnvRef{Path: "p", Key: "k"}), removePlain}, true},
		"vault reference removed":      {[]func(*DB) error{vault(&VaultEnvRef{Path: "p", Key: "k"}), removePlain, vault(nil)}, false},
		"moved to a database":          {[]func(*DB) error{database(&DatabaseEnvRef{Database: "d", Field: "url"}), removePlain}, true},
		"database reference removed":   {[]func(*DB) error{database(&DatabaseEnvRef{Database: "d", Field: "url"}), removePlain, database(nil)}, false},
		"reference removed, plain set": {[]func(*DB) error{vault(&VaultEnvRef{Path: "p", Key: "k"}), vault(nil)}, true},
	} {
		t.Run(label, func(t *testing.T) {
			db := openTestDB(t)
			seedEnvApp(t, db)
			for k, n := range map[string]string{"A": "from the vendor", "OTHER": "kept"} {
				if err := db.SaveVariableNote(ctx, "web", k, n); err != nil {
					t.Fatal(err)
				}
			}
			for i, step := range tc.steps {
				if err := step(db); err != nil {
					t.Fatalf("step %d: %v", i, err)
				}
			}
			got, err := db.ListVariableNotes(ctx, "web")
			if _, kept := got["A"]; err != nil || kept != tc.kept || got["OTHER"] != "kept" {
				t.Fatalf("notes = %v, %v, want A kept %v", got, err, tc.kept)
			}
		})
	}
}
