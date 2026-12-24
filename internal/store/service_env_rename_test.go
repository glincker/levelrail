package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func seedRenameSecret(t *testing.T, db *DB) EnvPlan {
	t.Helper()
	seedEnvApp(t, db)
	ctx := context.Background()
	if err := db.SaveSecretValue(ctx, "web", "TOKEN", []byte("sealed")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SetServiceSecretEnvDeclared(ctx, "web", "TOKEN", true); err != nil {
		t.Fatal(err)
	}
	return EnvPlan{
		Rename: map[string]string{"TOKEN": "NEW_TOKEN"}, SecretSet: map[string][]byte{"NEW_TOKEN": []byte("resealed")},
		SecretDelete: []string{"TOKEN"}, RenameSource: map[string][]byte{"TOKEN": []byte("sealed")}, OverwriteLocked: true,
	}
}

func assertRenameRefused(t *testing.T, db *DB, plan EnvPlan, want error) {
	t.Helper()
	for _, dry := range []bool{true, false} {
		plan.DryRun = dry
		if _, err := db.ApplyEnvPlan(context.Background(), "web", plan); !errors.Is(err, want) {
			t.Fatalf("dry run %v: err = %v, want %v", dry, err, want)
		}
	}
	if ok, _ := db.HasSecretValue(context.Background(), "web", "TOKEN"); !ok {
		t.Fatal("refused rename removed the secret")
	}
}

func TestEnvRename_BrokerRouteRefused(t *testing.T) {
	for label, b := range map[string]AppBroker{
		"secret is the old name":  {SecretName: "TOKEN"},
		"key env is the old name": {SecretName: "OTHER", KeyEnv: "TOKEN"},
		"secret is the new name":  {SecretName: "NEW_TOKEN"},
		"key env is the new name": {SecretName: "OTHER", KeyEnv: "NEW_TOKEN"},
	} {
		t.Run(label, func(t *testing.T) {
			db := openTestDB(t)
			plan := seedRenameSecret(t, db)
			b.App, b.Name, b.Upstream, b.Header = "web", "api", "https://api.example.com", "Authorization"
			if err := db.UpsertAppBroker(context.Background(), b, time.Now()); err != nil {
				t.Fatal(err)
			}
			assertRenameRefused(t, db, plan, ErrEnvRenameBrokered)
		})
	}
}

func TestEnvRename_StoredTargetRefused(t *testing.T) {
	db := openTestDB(t)
	plan := seedRenameSecret(t, db)
	if err := db.SaveSecretValue(context.Background(), "web", "NEW_TOKEN", []byte("kept")); err != nil {
		t.Fatal(err)
	}
	assertRenameRefused(t, db, plan, ErrEnvRenameTargetStored)
	if got, err := db.GetSecretValue(context.Background(), "web", "NEW_TOKEN"); err != nil || string(got) != "kept" {
		t.Fatalf("stored value under the new name = %q, %v", got, err)
	}
}

func TestEnvRename_ChangedSourceRefused(t *testing.T) {
	db := openTestDB(t)
	plan := seedRenameSecret(t, db)
	if err := db.SaveSecretValue(context.Background(), "web", "TOKEN", []byte("rotated")); err != nil {
		t.Fatal(err)
	}
	assertRenameRefused(t, db, plan, ErrEnvRenameSourceChanged)
}

func TestEnvRename_KeepsSensitiveMarkOnOldName(t *testing.T) {
	db := openTestDB(t)
	seedEnvApp(t, db)
	ctx := context.Background()
	if err := db.SaveAppEnvSettings(ctx, AppEnvSettings{AppName: "web", SensitiveOverrides: map[string]bool{"A": true, "SHOWN": false}}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ApplyEnvPlan(ctx, "web", EnvPlan{
		Rename: map[string]string{"A": "B2"}, Set: map[string]string{"B2": "1"}, Unset: []string{"A"}, Sensitive: map[string]bool{"B2": true},
	}); err != nil {
		t.Fatal(err)
	}
	s, err := db.GetAppEnvSettings(ctx, "web")
	if err != nil || !s.SensitiveOverrides["A"] || !s.SensitiveOverrides["B2"] {
		t.Fatalf("overrides = %v, %v", s.SensitiveOverrides, err)
	}
}

func TestEnvRename_RotationInProgressRefused(t *testing.T) {
	expiry := time.Now().Add(time.Hour)
	for label, tc := range map[string]struct {
		policy SecretRotationPolicy
		want   error
	}{
		"restart pending without a grace window": {SecretRotationPolicy{EnvKey: "TOKEN", State: SecretRotationPending}, ErrEnvRenameRotating},
		"grace window open":                      {SecretRotationPolicy{EnvKey: "TOKEN", State: SecretRotationIdle, PreviousExpiresAt: expiry}, ErrEnvRenameRotating},
		"idle":                                   {SecretRotationPolicy{EnvKey: "TOKEN", State: SecretRotationIdle}, nil},
	} {
		t.Run(label, func(t *testing.T) {
			db := openTestDB(t)
			plan := seedRenameSecret(t, db)
			seedRotation(t, db, tc.policy)
			if tc.want != nil {
				assertRenameRefused(t, db, plan, tc.want)
				return
			}
			if _, err := db.ApplyEnvPlan(context.Background(), "web", plan); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestEnvRename_GraceCopyRefused(t *testing.T) {
	ctx := context.Background()
	for label, open := range map[string]bool{"window open": true, "no window": false} {
		t.Run(label, func(t *testing.T) {
			db := openTestDB(t)
			seedRenameSecret(t, db)
			if err := db.SaveSecretValue(ctx, "web", "TOKEN_PREVIOUS", []byte("old")); err != nil {
				t.Fatal(err)
			}
			p := SecretRotationPolicy{EnvKey: "TOKEN", State: SecretRotationIdle}
			if open {
				p.PreviousExpiresAt = time.Now().Add(time.Hour)
			}
			seedRotation(t, db, p)
			plan := EnvPlan{
				Rename: map[string]string{"TOKEN_PREVIOUS": "KEPT"}, SecretSet: map[string][]byte{"KEPT": []byte("resealed")},
				SecretDelete: []string{"TOKEN_PREVIOUS"}, RenameSource: map[string][]byte{"TOKEN_PREVIOUS": []byte("old")},
			}
			if open {
				assertRenameRefused(t, db, plan, ErrEnvRenameRotating)
			} else if _, err := db.ApplyEnvPlan(ctx, "web", plan); err != nil {
				t.Fatal(err)
			}
			if ok, _ := db.HasSecretValue(ctx, "web", "TOKEN_PREVIOUS"); ok != open {
				t.Fatalf("grace copy present = %v, want %v", ok, open)
			}
		})
	}
}

func seedRotation(t *testing.T, db *DB, p SecretRotationPolicy) {
	t.Helper()
	p.ServiceName, p.IntervalDays = "web", 30
	if err := db.UpsertSecretRotationPolicy(context.Background(), p, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSecretRotationProgress(context.Background(), p, time.Now()); err != nil {
		t.Fatal(err)
	}
}
