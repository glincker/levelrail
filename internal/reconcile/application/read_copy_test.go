package application

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

type fakeReadCopies struct {
	copyUp, active bool
	loginErr       error
}

func (f fakeReadCopies) ReadEndpoint(context.Context, string, string) (string, int, bool, error) {
	return "10.181.0.9", 25000, f.copyUp, nil
}

func (f fakeReadCopies) ReadLogin(context.Context, string) (string, string, bool, error) {
	return "lr_read", "test-only-read", f.active, f.loginErr
}

func TestResolveReadURLNeverCarriesTheOwnerWithCopies(t *testing.T) {
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	dbStore := &fakeDatabaseStore{databases: map[string]store.DesiredDatabase{"main": {Name: "main", Engine: store.EnginePostgres}}}
	for _, tt := range []struct {
		name   string
		copies fakeReadCopies
		want   string
	}{
		{"healthy copy", fakeReadCopies{copyUp: true, active: true}, "lr_read:test-only-read@10.181.0.9:25000/main"},
		{"fallback to the primary", fakeReadCopies{active: true}, "lr_read:test-only-read@db-main:5432/main"},
		{"no copy", fakeReadCopies{}, "main:test-only-owner@db-main:5432/main"},
		{"login not ready", fakeReadCopies{loginErr: errors.New("not ready")}, ""},
	} {
		c, _ := newDatabaseEnvController(desired, dbStore, map[string]string{"main/" + database.PostgresPasswordEnvKey: "test-only-owner"})
		c.meshDB = &MeshDatabaseConfig{Copies: tt.copies}
		got, err := c.resolveEnvRef(context.Background(), desired, "main", "read_url", "")
		if tt.want == "" {
			if err == nil || got != "" {
				t.Errorf("%s: got a value without the read login, err %v", tt.name, err)
			}
			continue
		}
		if err != nil || !strings.Contains(got, tt.want) {
			t.Errorf("%s: err %v, wrong login or address", tt.name, err)
		}
	}
}
