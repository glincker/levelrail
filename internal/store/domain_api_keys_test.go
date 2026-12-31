package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDomainAPIKeys_LimitScopeAndRelease(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	if err := db.SetDomainKeyGate(ctx, DomainKeyGate{Domain: "a.example.com", Enabled: true, HeaderName: "X-API-Key", UpdatedAt: now}); err == nil {
		t.Fatal("gate accepted for a domain no app owns")
	}
	svc := DesiredService{Name: "web", Image: "nginx", Port: 80, Domains: []string{"a.example.com"}}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDomainKeyGate(ctx, DomainKeyGate{Domain: "a.example.com", Enabled: true, HeaderName: "X-API-Key", UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	key := DomainAPIKey{ID: "k1", Domain: "a.example.com", Name: "one", KeyHash: "h1", KeyPrefix: "ak_1", CreatedAt: now}
	if err := db.CreateDomainAPIKey(ctx, key, 1); err != nil {
		t.Fatal(err)
	}
	second := key
	second.ID, second.KeyHash = "k2", "h2"
	if err := db.CreateDomainAPIKey(ctx, second, 1); !errors.Is(err, ErrDomainAPIKeyLimit) {
		t.Fatalf("over limit = %v", err)
	}
	expired := now.Add(time.Hour)
	later := key
	later.ID, later.KeyHash, later.CreatedAt = "k3", "h3", now.Add(2*time.Hour)
	if _, err := db.ExecContext(ctx, `UPDATE domain_api_keys SET expires_at = ? WHERE id = 'k1'`, formatTime(expired)); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateDomainAPIKey(ctx, later, 1); err != nil {
		t.Fatalf("an expired key must not count against the limit: %v", err)
	}
	if _, err := db.FindDomainAPIKey(ctx, "b.example.com", "h1"); !errors.Is(err, ErrDomainAPIKeyNotFound) {
		t.Fatalf("key found on another domain: %v", err)
	}
	usage := []DomainAPIKeyUsage{{KeyID: "k1", Day: "2026-05-01", Allowed: 2, Limited: 1}}
	for range 2 {
		if err := db.RecordDomainAPIKeyUsage(ctx, usage, map[string]time.Time{"k1": now}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.ListDomainAPIKeyUsage(ctx, "k1", "2026-05-01")
	if err != nil || len(got) != 1 || got[0].Allowed != 4 || got[0].Limited != 2 {
		t.Fatalf("usage = %+v, %v", got, err)
	}
	svc.Domains = nil
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	keys, _ := db.ListDomainAPIKeys(ctx, "a.example.com")
	gates, _ := db.ListDomainKeyGates(ctx)
	left, _ := db.ListDomainAPIKeyUsage(ctx, "k1", "")
	if len(keys)+len(gates)+len(left) != 0 {
		t.Fatalf("removing the domain left keys=%v gates=%v usage=%v", keys, gates, left)
	}
}

func TestDomainAPIKeys_RevokedOnMoveToAnotherTeam(t *testing.T) {
	const host = "a.example.com"
	park := func(ctx context.Context, db *DB) error {
		if err := db.ParkServiceDomain(ctx, "web", host, "admin", ""); err != nil {
			return err
		}
		// Only a root user can hand a just released domain to another team.
		return db.AttachParkedDomain(WithDomainClaimCaller(ctx, func() bool { return true }, ""), host, "api")
	}
	move := func(ctx context.Context, db *DB) error { return db.MoveServiceDomain(ctx, host, "web", "api") }
	moveApp := func(ctx context.Context, db *DB) error { return db.UpdateServiceProject(ctx, "web", "proj_dest") }
	save := func(ctx context.Context, db *DB) error {
		if _, err := db.ExecContext(ctx, `UPDATE desired_services SET project_id = 'proj_dest' WHERE name = 'web'`); err != nil {
			return err
		}
		return db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{host}})
	}
	moveProject := func(ctx context.Context, db *DB) error {
		if _, err := db.ExecContext(ctx, `UPDATE desired_services SET project_id = 'proj_dest' WHERE name = 'web'`); err != nil {
			return err
		}
		_, err := db.MoveProjectTeam(ctx, ProjectMove{ProjectID: "proj_dest", OrgID: "org_c", EventIDs: [2]string{"tev_1", "tev_2"}})
		return err
	}
	for _, tc := range []struct {
		name      string
		run       func(context.Context, *DB) error
		otherTeam bool
	}{
		{"move, same team", move, false},
		{"move, other team", move, true},
		{"park and attach, other team", park, true},
		{"app changes project, same team", moveApp, false},
		{"app changes project, other team", moveApp, true},
		{"app save, other team", save, true},
		{"project moves team", moveProject, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, ctx := seedParkedSettings(t)
			// proj_dest starts on web's team unless the case needs another one.
			destTeam := DefaultTeamID
			queries := []string{
				`INSERT INTO organizations (id, name, created_at) VALUES ('org_b', 'team-b', '2026-01-01T00:00:00Z')`,
				`INSERT INTO organizations (id, name, created_at) VALUES ('org_c', 'team-c', '2026-01-01T00:00:00Z')`,
				`INSERT INTO projects (id, name, created_at, org_id) VALUES ('proj_b', 'proj-b', '2026-01-01T00:00:00Z', 'org_b')`,
			}
			if tc.otherTeam {
				destTeam = "org_b"
				queries = append(queries, `UPDATE desired_services SET project_id = 'proj_b' WHERE name = 'api'`)
			}
			queries = append(queries, `INSERT INTO projects (id, name, created_at, org_id) VALUES ('proj_dest', 'proj-dest', '2026-01-01T00:00:00Z', '`+destTeam+`')`)
			for _, q := range queries {
				if _, err := db.ExecContext(ctx, q); err != nil {
					t.Fatal(err)
				}
			}
			if err := tc.run(ctx, db); err != nil {
				t.Fatal(err)
			}
			g, found, err := db.GetDomainKeyGate(ctx, host)
			if err != nil || !found || !g.Enabled {
				t.Fatalf("gate = %+v, %v, %v; want it kept", g, found, err)
			}
			k, err := db.GetDomainAPIKey(ctx, host, "k1")
			if err != nil {
				t.Fatal(err)
			}
			if revoked := k.RevokedAt != nil; revoked != tc.otherTeam {
				t.Errorf("revoked = %v, want %v", revoked, tc.otherTeam)
			}
		})
	}
}

func TestDomainAPIKeys_RenameCopiesGateNotKeys(t *testing.T) {
	db, ctx := seedParkedSettings(t)
	ctx = WithDomainSettingsCopy(ctx, DomainSettingsCopy{From: map[string]string{"b.example.com": "a.example.com"}})
	if _, _, err := db.EditServiceDomains(ctx, "web", func(cur []string) ([]string, error) {
		return append(cur, "b.example.com"), nil
	}); err != nil {
		t.Fatal(err)
	}
	if g, found, err := db.GetDomainKeyGate(ctx, "b.example.com"); err != nil || !found || !g.Enabled {
		t.Errorf("new host gate = %+v, %v, %v", g, found, err)
	}
	for host, want := range map[string]int{"a.example.com": 1, "b.example.com": 0} {
		if keys, err := db.ListDomainAPIKeys(ctx, host); err != nil || len(keys) != want {
			t.Errorf("%s has %d keys, %v; want %d", host, len(keys), err, want)
		}
	}
}
