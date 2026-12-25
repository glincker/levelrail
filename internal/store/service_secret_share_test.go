package store

import (
	"context"
	"errors"
	"testing"
)

func seedShareApp(t *testing.T, db *DB, name string) {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: name, Image: "img:1", Port: 3000, SecretEnv: []SecretEnvRef{{Name: "API_KEY"}, {Name: "OTHER"}}}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, name, "p1"); err != nil {
		t.Fatal(err)
	}
	for _, ns := range []string{name, ProjectEnvSecretsKey("p1")} {
		if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO service_secrets (service_name, wrapped_dek) VALUES (?, x'00')`, ns); err != nil {
			t.Fatal(err)
		}
	}
	if err := saveSecretValue(ctx, db, name, "API_KEY", []byte("own-"+name)); err != nil {
		t.Fatal(err)
	}
}

func TestMoveSecretToShared(t *testing.T) {
	ctx := context.Background()
	hash := HashEnvValue("web", "API_KEY", "v")
	for name, tc := range map[string]struct {
		change    string
		live      string
		protected bool
		applied   string
		reason    string
		changed   bool
	}{
		"moves":                   {applied: hash, live: "rel-1"},
		"moves when protected":    {applied: hash, live: "rel-1", protected: true},
		"other change waiting":    {applied: "older", live: "rel-1", protected: true, reason: SecretSharePendingOpen},
		"rollout in flight":       {applied: hash, live: "rel-2", reason: SecretSharePendingOpen},
		"no proof when protected": {live: "rel-1", protected: true, reason: SecretSharePendingOpen},
		"settings being replaced": {change: `INSERT INTO released_settings (service_name, state, release, release_key, image, settings_hash, sealed, superseded, released_at)
			VALUES ('web', 'live', 'rel-1', 'img:1', 'img:1', 'h', x'00', 1, '2026-12-01T00:00:00Z')`, reason: SecretSharePendingOpen},
		"locked":                   {change: `UPDATE service_secret_values SET locked = 1 WHERE service_name = 'web'`, reason: SecretShareLocked},
		"used by builds":           {change: `UPDATE service_secret_values SET build_time = 1 WHERE service_name = 'web'`, reason: SecretShareBuildTime},
		"own expiry":               {change: `UPDATE service_secret_values SET expires_at = '2030-01-01T00:00:00Z' WHERE service_name = 'web'`, reason: SecretShareExpiry},
		"plain copy":               {change: `UPDATE desired_services SET env = '{"API_KEY":"x"}' WHERE name = 'web'`, reason: SecretSharePlainCopy},
		"kept out of previews":     {change: `INSERT INTO preview_env_excludes (service_name, key) VALUES ('web', 'API_KEY')`, reason: SecretShareNoPreview},
		"own value replaced":       {change: `UPDATE service_secret_values SET ciphertext = x'01' WHERE service_name = 'web'`, changed: true},
		"shared value replaced":    {change: `UPDATE service_secret_values SET ciphertext = x'01' WHERE service_name = 'project-env/p1'`, changed: true},
		"shared secret gone":       {change: `DELETE FROM project_env_vars`, changed: true},
		"app moved out of project": {change: `UPDATE desired_services SET project_id = NULL WHERE name = 'web'`, changed: true},
	} {
		t.Run(name, func(t *testing.T) {
			db := openTestDB(t)
			if err := db.SaveProject(ctx, Project{ID: "p1", Name: "shop", CreatedAt: "2026-12-01T00:00:00Z"}); err != nil {
				t.Fatal(err)
			}
			seedShareApp(t, db, "web")
			if err := db.CreateSharedSecret(ctx, SharedSecretProject, "p1", "API_KEY", []byte("shared")); err != nil {
				t.Fatal(err)
			}
			if err := db.CreateSharedSecret(ctx, SharedSecretProject, "p1", "API_KEY", []byte("again")); !errors.Is(err, ErrSharedKeyTaken) {
				t.Fatalf("second create = %v, want ErrSharedKeyTaken", err)
			}
			if tc.applied != "" {
				if err := db.SaveAppliedConfig(ctx, AppliedConfig{ServiceName: "web", Release: "rel-1",
					EnvHashes: map[string]string{"API_KEY": tc.applied, "OTHER": "waiting"},
					Fields:    map[string]string{AppliedFieldSecretKeys: "API_KEY,OTHER"}}); err != nil { //nolint:gosec // G101: field names, not values
					t.Fatal(err)
				}
			}
			if tc.change != "" {
				if _, err := db.ExecContext(ctx, tc.change); err != nil {
					t.Fatal(err)
				}
			}
			err := db.MoveSecretToShared(ctx, SecretShareMove{App: "web", Key: "API_KEY", Source: []byte("own-web"), SharedSource: []byte("shared"),
				Kind: SharedSecretProject, ScopeID: "p1", ProjectID: "p1", ValueHash: hash, LiveRelease: tc.live, Protected: tc.protected})

			var blocked *SecretShareBlockedError
			switch {
			case tc.changed:
				if !errors.Is(err, ErrSecretShareChanged) {
					t.Fatalf("err = %v, want ErrSecretShareChanged", err)
				}
			case tc.reason != "":
				if !errors.As(err, &blocked) || blocked.Reason != tc.reason {
					t.Fatalf("err = %v, want blocked by %s", err, tc.reason)
				}
			case err != nil:
				t.Fatal(err)
			}
			svc, gerr := db.GetDesiredService(ctx, "web")
			if gerr != nil {
				t.Fatal(gerr)
			}
			_, serr := db.GetSecretValue(ctx, "web", "API_KEY")
			if err != nil {
				if serr != nil || len(svc.SecretEnv) != 2 {
					t.Fatalf("a refused move changed the app: %v %+v", serr, svc.SecretEnv)
				}
				return
			}
			if !errors.Is(serr, ErrSecretValueNotFound) || len(svc.SecretEnv) != 1 || svc.SecretEnv[0].Name != "OTHER" || svc.EnvDirty {
				t.Fatalf("after the move: value %v, declared %+v, dirty %v", serr, svc.SecretEnv, svc.EnvDirty)
			}
			applied, aerr := db.GetAppliedConfig(ctx, "web")
			if aerr != nil || applied == nil {
				t.Fatalf("snapshot = %v, %v", applied, aerr)
			}
			// The other waiting change must still be told apart from the live app.
			if _, kept := applied.EnvHashes["API_KEY"]; kept || applied.EnvHashes["OTHER"] != "waiting" || applied.Fields[AppliedFieldSecretKeys] != "OTHER" {
				t.Fatalf("snapshot = %+v", applied)
			}
		})
	}
}

func TestReplaceSecretValueIf(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if err := db.SaveProject(ctx, Project{ID: "p1", Name: "shop", CreatedAt: "2026-12-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	seedShareApp(t, db, "web")
	if done, err := db.ReplaceSecretValueIf(ctx, "web", "API_KEY", []byte("stale"), []byte("new")); err != nil || done {
		t.Fatalf("stale source: %v, %v", done, err)
	}
	if done, err := db.ReplaceSecretValueIf(ctx, "web", "API_KEY", []byte("own-web"), []byte("new")); err != nil || !done {
		t.Fatalf("current source: %v, %v", done, err)
	}
	if err := db.SetSecretLocked(ctx, "web", "API_KEY", true); err != nil {
		t.Fatal(err)
	}
	if done, err := db.ReplaceSecretValueIf(ctx, "web", "API_KEY", []byte("new"), []byte("newer")); err != nil || done {
		t.Fatalf("locked: %v, %v", done, err)
	}
}

func TestDropSharedSecret_KeepsTheLastCopy(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if err := db.SaveProject(ctx, Project{ID: "p1", Name: "shop", CreatedAt: "2026-12-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	seedShareApp(t, db, "web")
	seedShareApp(t, db, "api")
	if err := db.CreateSharedSecret(ctx, SharedSecretProject, "p1", "API_KEY", []byte("shared")); err != nil {
		t.Fatal(err)
	}
	// Another run removed the copy of web, so only the shared one is left for it.
	if _, err := db.ExecContext(ctx, `DELETE FROM service_secret_values WHERE service_name = 'web'`); err != nil {
		t.Fatal(err)
	}
	if err := db.DropSharedSecret(ctx, SharedSecretProject, "p1", "API_KEY", []byte("shared"), []string{"api", "web"}); !errors.Is(err, ErrSecretShareChanged) {
		t.Fatalf("drop = %v, want ErrSecretShareChanged", err)
	}
	if got, err := db.GetSecretValue(ctx, ProjectEnvSecretsKey("p1"), "API_KEY"); err != nil || string(got) != "shared" {
		t.Fatalf("shared secret = %q, %v", got, err)
	}
	if err := db.DropSharedSecret(ctx, SharedSecretProject, "p1", "API_KEY", []byte("shared"), []string{"api"}); err != nil {
		t.Fatal(err)
	}
	if keys, err := db.ListProjectSecretEnvKeys(ctx, "p1"); err != nil || len(keys) != 0 {
		t.Fatalf("shared keys = %v, %v", keys, err)
	}
}

func TestMoveSecretToShared_ReleasedSettingsInTheSameStep(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if err := db.SaveProject(ctx, Project{ID: "p1", Name: "shop", CreatedAt: "2026-12-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	seedShareApp(t, db, "web")
	if err := db.CreateSharedSecret(ctx, SharedSecretProject, "p1", "API_KEY", []byte("shared")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO released_settings (service_name, state, release, release_key, image, settings_hash, sealed, released_at)
		VALUES ('web', 'live', 'rel-1', 'img:1', 'img:1', 'h', ?, '2026-12-01T00:00:00Z')`, []byte("now")); err != nil {
		t.Fatal(err)
	}
	m := SecretShareMove{App: "web", Key: "API_KEY", Source: []byte("own-web"), SharedSource: []byte("shared"),
		Kind: SharedSecretProject, ScopeID: "p1", ProjectID: "p1", LiveRelease: "rel-1", ReleasedFrom: []byte("older"), ReleasedTo: []byte("next")}
	for _, tc := range []struct {
		from   string
		want   error
		sealed string
		own    error
	}{
		{"older", ErrReleasedSettingsChanged, "now", nil},
		{"now", nil, "next", ErrSecretValueNotFound},
	} {
		m.ReleasedFrom = []byte(tc.from)
		if err := db.MoveSecretToShared(ctx, m); !errors.Is(err, tc.want) {
			t.Fatalf("move from %q = %v, want %v", tc.from, err, tc.want)
		}
		rec, err := db.GetReleasedRecord(ctx, "web")
		if err != nil || rec == nil || string(rec.Sealed) != tc.sealed {
			t.Fatalf("released settings after %q = %+v, %v", tc.from, rec, err)
		}
		if _, err := db.GetSecretValue(ctx, "web", "API_KEY"); !errors.Is(err, tc.own) {
			t.Fatalf("own copy after %q: %v, want %v", tc.from, err, tc.own)
		}
	}
}
