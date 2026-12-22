package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMoveProjectTeam(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"team_a", "team_b"} {
		must(db.SaveOrganization(ctx, Organization{ID: id, Name: id, CreatedAt: "2026-10-01T00:00:00Z"}))
	}
	must(db.SaveProject(ctx, Project{ID: "p1", Name: "shop", CreatedAt: "2026-10-01T00:00:00Z"}))
	must(db.SetProjectOrganization(ctx, "p1", "team_a"))
	must(db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "nginx:1", Port: 80, Domains: []string{"shop.example.com"}}))
	must(db.UpdateServiceProject(ctx, "web", "p1"))
	must(db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "pg", Engine: EnginePostgres, Version: "16"}))
	must(db.UpdateDatabaseProject(ctx, "pg", "p1"))
	_, err := db.ExecContext(ctx, `INSERT OR REPLACE INTO database_volume_owners (name, team_id, project_id, recorded_at) VALUES ('pg', 'team_a', 'p1', '')`)
	must(err)

	teamsNow := func() (project, domain, volume string) {
		t.Helper()
		project, err := db.TeamOfProject(ctx, "p1")
		must(err)
		must(db.QueryRowContext(ctx, `SELECT team_id FROM service_domains WHERE domain = 'shop.example.com'`).Scan(&domain))
		must(db.QueryRowContext(ctx, `SELECT team_id FROM database_volume_owners WHERE name = 'pg'`).Scan(&volume))
		return project, domain, volume
	}
	assertTeam := func(want string) {
		t.Helper()
		if p, d, v := teamsNow(); p != want || d != want || v != want {
			t.Fatalf("teams = project %s, domain %s, volume %s, want %s", p, d, v, want)
		}
	}

	move := ProjectMove{ProjectID: "p1", OrgID: "team_b", DryRun: true}
	plan, err := db.MoveProjectTeam(ctx, move)
	must(err)
	if len(plan.Apps) != 1 || len(plan.Databases) != 1 || len(plan.Domains) != 1 || len(plan.Blockers) != 0 {
		t.Fatalf("dry run plan = %+v", plan)
	}
	assertTeam("team_a")

	must(db.SaveProject(ctx, Project{ID: "p2", Name: "Shop", CreatedAt: "2026-10-01T00:00:00Z"}))
	must(db.SetProjectOrganization(ctx, "p2", "team_b"))
	move.DryRun = false
	move.EventIDs = [2]string{"tev_1", "tev_2"}
	stale := move
	stale.ExpectedFrom = "team_b"
	if _, err := db.MoveProjectTeam(ctx, stale); !errors.Is(err, ErrProjectTeamChanged) {
		t.Fatalf("stale source = %v", err)
	}
	assertTeam("team_a")
	plan, err = db.MoveProjectTeam(ctx, move)
	if !errors.Is(err, ErrProjectMoveBlocked) || len(plan.Blockers) != 1 || plan.Blockers[0].Code != MoveBlockNameClash {
		t.Fatalf("clash move = %+v, %v", plan.Blockers, err)
	}
	assertTeam("team_a")

	must(db.CreateLink(ctx, Link{ID: "lnk_1", Name: "nas", Role: "listen", State: LinkPending, CreatedAt: time.Now(), UpdatedAt: time.Now()},
		AuditEntry{ID: "aud_1", CreatedAt: FormatAuditTime(time.Now())}))
	_, err = db.ExecContext(ctx, `INSERT INTO link_grants (link_id, kind, target, granted_at) VALUES
		('lnk_1', 'status', 'p1', 0), ('lnk_1', 'deploy-existing', 'web', 0), ('lnk_1', 'status', 'other', 0)`)
	must(err)

	// A failure partway through must leave every row on the old team.
	must(db.DeleteProject(ctx, "p2"))
	_, err = db.ExecContext(ctx, `CREATE TRIGGER fail_volume BEFORE UPDATE ON database_volume_owners BEGIN SELECT RAISE(ABORT, 'boom'); END`)
	must(err)
	if _, err := db.MoveProjectTeam(ctx, move); err == nil {
		t.Fatal("move succeeded with a failing update")
	}
	assertTeam("team_a")
	_, err = db.ExecContext(ctx, `DROP TRIGGER fail_volume`)
	must(err)

	_, err = db.MoveProjectTeam(ctx, move)
	must(err)
	assertTeam("team_b")
	var left string
	must(db.QueryRowContext(ctx, `SELECT group_concat(target) FROM link_grants`).Scan(&left))
	if left != "other" {
		t.Fatalf("link grants after move = %q, want only the other project's", left)
	}

	// The default team is stored the way project create stores it, so counts see it.
	move.OrgID, move.EventIDs = "", [2]string{"tev_3", "tev_4"}
	_, err = db.MoveProjectTeam(ctx, move)
	must(err)
	assertTeam(DefaultTeamID)
	var stored string
	must(db.QueryRowContext(ctx, `SELECT org_id FROM projects WHERE id = 'p1'`).Scan(&stored))
	if stored != DefaultTeamID {
		t.Fatalf("org_id = %q, want %s", stored, DefaultTeamID)
	}
}
