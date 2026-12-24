package deploy

import (
	"context"
	"reflect"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestRestoreSnapshot(t *testing.T) {
	current := store.DesiredService{
		Name: "web", Image: "app:v2", Port: 9090, Replicas: 3, Strategy: "rolling",
		Env:       map[string]string{"MODE": "new", "ADDED_LATER": "x", "KEEP": "same"},
		SecretEnv: []store.SecretEnvRef{{Name: "API_KEY"}},
		Domains:   []string{"app.example.com"},
		Health:    &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/new"}},
	}
	snap := store.DeployAttemptSnapshot{
		Env: []store.DeployAttemptEnvKey{
			{Key: "MODE", Kind: store.DeployAttemptEnvKindLiteral, Value: "old"},
			{Key: "KEEP", Kind: store.DeployAttemptEnvKindLiteral, Value: "same"},
			{Key: "API_KEY", Kind: store.DeployAttemptEnvKindSecret},
		},
		Port: 8080, Replicas: 2, Strategy: "blue-green",
		Health:  &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/old"}},
		Domains: []string{"old.example.com"},
	}

	got := RestoreSnapshot(current, snap, nil)
	wantEnv := map[string]string{"MODE": "old", "KEEP": "same"}
	if !reflect.DeepEqual(got.Env, wantEnv) {
		t.Errorf("Env = %v, want %v", got.Env, wantEnv)
	}
	if got.Port != 8080 || got.Replicas != 2 || got.Strategy != "blue-green" || got.Health.Readiness.Path != "/old" {
		t.Errorf("restored config = port %d replicas %d strategy %q health %+v", got.Port, got.Replicas, got.Strategy, got.Health.Readiness)
	}
	if !reflect.DeepEqual(got.Domains, current.Domains) || len(got.SecretEnv) != 1 {
		t.Errorf("domains or secret refs changed: %+v %+v", got.Domains, got.SecretEnv)
	}
	if current.Env["MODE"] != "new" {
		t.Error("RestoreSnapshot mutated its input")
	}
}

func TestRestoreSnapshot_EmptySnapshotIsNoop(t *testing.T) {
	current := store.DesiredService{Name: "web", Env: map[string]string{"A": "1"}, Port: 80}
	if got := RestoreSnapshot(current, store.DeployAttemptSnapshot{}, nil); !reflect.DeepEqual(got, current) {
		t.Errorf("RestoreSnapshot(empty) = %+v, want unchanged", got)
	}
}

func TestRollbackRef(t *testing.T) {
	pin := &store.RollbackPin{PinRef: "x-rollback/web:dep_1"}
	tests := []struct {
		name     string
		target   store.DeployAttempt
		pin      *store.RollbackPin
		wantRef  string
		wantSafe bool
	}{
		{"registry digest wins", store.DeployAttempt{Image: "reg/app:v1", ImageDigest: "sha256:abc", DigestReason: store.DigestReasonResolved}, pin, "reg/app:v1@sha256:abc", true},
		{"local build uses pin", store.DeployAttempt{Image: "app:v1", ImageDigest: "sha256:abc", DigestReason: store.DigestReasonLocalBuild}, pin, pin.PinRef, true},
		{"nothing pinned falls back to tag", store.DeployAttempt{Image: "app:v1"}, nil, "app:v1", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ref, safe := RollbackRef(tt.target, tt.pin)
			if ref != tt.wantRef || safe != tt.wantSafe {
				t.Errorf("RollbackRef() = (%q, %v), want (%q, %v)", ref, safe, tt.wantRef, tt.wantSafe)
			}
		})
	}
}

func TestRestoreSnapshot_KeyMadeSecretStaysSecret(t *testing.T) {
	current := store.DesiredService{
		Name: "web", Env: map[string]string{"MODE": "new"},
		SecretEnv: []store.SecretEnvRef{{Name: "TOKEN"}},
		VaultEnv:  map[string]store.VaultEnvRef{"DB_PASS": {Path: "kv/app", Key: "pass"}},
	}
	snap := store.DeployAttemptSnapshot{Port: 80, Env: []store.DeployAttemptEnvKey{
		{Key: "MODE", Kind: store.DeployAttemptEnvKindLiteral, Value: "old"},
		{Key: "TOKEN", Kind: store.DeployAttemptEnvKindLiteral, Value: "plain-token"},
		{Key: "DB_PASS", Kind: store.DeployAttemptEnvKindLiteral, Value: "plain-pass"},
	}}
	got := RestoreSnapshot(current, snap, nil)
	if want := map[string]string{"MODE": "old"}; !reflect.DeepEqual(got.Env, want) {
		t.Errorf("Env has %d keys, want only MODE restored", len(got.Env))
	}
	if !reflect.DeepEqual(got.SecretEnv, current.SecretEnv) || !reflect.DeepEqual(got.VaultEnv, current.VaultEnv) {
		t.Error("secret bindings changed, want the current ones kept")
	}
}

func TestRestoreSnapshot_SkipsKeysNowSharedOrDatabase(t *testing.T) {
	ctx := context.Background()
	db := openCASStore(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const at = "2026-01-01T00:00:00Z"
	must(db.SaveOrganization(ctx, store.Organization{ID: "o", Name: "acme", CreatedAt: at}))
	must(db.SaveProject(ctx, store.Project{ID: "p", Name: "shop", CreatedAt: at}))
	must(db.SetProjectOrganization(ctx, "p", "o"))
	must(db.SaveEnvironment(ctx, store.Environment{ID: "e", ProjectID: "p", Name: "prod", CreatedAt: at}))
	must(db.SetOrganizationSecretEnvVar(ctx, "o", "ORG_KEY"))
	must(db.SetProjectSecretEnvVar(ctx, "p", "PROJ_KEY"))
	must(db.SetProjectSecretEnvVar(ctx, "p", "OWN"))
	must(db.SetEnvironmentSecretEnvVar(ctx, "e", "ENV_KEY"))
	current := store.DesiredService{
		Name: "web", ProjectID: "p", EnvironmentID: "e", Env: map[string]string{"OWN": "new"},
		DatabaseEnv:        map[string]store.DatabaseEnvRef{"DB_URL": {}},
		DatabaseAttachment: &store.DatabaseAttachment{EnvVar: "ATTACHED_URL"},
	}
	var snap store.DeployAttemptSnapshot
	for _, k := range []string{"ORG_KEY", "PROJ_KEY", "ENV_KEY", "DB_URL", "ATTACHED_URL", "OWN", "MODE"} {
		snap.Env = append(snap.Env, store.DeployAttemptEnvKey{Key: k, Kind: store.DeployAttemptEnvKindLiteral, Value: "old"})
	}
	shared, err := SharedSecretKeys(ctx, db, current)
	must(err)
	got := RestoreSnapshot(current, snap, shared)
	if want := map[string]string{"OWN": "old", "MODE": "old"}; !reflect.DeepEqual(got.Env, want) {
		t.Errorf("Env = %v, want %v", got.Env, want)
	}
}
