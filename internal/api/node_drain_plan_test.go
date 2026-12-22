package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbbranch"
	"github.com/glincker/levelrail/internal/nodemaint"
	"github.com/glincker/levelrail/internal/store"
)

func TestDrainPlanListsMovesAndWritesNothing(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	seedNode(t, db, "node_1", "worker-1")
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceNode(ctx, "web", "node_1"); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/node_1/drain-plan", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	var got drainPlanResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].Name != "web" || got.Items[0].Kind != "app" || got.Moves+got.Stays != 1 {
		t.Fatalf("plan = %+v", got)
	}
	if got.Items[0].TargetNode == nil && got.Items[0].Reason == "" {
		t.Fatalf("an item that stays must say why: %+v", got.Items[0])
	}
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil || svc.NodeID != "node_1" {
		t.Fatalf("service moved by a plan: %+v, %v", svc, err)
	}
	if _, found, err := db.GetPlacementDecision(ctx, store.NodeMoveKindApp, "web"); err != nil || found {
		t.Fatalf("plan wrote a placement decision: found=%v err=%v", found, err)
	}
	if got, err := planReason(&errNoGPUTarget{reason: "no GPU node available"}); err != nil || got != "no GPU node available" {
		t.Fatalf("blocked reason = %q, %v", got, err)
	}
	if got, err := planReason(errors.New("sqlite: disk I/O error")); err == nil || got != "" {
		t.Fatalf("an unexpected error must not become a reason: %q, %v", got, err)
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/missing/drain-plan", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing node = %d", rec.Code)
	}
}

func TestDrainPlanExplicitTargetMismatchStays(t *testing.T) {
	rt, db, cookie := newMultiNodeRouter(t)
	ctx := context.Background()
	seedMNNode(t, db, "n1", nil)
	seedMNNode(t, db, "n2", map[string]string{"disk": "hdd"})
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceNode(ctx, "web", "n1"); err != nil {
		t.Fatal(err)
	}
	if rec := mnDo(t, rt, cookie, http.MethodPut, "/api/v1/apps/web/placement", `{"node_selector":{"disk":"ssd"}}`); rec.Code != http.StatusOK {
		t.Fatalf("selector = %d %s", rec.Code, rec.Body.String())
	}
	rec := mnDo(t, rt, cookie, http.MethodGet, "/api/v1/nodes/n1/drain-plan?target_node_id=n2", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	var got drainPlanResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].TargetNode != nil || got.Items[0].Reason == "" || got.Stays != 1 {
		t.Fatalf("plan = %+v", got)
	}
}

func TestDrainPlanStoreErrorIs500(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_1", "worker-1")
	rt.apps = failingServiceLister{rt.apps}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/node_1/drain-plan", ""))
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "disk I/O") {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
}

type failingServiceLister struct{ AppStore }

func (failingServiceLister) ListDesiredServicesByNode(context.Context, string) ([]store.DesiredService, error) {
	return nil, errors.New("sqlite: disk I/O error")
}

func TestDrainMovesDatabasesAndNamesWhatStays(t *testing.T) {
	rt, db, cookie := newMultiNodeRouter(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"n1", "n2"} {
		seedMNNode(t, db, id, nil)
		must(db.UpdateNodeAgentInfo(ctx, id, store.NodeAgentInfo{Arch: "amd64"}, time.Now()))
	}
	for name, node := range map[string]string{"main": "n1", "half": "n1", "read": "n1", "far": "n2"} {
		must(db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EnginePostgres, Version: "16"}))
		must(db.UpdateDatabaseNode(ctx, name, node))
	}
	now := "2026-01-01T00:00:00Z"
	must(db.CreateDatabaseBranch(ctx, store.DatabaseBranch{ID: "bch_1", DatabaseName: "half", ParentName: "main", RootName: "main", Mode: "schema", Source: "live", State: dbbranch.StateFailed, CreatedAt: now, UpdatedAt: now}))
	must(db.AddDatabaseCopy(ctx, "read", "a", "n2", "b"))
	must(db.AddDatabaseCopy(ctx, "far", "b", "n1", "a"))
	for app, dbName := range map[string]string{"follows": "main", "keeps": "read"} {
		must(db.SaveDesiredService(ctx, store.DesiredService{Name: app, Image: "img:1", DatabaseEnv: map[string]store.DatabaseEnvRef{"DATABASE_URL": {Database: dbName, Field: "url"}}}))
		must(db.UpdateServiceNode(ctx, app, "n1"))
	}

	rec := mnDo(t, rt, cookie, http.MethodGet, "/api/v1/nodes/n1/drain-plan?target_node_id=n2", "")
	var plan drainPlanResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("plan = %d %s", rec.Code, rec.Body.String())
	}
	want := map[string]string{
		"database/main": "", "app/follows": "",
		"database/half": "not available yet", "database/read": "read copies",
		"app/keeps": "stays on this server", "database_copy/far": "cannot be moved",
	}
	if len(plan.Items) != len(want) {
		t.Fatalf("plan = %+v", plan.Items)
	}
	for _, it := range plan.Items {
		reason, ok := want[it.Kind+"/"+it.Name]
		if !ok || (reason == "") != (it.TargetNode != nil) || !strings.Contains(it.Reason, reason) {
			t.Errorf("item = %+v, want reason %q", it, reason)
		}
	}

	if rec := mnDo(t, rt, cookie, http.MethodPost, "/api/v1/nodes/n1/drain?target_node_id=n2", ""); rec.Code != http.StatusAccepted {
		t.Fatalf("drain = %d %s", rec.Code, rec.Body.String())
	}
	drains, err := db.ListNodeDrains(ctx, "n1", 1)
	must(err)
	must(rt.multiNode.runner.AdvanceDrain(ctx, drains[0].ID))
	moves, err := db.ListNodeMoves(ctx, store.NodeMoveFilter{DrainID: drains[0].ID})
	must(err)
	if len(moves) != 1 || moves[0].Resource != "main" || moves[0].ToNodeID != "n2" || !moves[0].Stateful {
		t.Fatalf("moves = %+v, want only main to n2", moves)
	}
	if d, err := db.GetDesiredDatabase(ctx, "read"); err != nil || d.Suspended || d.NodeID != "n1" {
		t.Fatalf("a blocked database was touched: %+v, %v", d, err)
	}
}

// Without the mesh an app only reaches a database beside it, so linked resources leave together or stay.
func TestDrainKeepsLinkedResourcesTogetherWithoutMesh(t *testing.T) {
	rt, db, cookie := newMultiNodeRouter(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"n1", "n2", "n3"} {
		seedMNNode(t, db, id, nil)
		must(db.UpdateNodeAgentInfo(ctx, id, store.NodeAgentInfo{Arch: "amd64"}, time.Now()))
	}
	for name, node := range map[string]string{"db1": "n1", "db2": "n1", "db3": "n1", "db4": "n1", "db5": "n1", "gone": "n3"} {
		must(db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EnginePostgres, Version: "16"}))
		must(db.UpdateDatabaseNode(ctx, name, node))
	}
	must(db.AddDatabaseCopy(ctx, "db2", "a", "n2", "b"))
	app := func(name string, binds []store.ServiceBindMount, dbs ...string) {
		env := map[string]store.DatabaseEnvRef{}
		for _, d := range dbs {
			env["URL_"+strings.ToUpper(d)] = store.DatabaseEnvRef{Database: d, Field: "url"}
		}
		must(db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "img:1", DatabaseEnv: env, BindMounts: binds}))
		must(db.UpdateServiceNode(ctx, name, "n1"))
	}
	app("both", nil, "db1", "db2")
	app("host", []store.ServiceBindMount{{HostPath: "/srv", ContainerPath: "/srv"}}, "db3")
	app("fine", nil, "db4")
	app("half-moved", nil, "db5", "gone")

	rec := mnDo(t, rt, cookie, http.MethodGet, "/api/v1/nodes/n1/drain-plan", "")
	var plan drainPlanResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("plan = %d %s", rec.Code, rec.Body.String())
	}
	targets, reasons := map[string]string{}, map[string]string{}
	for _, it := range plan.Items {
		if reasons[it.Name] = it.Reason; it.TargetNode != nil {
			targets[it.Name] = it.TargetNode.ID
		}
	}
	for _, name := range []string{"db1", "db2", "both", "db3", "host"} {
		if to, moves := targets[name]; moves {
			t.Errorf("%s would move to %s and lose what it is linked to", name, to)
		}
	}
	if !strings.Contains(reasons["db1"], "db2") && !strings.Contains(reasons["db1"], "both") {
		t.Errorf("db1 reason = %q, want the linked resource named", reasons["db1"])
	}
	if !strings.Contains(reasons["db3"], "host") {
		t.Errorf("db3 reason = %q, want app host named", reasons["db3"])
	}
	if targets["db4"] == "" || targets["db4"] != targets["fine"] {
		t.Errorf("db4 to %q and its app to %q, want one server", targets["db4"], targets["fine"])
	}
	if targets["db5"] != "n3" || targets["half-moved"] != "n3" {
		t.Errorf("db5 to %q, half-moved to %q, want n3 beside the database already there", targets["db5"], targets["half-moved"])
	}
}

func TestDrainRefusedForDatabaseTheCallerMayNotMove(t *testing.T) {
	rt, db, _ := newMultiNodeRouter(t)
	rt.SetNodeMaintenance(&nodemaint.Manager{Store: db, Nodes: db, Drainer: rt})
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	seedMNNode(t, db, "n1", nil)
	seedMNNode(t, db, "n2", nil)
	must(db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}))
	must(db.UpdateDatabaseNode(ctx, "main", "n1"))
	now := "2026-01-01T00:00:00Z"
	// Not movable now, but it could become ready while the drain runs.
	must(db.CreateDatabaseBranch(ctx, store.DatabaseBranch{ID: "bch_1", DatabaseName: "main", ParentName: "src", RootName: "src", Mode: "schema", Source: "live", State: dbbranch.StateFailed, CreatedAt: now, UpdatedAt: now}))
	denied, free := seedMatrixToken(t, db, "limited", []string{AbilityRoot}), seedMatrixToken(t, db, "full", []string{AbilityRoot})
	p := denyPolicy("no-main", AbilityRoot, "database:main")
	p.ID = "pol_main"
	must(db.SavePolicy(ctx, p))
	must(db.AttachPolicy(ctx, "att_main", p.ID, store.PrincipalTypeToken, "limited"))

	start := time.Now().Add(time.Hour).UTC()
	window := func(drain string) string {
		return `{"starts_at":"` + start.Format(time.RFC3339) + `","ends_at":"` + start.Add(time.Hour).Format(time.RFC3339) + `","drain":` + drain + `}`
	}
	for _, tt := range []struct {
		token, path, body string
		want              int
	}{
		{denied, "/api/v1/nodes/n1/drain", "", http.StatusForbidden},
		{denied, "/api/v1/nodes/n1/maintenance", window("true"), http.StatusForbidden},
		{denied, "/api/v1/nodes/n1/maintenance", window("false"), http.StatusCreated},
		{free, "/api/v1/nodes/n1/maintenance", window("true"), http.StatusCreated},
		{free, "/api/v1/nodes/n1/drain", "", http.StatusAccepted},
	} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, tt.path, tt.body, tt.token))
		if rec.Code != tt.want {
			t.Errorf("%s %s = %d %s, want %d", tt.path, tt.body, rec.Code, rec.Body.String(), tt.want)
		}
	}
}

func TestVersionChangeRefusedWhileMoving(t *testing.T) {
	rt, db, cookie := newMultiNodeRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16.4"}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateNodeMove(ctx, store.NodeMove{ID: "mv_1", Kind: store.NodeMoveKindDatabase, Resource: "main", FromNodeID: "a", ToNodeID: "b", Phase: "preflight", StartedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	rec := mnDo(t, rt, cookie, http.MethodPut, "/api/v1/databases/main/version", `{"version":"16.5"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "being moved") {
		t.Fatalf("version change while moving = %d %s, want 409", rec.Code, rec.Body.String())
	}
}
