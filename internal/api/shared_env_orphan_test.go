package api

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestSaveSharedSecretErasesOnlyItsOwnUnmarkedValue(t *testing.T) {
	ctx := context.Background()
	errMark := errors.New("mark failed")
	for _, tc := range []struct {
		name               string
		ownerGone, marked  bool
		wantKeys, wantDEKs int
	}{
		{name: "owner deleted in between", ownerGone: true},
		{name: "mark fails for a new key", wantKeys: 1, wantDEKs: 1},
		{name: "mark fails for a live key", marked: true, wantKeys: 2, wantDEKs: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, mgr, _, _ := newSharedRotationRig(t, "")
			if err := db.SaveProject(ctx, store.Project{ID: "p1", Name: "shop", CreatedAt: "2026-08-16T00:00:00Z"}); err != nil {
				t.Fatal(err)
			}
			scope := rt.projectEnvSecretScope()
			if err := rt.saveSharedSecret(ctx, scope, "p1", "OTHER", "keep"); err != nil {
				t.Fatal(err)
			}
			if tc.marked {
				if err := rt.saveSharedSecret(ctx, scope, "p1", "TOKEN", "old"); err != nil {
					t.Fatal(err)
				}
			}
			mark := scope.markSecret
			scope.markSecret = func(ctx context.Context, id, key string) error {
				if !tc.ownerGone {
					return errMark
				}
				if err := db.DeleteProject(ctx, id); err != nil {
					t.Fatal(err)
				}
				// The value sealed by a request that raced the delete lands after it.
				if err := mgr.SetValue(ctx, scope.namespace(id), key, "new"); err != nil {
					t.Fatal(err)
				}
				return mark(ctx, id, key)
			}
			if err := rt.saveSharedSecret(ctx, scope, "p1", "TOKEN", "new"); err == nil {
				t.Fatal("a failed mark must be reported")
			}
			ns := store.ProjectEnvSecretsKey("p1")
			keys, err := mgr.ListKeys(ctx, ns)
			if err != nil || len(keys) != tc.wantKeys {
				t.Errorf("keys = %+v %v, want %d", keys, err, tc.wantKeys)
			}
			var deks int
			if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM service_secrets WHERE service_name = ?`, ns).Scan(&deks); err != nil || deks != tc.wantDEKs {
				t.Errorf("data keys = %d %v, want %d", deks, err, tc.wantDEKs)
			}
			if !tc.ownerGone {
				if v, err := mgr.Resolve(ctx, ns, "OTHER"); err != nil || v != "keep" {
					t.Errorf("other key = %q %v", v, err)
				}
			}
		})
	}
}
