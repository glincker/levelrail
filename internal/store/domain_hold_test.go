package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// twoTeamDB returns a store with app "a" in the default team and app "b" in org_b.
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

func TestDomainClaimRefusesOtherTeamsName(t *testing.T) {
	cases := []struct {
		name, parentApp, parentProject, claimApp, claimProject string
		wantRefused                                            bool
	}{
		{"subdomain of other team refused", "a", "", "b", "proj_b", true},
		{"subdomain of own team allowed", "a", "", "a2", "", false},
		{"other team claims under team b", "b", "proj_b", "a", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			db := twoTeamDB(t)
			ctx := context.Background()
			if err := saveApp(ctx, db, c.parentApp, c.parentProject, "example.com"); err != nil {
				t.Fatal(err)
			}
			err := saveApp(ctx, db, c.claimApp, c.claimProject, "shop.example.com")
			var taken *ErrDomainTaken
			if got := errors.As(err, &taken); got != c.wantRefused {
				t.Fatalf("refused = %v (err %v), want %v", got, err, c.wantRefused)
			}
			if c.wantRefused && taken.Owner != otherTeamOwner {
				t.Errorf("owner = %q leaks the other team's app", taken.Owner)
			}
		})
	}
}

func TestDomainReleaseHoldForOwningTeam(t *testing.T) {
	cases := []struct {
		name        string
		hold        string
		age         time.Duration
		deleteApp   bool
		claimApp    string
		claimProj   string
		wantRefused bool
	}{
		{"other team inside window", "", 0, false, "b", "proj_b", true},
		{"other team after app delete", "", 0, true, "b", "proj_b", true},
		{"same team inside window", "", 0, false, "a2", "", false},
		{"other team after window", "", 25 * time.Hour, false, "b", "proj_b", false},
		{"hold turned off", "0s", 0, false, "b", "proj_b", false},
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
			err := saveApp(ctx, db, c.claimApp, c.claimProj, "shop.example.com")
			var taken *ErrDomainTaken
			if got := errors.As(err, &taken); got != c.wantRefused {
				t.Fatalf("refused = %v (err %v), want %v", got, err, c.wantRefused)
			}
			if c.wantRefused && !taken.Held {
				t.Errorf("refusal not marked held: %v", err)
			}
		})
	}
}

func TestMigration3374_ExistingClaimsKeepTodaysBehaviour(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	old, err := Open(ctx, path, WithMigrationCeiling(3373))
	if err != nil {
		t.Fatalf("open at 3373: %v", err)
	}
	if _, err := old.ExecContext(ctx, `INSERT INTO desired_services (name, image, port, updated_at) VALUES ('a', 'img:v1', 80, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))`); err != nil {
		t.Fatal(err)
	}
	if _, err := old.ExecContext(ctx, `INSERT INTO service_domains (domain, service_name) VALUES ('shop.example.com', 'a')`); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	cur, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	defer func() { _ = cur.Close() }()
	var nulls int
	if err := cur.QueryRowContext(ctx, `SELECT COUNT(*) FROM service_domains WHERE team_id IS NULL`).Scan(&nulls); err != nil || nulls != 1 {
		t.Fatalf("pre-existing claim team = %d rows NULL (err %v), want 1", nulls, err)
	}
	// A claim from before the column leaves no hold when it is released.
	if _, err := cur.ExecContext(ctx, `DELETE FROM service_domains WHERE domain = 'shop.example.com'`); err != nil {
		t.Fatal(err)
	}
	var held int
	if err := cur.QueryRowContext(ctx, `SELECT COUNT(*) FROM released_domains`).Scan(&held); err != nil || held != 0 {
		t.Fatalf("released_domains = %d (err %v), want 0", held, err)
	}
}
