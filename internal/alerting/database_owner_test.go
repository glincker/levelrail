package alerting

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type fakeDatabaseOwners struct {
	apps      map[string]store.DesiredService
	databases map[string]bool
	err       error
}

func (f fakeDatabaseOwners) GetDesiredService(_ context.Context, name string) (*store.DesiredService, error) {
	if f.err != nil {
		return nil, f.err
	}
	svc, ok := f.apps[name]
	if !ok {
		return nil, store.ErrServiceNotFound
	}
	return &svc, nil
}

func (f fakeDatabaseOwners) GetDesiredDatabase(_ context.Context, name string) (*store.DesiredDatabase, error) {
	if !f.databases[name] {
		return nil, store.ErrDatabaseNotFound
	}
	return &store.DesiredDatabase{Name: name}, nil
}

func TestRetireOrphanDatabaseRule(t *testing.T) {
	t.Parallel()
	linked := store.DesiredService{Name: "web", DatabaseEnv: map[string]store.DatabaseEnvRef{"URL": {Database: "main", Field: "url"}}}
	apps := map[string]store.DesiredService{"web": linked}
	dbs := map[string]bool{"main": true}
	tests := []struct {
		name    string
		app     string
		owners  fakeDatabaseOwners
		retired bool
		wantErr bool
	}{
		{"linked", "web", fakeDatabaseOwners{apps: apps, databases: dbs}, false, false},
		{"unlinked", "web", fakeDatabaseOwners{apps: map[string]store.DesiredService{"web": {Name: "web"}}, databases: dbs}, true, false},
		{"app deleted", "web", fakeDatabaseOwners{databases: dbs}, true, false},
		{"database deleted", "web", fakeDatabaseOwners{apps: apps}, true, false},
		{"row without owner", "", fakeDatabaseOwners{apps: apps, databases: dbs}, true, false},
		{"lookup fails", "web", fakeDatabaseOwners{err: errors.New("busy")}, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := Rule{ID: "r1", ResourceID: "database:main", OwnerApp: tt.app, Kind: KindThreshold, Enabled: true}
			rules := &memRules{saved: r}
			e := &Engine{rules: rules, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
			e.SetDatabaseOwners(tt.owners, rules)
			retired, err := e.retireOrphanDatabaseRule(context.Background(), r, time.Now())
			if retired != tt.retired || (err != nil) != tt.wantErr {
				t.Fatalf("retired = %v, err = %v", retired, err)
			}
			if rules.saved.Enabled == tt.retired || (rules.saved.Labels[LabelDisabledReason] != "") != tt.retired {
				t.Errorf("rule = %+v", rules.saved)
			}
		})
	}
}

func TestDatabaseRuleRoutesToOwnerApp(t *testing.T) {
	t.Parallel()
	r := Rule{ResourceID: "database:main", OwnerApp: "web"}
	if got := r.subjectResource(); got != "service:web" {
		t.Errorf("subjectResource = %q", got)
	}
}
