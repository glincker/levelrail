package application

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// movingProjectEnv gets the shared secret only after the first read, like a move during a container start.
type movingProjectEnv struct{ reads int }

func (m *movingProjectEnv) ListProjectEnvVars(context.Context, string) (map[string]string, error) {
	m.reads++
	if m.reads == 1 {
		return map[string]string{}, nil
	}
	return map[string]string{"API_KEY": "shared-value"}, nil
}

func TestResolveEnv_SecretMovedToSharedMeanwhile(t *testing.T) {
	declared := []store.SecretEnvRef{{Name: "API_KEY"}}
	for name, tc := range map[string]struct {
		now   []store.SecretEnvRef
		reads int
		want  string
	}{
		"moved":                 {reads: 2, want: "shared-value"},
		"declared, never given": {now: declared, reads: 1},
	} {
		t.Run(name, func(t *testing.T) {
			shared := &movingProjectEnv{}
			c := New("web", &fakeStore{svc: &store.DesiredService{Name: "web", ProjectID: "p1", SecretEnv: tc.now}}, newFakeRuntime(0),
				WithProjectEnv(shared), WithSecretResolver(ReleasedSecrets{Inner: newFakeSecretResolver(nil)}))
			desired := &store.DesiredService{Name: "web", ProjectID: "p1", SecretEnv: declared}
			capture := store.ReleasedSettingsOf(*desired)
			ctx := withReleasedScope(context.Background(), &releasedScope{service: "web", capture: &capture})
			env, err := c.resolveEnv(ctx, desired)
			if err != nil {
				t.Fatal(err)
			}
			if env["API_KEY"] != tc.want || shared.reads != tc.reads {
				t.Errorf("API_KEY = %q after %d reads, want %q after %d", env["API_KEY"], shared.reads, tc.want, tc.reads)
			}
			if len(capture.SecretEnv) != len(tc.now) || len(capture.Unset) != len(tc.now) {
				t.Errorf("kept copy = %+v without a value for %v", capture.SecretEnv, capture.Unset)
			}
		})
	}
}

// The saved app no longer declares the key, but this start is on the settings of the last release.
func TestResolveEnv_ReleasedSettingsIgnoreSavedNames(t *testing.T) {
	released := store.ReleasedSettings{
		SecretEnv: []store.SecretEnvRef{{Name: "API_KEY"}, {Name: "TOKEN"}}, Unset: []string{"API_KEY"},
		Secrets: map[string]string{"TOKEN": "released-token"},
		Tiers:   map[string]map[string]string{store.ReleasedTierProject: {"REGION": "released"}},
	}
	shared := &movingProjectEnv{reads: 1}
	c := New("web", &fakeStore{err: errors.New("the saved app must not be read")}, newFakeRuntime(0),
		WithProjectEnv(shared), WithSecretResolver(ReleasedSecrets{Inner: newFakeSecretResolver(nil)}))
	desired := released.Overlay(store.DesiredService{Name: "web", ProjectID: "p1"})
	env, err := c.resolveEnv(withReleasedScope(context.Background(), &releasedScope{service: "web", view: &released}), &desired)
	if err != nil {
		t.Fatal(err)
	}
	if _, set := env["API_KEY"]; set || env["TOKEN"] != "released-token" || env["REGION"] != "released" || shared.reads != 1 || len(desired.SecretEnv) != 2 {
		t.Errorf("env has %d keys after %d reads, want the released settings only", len(env), shared.reads)
	}
}

// A container recreated from the copy is confirmed only after its secret moved to a shared one.
func TestConfirmApplied_RecreatedDuringAMove(t *testing.T) {
	for name, move := range map[string]bool{"moved meanwhile": true, "nothing moved": false} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			r := newReleasedRig(t, true, true)
			r.save(t, "old", map[string]string{"A": "1"})
			if err := r.db.SaveProject(ctx, store.Project{ID: "p1", Name: "shop", CreatedAt: "2026-12-01T00:00:00Z"}); err != nil {
				t.Fatal(err)
			}
			if err := r.db.UpdateServiceProject(ctx, "web", "p1"); err != nil {
				t.Fatal(err)
			}
			saved, err := r.db.GetDesiredService(ctx, "web")
			if err != nil {
				t.Fatal(err)
			}
			release := r.rt.names()[0]
			viewCtx, desired, err := r.c.withReleased(ctx, saved)
			if err != nil || releasedViewOf(viewCtx) == nil {
				t.Fatalf("no start on released settings: %v", err)
			}
			snap, err := r.c.releaseSnapshot(viewCtx, release, desired)
			if err != nil || snap == nil || snap.EnvHashes["TOKEN"] == "" {
				t.Fatalf("snapshot = %+v, %v", snap, err)
			}
			// Stands for a value the platform rotated in the copy, which the recreated container runs.
			snap.EnvHashes["A"] = "newer"
			r.c.holdApplied(release, snap)
			if move {
				own, err := r.db.GetSecretValue(ctx, "web", "TOKEN")
				if err != nil {
					t.Fatal(err)
				}
				shared, err := r.sm.SealValue(ctx, store.ProjectEnvSecretsKey("p1"), "TOKEN", "old")
				if err != nil {
					t.Fatal(err)
				}
				if err := r.db.CreateSharedSecret(ctx, store.SharedSecretProject, "p1", "TOKEN", shared); err != nil {
					t.Fatal(err)
				}
				if err := r.db.MoveSecretToShared(ctx, store.SecretShareMove{App: "web", Key: "TOKEN", Source: own, SharedSource: shared,
					Kind: store.SharedSecretProject, ScopeID: "p1", ProjectID: "p1", EnvironmentID: saved.EnvironmentID,
					ValueHash: store.HashEnvValue("web", "TOKEN", "old"), LiveRelease: release, Protected: true}); err != nil {
					t.Fatal(err)
				}
			}
			r.c.confirmApplied(ctx, release, desired)
			got, err := r.db.GetAppliedConfig(ctx, "web")
			if err != nil || got == nil {
				t.Fatalf("applied = %v, %v", got, err)
			}
			if _, listed := got.EnvHashes["TOKEN"]; listed == move || (got.EnvHashes["A"] == "newer") == move {
				t.Errorf("applied keys = %v", got.EnvHashes)
			}
		})
	}
}
