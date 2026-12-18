package store

import (
	"context"
	"errors"
	"testing"
)

func TestProjectGroupStore(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := "2026-12-17T00:00:00Z"
	for _, id := range []string{"p1", "p2"} {
		if err := db.SaveProject(ctx, Project{ID: id, Name: id, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	for name, project := range map[string]string{"web": "p1", "api": "p1", "other": "p2"} {
		if err := db.SaveDesiredService(ctx, DesiredService{Name: name, Image: "nginx:1", ProjectID: project}); err != nil {
			t.Fatal(err)
		}
		if err := db.UpdateServiceProject(ctx, name, project); err != nil {
			t.Fatal(err)
		}
	}
	a, err := db.CreateProjectGroup(ctx, "p1", "g1", "A", now, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateProjectGroup(ctx, "p1", "g2", "B", now, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateProjectGroup(ctx, "p1", "g3", "A", now, 3); !errors.Is(err, ErrProjectGroupNameTaken) {
		t.Fatalf("duplicate name = %v", err)
	}
	if _, err := db.CreateProjectGroup(ctx, "p1", "g3", "C", now, 2); !errors.Is(err, ErrProjectGroupLimit) {
		t.Fatalf("limit = %v", err)
	}
	if a.Position != 0 {
		t.Fatalf("first position = %d", a.Position)
	}
	if _, err := db.SetProjectGroupMembers(ctx, "p1", "g1", []ProjectGroupMember{{Kind: "app", Name: "web"}, {Kind: "app", Name: "api"}}, nil, now); err != nil {
		t.Fatal(err)
	}
	var me *ProjectGroupMemberError
	if _, err := db.SetProjectGroupMembers(ctx, "p1", "g1", []ProjectGroupMember{{Kind: "app", Name: "other"}}, []ProjectGroupMember{{Kind: "app", Name: "web"}, {Kind: "app", Name: "api"}}, now); !errors.As(err, &me) {
		t.Fatalf("cross project member = %v", err)
	}
	// One folder per resource: web moves from g1 to g2, api renumbers to 0.
	if _, err := db.SetProjectGroupMembers(ctx, "p1", "g2", []ProjectGroupMember{{Kind: "app", Name: "web"}}, nil, now); err != nil {
		t.Fatal(err)
	}
	g1, err := db.GetProjectGroup(ctx, "p1", "g1")
	if err != nil || len(g1.Members) != 1 || g1.Members[0].Name != "api" || g1.Members[0].Position != 0 {
		t.Fatalf("g1 after move = %+v %v", g1, err)
	}
	// A deleted and recreated app of the same name must not rejoin its old group.
	if err := db.DeleteDesiredService(ctx, "api"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "api", Image: "nginx:1", ProjectID: "p1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "api", "p1"); err != nil {
		t.Fatal(err)
	}
	if g1, err = db.GetProjectGroup(ctx, "p1", "g1"); err != nil || len(g1.Members) != 0 {
		t.Fatalf("recreated app rejoined its old group: %+v %v", g1, err)
	}
	if _, err := db.UpdateProjectGroup(ctx, "p1", "g2", nil, new(int), now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpdateProjectGroup(ctx, "p2", "g2", nil, new(int), now); !errors.Is(err, ErrProjectGroupNotFound) {
		t.Fatalf("cross project update = %v", err)
	}
	list, err := db.ListProjectGroups(ctx, "p1")
	if err != nil || len(list) != 2 || list[0].ID != "g2" || list[1].Position != 1 {
		t.Fatalf("order after move = %+v %v", list, err)
	}
	// A stale basis (a member was filed after the caller planned) is refused, not silently dropped.
	if err := db.DeleteProjectGroup(ctx, "p1", "g2", nil); !errors.Is(err, ErrProjectGroupChanged) {
		t.Fatalf("stale delete = %v", err)
	}
	if _, err := db.SetProjectGroupMembers(ctx, "p1", "g2", nil, nil, now); !errors.Is(err, ErrProjectGroupChanged) {
		t.Fatalf("stale set = %v", err)
	}
	if _, err := db.CreateProjectGroup(ctx, "p1", "g9", "b", now, 9); !errors.Is(err, ErrProjectGroupNameTaken) {
		t.Fatalf("case duplicate = %v", err)
	}
	if err := db.DeleteProjectGroup(ctx, "p1", "g2", []ProjectGroupMember{{Kind: "app", Name: "web", Position: 0}}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetDesiredService(ctx, "web"); err != nil {
		t.Fatalf("group delete removed the app: %v", err)
	}
	list, _ = db.ListProjectGroups(ctx, "p1")
	if len(list) != 1 || list[0].Position != 0 {
		t.Fatalf("after delete = %+v", list)
	}
	if err := db.DeleteProject(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM project_groups) + (SELECT COUNT(*) FROM project_group_members)`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("project delete left %d rows (%v)", n, err)
	}
}
