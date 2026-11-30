package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// twoTeamDB returns a store with project proj_b in team org_b; apps without a project are in the default team.
func twoTeamDB(t *testing.T) *DB {
	t.Helper()
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveOrganization(ctx, Organization{ID: "org_b", Name: "team-b", CreatedAt: "2026-11-30T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveProject(ctx, Project{ID: "proj_b", Name: "proj-b", CreatedAt: "2026-11-30T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetProjectOrganization(ctx, "proj_b", "org_b"); err != nil {
		t.Fatal(err)
	}
	return db
}

func saveApp(ctx context.Context, db *DB, name, project string, domains ...string) error {
	return db.SaveDesiredService(ctx, DesiredService{Name: name, Image: "img:v1", Port: 80, ProjectID: project, Domains: domains})
}

func callerCtx(root bool) context.Context {
	return WithDomainClaimCaller(context.Background(), func() bool { return root }, "")
}

func TestDomainClaimTeamRules(t *testing.T) {
	cases := []struct {
		name, parent, claim, claimProject string
		baseDomain                        string
		wantReason                        string
	}{
		{"wildcard of other team blocks name under it", "*.example.com", "shop.example.com", "proj_b", "", DomainTakenByTeam},
		{"wildcard of own team allows name under it", "*.example.com", "shop.example.com", "", "", ""},
		{"shared apex allows other team", "example.com", "shop.example.com", "proj_b", "", ""},
		{"wildcard under instance base domain never blocks", "*.apps.example.com", "x.apps.example.com", "proj_b", "apps.example.com", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			db := twoTeamDB(t)
			ctx := context.Background()
			if c.baseDomain != "" {
				res, err := db.ExecContext(ctx, `UPDATE ingress_settings SET apps_base_domain = ?`, c.baseDomain)
				if n, _ := res.RowsAffected(); err != nil || n == 0 {
					t.Fatalf("set base domain: %v (%d rows)", err, n)
				}
			}
			if err := saveApp(ctx, db, "a", "", c.parent); err != nil {
				t.Fatal(err)
			}
			err := saveApp(ctx, db, "b", c.claimProject, c.claim)
			var taken *ErrDomainTaken
			if c.wantReason == "" {
				if err != nil {
					t.Fatalf("claim refused: %v", err)
				}
				return
			}
			if !errors.As(err, &taken) || taken.Reason != c.wantReason || taken.Owner != otherTeamOwner {
				t.Fatalf("err = %v, want reason %q without the other team's app name", err, c.wantReason)
			}
		})
	}
}

func TestDomainReleaseHold(t *testing.T) {
	cases := []struct {
		name        string
		hold        string
		age         time.Duration
		deleteApp   bool
		ctx         context.Context
		claimApp    string
		claimProj   string
		wantRefused bool
	}{
		{"other team inside window", "", 0, false, callerCtx(false), "b", "proj_b", true},
		{"other team after app delete", "", 0, true, context.Background(), "b", "proj_b", true},
		{"same team inside window", "", 0, false, callerCtx(false), "a2", "", false},
		{"root hands a held name over", "", 0, false, callerCtx(true), "b", "proj_b", false},
		{"other team after window", "", 25 * time.Hour, false, callerCtx(false), "b", "proj_b", false},
		{"hold turned off", "0s", 0, false, callerCtx(false), "b", "proj_b", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			db := twoTeamDB(t)
			ctx := context.Background()
			if c.hold != "" {
				if err := db.SetRuntimeSetting(ctx, DomainReleaseHoldKey, c.hold, "test", time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			if err := saveApp(ctx, db, "a", "", "shop.example.com"); err != nil {
				t.Fatal(err)
			}
			if c.deleteApp {
				if err := db.DeleteDesiredService(ctx, "a"); err != nil {
					t.Fatal(err)
				}
			} else if err := saveApp(ctx, db, "a", ""); err != nil {
				t.Fatal(err)
			}
			if c.age > 0 {
				if _, err := db.ExecContext(ctx, `UPDATE released_domains SET released_at = ?`, time.Now().Add(-c.age).Unix()); err != nil {
					t.Fatal(err)
				}
			}
			err := saveApp(c.ctx, db, c.claimApp, c.claimProj, "shop.example.com")
			var taken *ErrDomainTaken
			if got := errors.As(err, &taken); got != c.wantRefused {
				t.Fatalf("refused = %v (err %v), want %v", got, err, c.wantRefused)
			}
			if c.wantRefused && taken.Reason != DomainTakenHeld {
				t.Errorf("refusal not marked held: %v", err)
			}
		})
	}
}

func TestStandaloneDomainRespectsReleaseHold(t *testing.T) {
	db := twoTeamDB(t)
	ctx := context.Background()
	if err := saveApp(ctx, db, "b", "proj_b", "shop.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := saveApp(ctx, db, "b", "proj_b"); err != nil {
		t.Fatal(err)
	}
	var taken *ErrDomainTaken
	err := db.CreateStandaloneDomain(callerCtx(false), StandaloneDomain{Domain: "shop.example.com", Target: "http://10.0.0.1:80"})
	if !errors.As(err, &taken) || taken.Reason != DomainTakenHeld {
		t.Fatalf("standalone create = %v, want held refusal", err)
	}
	if err := db.CreateStandaloneDomain(callerCtx(true), StandaloneDomain{Domain: "shop.example.com", Target: "http://10.0.0.1:80"}); err != nil {
		t.Fatalf("root standalone create = %v", err)
	}
}

func TestStoreClaimPlatformAndWildcardRules(t *testing.T) {
	cases := []struct {
		name   string
		ctx    context.Context
		domain string
		check  func(error) bool
	}{
		{"primary domain refused", context.Background(), "lr.example.com", func(err error) bool {
			var taken *ErrDomainTaken
			return errors.As(err, &taken) && taken.Reason == DomainTakenByPlatform
		}},
		{"non-root wildcard refused", callerCtx(false), "*.example.com", func(err error) bool {
			var wild *ErrWildcardNeedsRoot
			return errors.As(err, &wild)
		}},
		{"root wildcard allowed", callerCtx(true), "*.example.com", func(err error) bool { return err == nil }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			db := openTestDB(t)
			if _, err := db.ExecContext(context.Background(), `UPDATE ingress_settings SET primary_domain = 'lr.example.com'`); err != nil {
				t.Fatal(err)
			}
			if err := saveApp(c.ctx, db, "a", "", c.domain); !c.check(err) {
				t.Fatalf("unexpected result: %v", err)
			}
		})
	}
}

func TestMigration3376_BackfillsDomainTeams(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	old, err := Open(ctx, path, WithMigrationCeiling(3375))
	if err != nil {
		t.Fatalf("open at 3375: %v", err)
	}
	for _, q := range []string{
		`INSERT INTO organizations (id, name, created_at) VALUES ('org_b', 'team-b', '2026-11-30T00:00:00Z')`,
		`INSERT INTO projects (id, name, created_at, org_id) VALUES ('proj_b', 'proj-b', '2026-11-30T00:00:00Z', 'org_b')`,
		`INSERT INTO desired_services (name, image, port, updated_at) VALUES ('a', 'img:v1', 80, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))`,
		`INSERT INTO desired_services (name, image, port, updated_at, project_id) VALUES ('b', 'img:v1', 80, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), 'proj_b')`,
		`INSERT INTO service_domains (domain, service_name) VALUES ('a.example.com', 'a'), ('b.example.com', 'b')`,
	} {
		if _, err := old.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	cur, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	defer func() { _ = cur.Close() }()
	for domain, want := range map[string]string{"a.example.com": DefaultTeamID, "b.example.com": "org_b"} {
		var team string
		if err := cur.QueryRowContext(ctx, `SELECT team_id FROM service_domains WHERE domain = ?`, domain).Scan(&team); err != nil || team != want {
			t.Errorf("%s team = %q (err %v), want %q", domain, team, err, want)
		}
	}
}
