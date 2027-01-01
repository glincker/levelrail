package store

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// Deleting an owner erases exactly its own shared secrets, value and data key alike.
func TestDeleteOwnerErasesOnlyItsSharedSecrets(t *testing.T) {
	const at = "2026-12-01T00:00:00Z"
	// IDs share prefixes and repeat across kinds, so a loose match would take a neighbor's secrets.
	all := []string{
		"web",
		OrganizationEnvSecretsKey("a"), OrganizationEnvSecretsKey("a1"),
		ProjectEnvSecretsKey("a"), ProjectEnvSecretsKey("a1"),
		EnvironmentEnvSecretsKey("a"), EnvironmentEnvSecretsKey("a1"), EnvironmentEnvSecretsKey("b"),
	}
	for name, tc := range map[string]struct {
		del     func(context.Context, *DB) error
		wantErr error
		gone    []string
	}{
		"environment": {
			del:  func(ctx context.Context, db *DB) error { return db.DeleteEnvironment(ctx, "a") },
			gone: []string{EnvironmentEnvSecretsKey("a")},
		},
		"project with its environments": {
			del:  func(ctx context.Context, db *DB) error { return db.DeleteProject(ctx, "a") },
			gone: []string{ProjectEnvSecretsKey("a"), EnvironmentEnvSecretsKey("a"), EnvironmentEnvSecretsKey("a1")},
		},
		"organization keeps its projects": {
			del:  func(ctx context.Context, db *DB) error { return db.DeleteOrganization(ctx, "a") },
			gone: []string{OrganizationEnvSecretsKey("a")},
		},
		"missing environment": {
			del:     func(ctx context.Context, db *DB) error { return db.DeleteEnvironment(ctx, "none") },
			wantErr: ErrEnvironmentNotFound,
		},
		"missing project": {
			del:     func(ctx context.Context, db *DB) error { return db.DeleteProject(ctx, "none") },
			wantErr: ErrProjectNotFound,
		},
		"missing organization": {
			del:     func(ctx context.Context, db *DB) error { return db.DeleteOrganization(ctx, "none") },
			wantErr: ErrOrganizationNotFound,
		},
	} {
		t.Run(name, func(t *testing.T) {
			db := openTestDB(t)
			ctx := context.Background()
			for _, id := range []string{"a", "a1"} {
				if err := db.SaveOrganization(ctx, Organization{ID: id, Name: "org " + id, CreatedAt: at}); err != nil {
					t.Fatal(err)
				}
				if err := db.SaveProject(ctx, Project{ID: id, Name: "project " + id, CreatedAt: at}); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := db.ExecContext(ctx, `UPDATE projects SET org_id = 'a' WHERE id = 'a'`); err != nil {
				t.Fatal(err)
			}
			for id, project := range map[string]string{"a": "a", "a1": "a", "b": "a1"} {
				if err := db.SaveEnvironment(ctx, Environment{ID: id, ProjectID: project, Name: "env " + id, CreatedAt: at}); err != nil {
					t.Fatal(err)
				}
			}
			for _, ns := range all {
				if err := db.SaveServiceDEK(ctx, ns, []byte("dek")); err != nil {
					t.Fatal(err)
				}
				if err := db.SaveSecretValue(ctx, ns, "TOKEN", []byte("sealed")); err != nil {
					t.Fatal(err)
				}
			}

			if err := tc.del(ctx, db); !errors.Is(err, tc.wantErr) {
				t.Fatalf("delete error = %v, want %v", err, tc.wantErr)
			}

			for _, ns := range all {
				var wantValue, wantDEK error
				if slices.Contains(tc.gone, ns) {
					wantValue, wantDEK = ErrSecretValueNotFound, ErrServiceDEKNotFound
				}
				if _, err := db.GetSecretValue(ctx, ns, "TOKEN"); !errors.Is(err, wantValue) {
					t.Errorf("%s value error = %v, want %v", ns, err, wantValue)
				}
				if _, err := db.GetServiceDEK(ctx, ns); !errors.Is(err, wantDEK) {
					t.Errorf("%s data key error = %v, want %v", ns, err, wantDEK)
				}
			}
		})
	}
}
