package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbbranch"
	"github.com/glincker/levelrail/internal/store"
)

func TestProjectMove(t *testing.T) {
	rt, db, cookie := newMultiNodeRouter(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"n0", "n1", "cordoned"} {
		seedMNNode(t, db, id, nil)
		// A database only moves between nodes of a known CPU type.
		must(db.UpdateNodeAgentInfo(ctx, id, store.NodeAgentInfo{Arch: "amd64"}, time.Now()))
	}
	must(db.SetNodeSchedulable(ctx, "cordoned", false))
	must(db.SaveProject(ctx, store.Project{ID: "p1", Name: "shop", CreatedAt: "2026-01-01T00:00:00Z"}))
	seedMNApp(t, db, "n0")
	must(db.UpdateServiceProject(ctx, "web", "p1"))
	must(db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: "postgres", Version: "16"}))
	must(db.UpdateDatabaseProject(ctx, "main", "p1"))
	must(db.UpdateDatabaseNode(ctx, "main", "n0"))

	rec := mnDo(t, rt, cookie, http.MethodGet, "/api/v1/projects/p1/move/preview?node_id=n1", "")
	var plan projectMovePlan
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("preview = %d %s", rec.Code, rec.Body.String())
	}
	if len(plan.Items) != 2 || plan.Items[0].Name != "main" || plan.Items[1].Name != "web" {
		t.Fatalf("order = %+v", plan.Items)
	}

	moves := func() []store.NodeMove {
		t.Helper()
		got, err := db.ListNodeMoves(ctx, store.NodeMoveFilter{})
		must(err)
		return got
	}
	rec = mnDo(t, rt, cookie, http.MethodPost, "/api/v1/projects/p1/move", `{"node_id":"cordoned"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "nothing was moved") || len(moves()) != 0 {
		t.Fatalf("refused move = %d %s, moves %v", rec.Code, rec.Body.String(), moves())
	}

	now := "2026-01-01T00:00:00Z"
	must(db.CreateDatabaseBranch(ctx, store.DatabaseBranch{ID: "bch_1", DatabaseName: "main", ParentName: "src", RootName: "src", Mode: "schema", Source: "live", State: dbbranch.StateFailed, CreatedAt: now, UpdatedAt: now}))
	rec = mnDo(t, rt, cookie, http.MethodPost, "/api/v1/projects/p1/move", `{"node_id":"n1"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "branch_not_ready") || len(moves()) != 0 {
		t.Fatalf("unready branch move = %d %s, moves %v", rec.Code, rec.Body.String(), moves())
	}
	must(db.DeleteDatabaseBranch(ctx, "main"))

	rec = mnDo(t, rt, cookie, http.MethodPost, "/api/v1/projects/p1/move", `{"node_id":"n1"}`)
	var res projectMoveResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusAccepted {
		t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
	}
	if res.Move == nil || res.Move.Resource != "main" || res.Remaining != 1 || len(moves()) != 1 {
		t.Fatalf("start = %+v, moves %v", res, moves())
	}
	rec = mnDo(t, rt, cookie, http.MethodPost, "/api/v1/projects/p1/move", `{"node_id":"n1"}`)
	if rec.Code != http.StatusConflict || len(moves()) != 1 {
		t.Fatalf("second start while running = %d %s", rec.Code, rec.Body.String())
	}
}
