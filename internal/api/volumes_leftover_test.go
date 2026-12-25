package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type fakeVolumeNode struct {
	docker.Runtime
	volumes []docker.NamedVolume
	removed []string
}

func (f *fakeVolumeNode) ListNamedVolumes(context.Context) ([]docker.NamedVolume, error) {
	return f.volumes, nil
}

func (f *fakeVolumeNode) RemoveVolume(_ context.Context, name string) error {
	f.removed = append(f.removed, name)
	return nil
}

func TestLeftoverVolumes_RemoteNodes(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	remote := &fakeVolumeNode{Runtime: &runningAppRuntime{}, volumes: []docker.NamedVolume{{Name: "app-web-data", SizeBytes: -1}}}
	offline := false
	rt := NewRouter(discardLogger(), testBrand(), db,
		WithOrphanedVolumeManager(&fakeOrphanedVolumeManager{}),
		WithMultiNode(db, nodemove.Config{}, 20000, 20100),
		WithExecRuntime(func(string) (docker.Runtime, error) {
			if offline {
				return nil, errors.New("offline")
			}
			return remote, nil
		}))
	cookie := loginTestSession(t, rt, db)
	for _, id := range []string{"node-a", "node-b"} {
		seedNode(t, db, id, id)
	}
	seedServiceWithVolume(t, db)
	if err := db.UpdateServiceNode(ctx, "web", "node-b"); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.ensureAppLinked(ctx, "web", "web"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(time.Second).UTC().Format(time.RFC3339Nano)
	move := store.NodeMove{ID: "mv-1", Kind: store.NodeMoveKindApp, Resource: "web", FromNodeID: "node-a", ToNodeID: "node-b", Volumes: []string{"app-web-data"}, StartedAt: now}
	if err := db.CreateNodeMove(ctx, move); err != nil {
		t.Fatal(err)
	}
	move.Status = store.NodeMoveStatusSucceeded
	if err := db.SaveNodeMove(ctx, move); err != nil {
		t.Fatal(err)
	}

	list := do(t, rt, cookie, http.MethodGet, "/api/v1/system/volumes/orphaned", "").Body.String()
	if !strings.Contains(list, `"name":"app-web-data","node_id":"node-a","node_name":"node-a","moved_from":"app/web"`) {
		t.Fatalf("pre-move copy not listed: %s", list)
	}
	if strings.Contains(list, `"name":"app-web-data","node_id":"node-b"`) {
		t.Fatalf("live volume listed: %s", list)
	}
	rec := do(t, rt, cookie, http.MethodPost, "/api/v1/system/volumes/orphaned/cleanup", `{"node_id":"node-b","names":["app-web-data"]}`)
	if rec.Code != http.StatusOK || len(remote.removed) != 0 {
		t.Fatalf("live volume cleanup = %d %s, removed %v", rec.Code, rec.Body.String(), remote.removed)
	}

	offline = true
	if list = do(t, rt, cookie, http.MethodGet, "/api/v1/system/volumes/orphaned", "").Body.String(); !strings.Contains(list, `"unreachable":true`) {
		t.Fatalf("offline server not reported: %s", list)
	}
	if rec = do(t, rt, cookie, http.MethodDelete, "/api/v1/apps/web?delete_data=true&confirm=web", ""); rec.Code != http.StatusConflict {
		t.Fatalf("offline delete_data = %d %s", rec.Code, rec.Body.String())
	}
	offline = false
	rec = do(t, rt, cookie, http.MethodDelete, "/api/v1/apps/web?delete_data=true&confirm=web", "")
	if rec.Code >= http.StatusBadRequest || strings.Join(remote.removed, ",") != "app-web-data,app-web-data" {
		t.Fatalf("remote delete_data = %d %s, removed %v", rec.Code, rec.Body.String(), remote.removed)
	}
}

func TestDeleteDatabase_DeleteDataRemovesMovedCopies(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	nodes := map[string]*fakeVolumeNode{"node-a": {Runtime: &runningAppRuntime{}}, "node-b": {Runtime: &runningAppRuntime{}}}
	rt := NewRouter(discardLogger(), testBrand(), db,
		WithOrphanedVolumeManager(&fakeOrphanedVolumeManager{}),
		WithMultiNode(db, nodemove.Config{}, 20000, 20100),
		WithExecRuntime(func(id string) (docker.Runtime, error) { return nodes[id], nil }))
	cookie := loginTestSession(t, rt, db)
	for id := range nodes {
		seedNode(t, db, id, id)
	}
	seedDatabaseForCoverage(t, db, "pg")
	if err := db.UpdateDatabaseNode(ctx, "pg", "node-b"); err != nil {
		t.Fatal(err)
	}
	// A move older than this database belongs to an earlier one of the same name.
	for i, m := range []store.NodeMove{
		{ID: "mv-old", StartedAt: "2000-01-01T00:00:00Z", Volumes: []string{"db-pg-certs"}},
		{ID: "mv-new", StartedAt: time.Now().Add(time.Second).UTC().Format(time.RFC3339Nano), Volumes: []string{"db-pg-data"}},
	} {
		m.Kind, m.Resource, m.FromNodeID, m.ToNodeID = store.NodeMoveKindDatabase, "pg", "node-a", "node-b"
		if err := db.CreateNodeMove(ctx, m); err != nil {
			t.Fatal(i, err)
		}
		m.Status = store.NodeMoveStatusSucceeded
		if err := db.SaveNodeMove(ctx, m); err != nil {
			t.Fatal(i, err)
		}
	}

	rec := do(t, rt, cookie, http.MethodDelete, "/api/v1/databases/pg?delete_data=true&confirm=pg", "")
	if rec.Code >= http.StatusBadRequest {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if got := strings.Join(nodes["node-a"].removed, ","); got != "db-pg-data" {
		t.Fatalf("source server removed %q, want only the copy this database's move left", got)
	}
	if !strings.Contains(strings.Join(nodes["node-b"].removed, ","), "db-pg-data") {
		t.Fatalf("current server removed %v", nodes["node-b"].removed)
	}
}

func leftoverRouter(t *testing.T, nodes map[string]*fakeVolumeNode) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db,
		WithOrphanedVolumeManager(&fakeOrphanedVolumeManager{}),
		WithMultiNode(db, nodemove.Config{}, 20000, 20100),
		WithExecRuntime(func(id string) (docker.Runtime, error) { return nodes[id], nil }))
	cookie := loginTestSession(t, rt, db)
	for id := range nodes {
		seedNode(t, db, id, id)
	}
	return rt, db, cookie
}

func TestLeftoverVolumes_UnprovenRemoteVolumeIsNotCleanable(t *testing.T) {
	remote := &fakeVolumeNode{Runtime: &runningAppRuntime{}, volumes: []docker.NamedVolume{{Name: "app-handrun-data", SizeBytes: -1}}}
	rt, _, cookie := leftoverRouter(t, map[string]*fakeVolumeNode{"node-a": remote})

	list := do(t, rt, cookie, http.MethodGet, "/api/v1/system/volumes/orphaned", "").Body.String()
	if !strings.Contains(list, `"unverified":true`) {
		t.Fatalf("volume of unknown origin not marked unverified: %s", list)
	}
	rec := do(t, rt, cookie, http.MethodPost, "/api/v1/system/volumes/orphaned/cleanup", `{"node_id":"node-a","names":["app-handrun-data"]}`)
	if len(remote.removed) != 0 || !strings.Contains(rec.Body.String(), "not verified") {
		t.Fatalf("cleanup = %d %s, removed %v", rec.Code, rec.Body.String(), remote.removed)
	}
}

func TestLeftoverVolumes_AppVolumeMoveHistory(t *testing.T) {
	ctx := context.Background()
	remote := &fakeVolumeNode{Runtime: &runningAppRuntime{}, volumes: []docker.NamedVolume{{Name: "app-web-data", SizeBytes: -1}}}
	rt, db, cookie := leftoverRouter(t, map[string]*fakeVolumeNode{"node-a": remote, "node-b": {Runtime: &runningAppRuntime{}}})
	seedServiceWithVolume(t, db)
	if err := db.UpdateServiceNode(ctx, "web", "node-b"); err != nil {
		t.Fatal(err)
	}
	record := func(id, from, to, status string) {
		t.Helper()
		started := time.Now().Add(time.Second).UTC().Format(time.RFC3339)
		if err := db.StartAppVolumeMove(ctx, store.AppVolumeMove{ID: id, ServiceName: "web", FromNodeID: from, ToNodeID: to, StartedAt: started}); err != nil {
			t.Fatal(err)
		}
		if err := db.UpdateAppVolumeMoveSteps(ctx, id, []store.AppVolumeMoveStep{{Name: "move_volume:app-web-data", Status: status}}); err != nil {
			t.Fatal(err)
		}
		if status != store.BackupStatusRunning {
			if err := db.FinishAppVolumeMove(ctx, id, status, "", started); err != nil {
				t.Fatal(err)
			}
		}
	}
	record("avm-1", "node-a", "node-b", store.BackupStatusSucceeded)
	list := do(t, rt, cookie, http.MethodGet, "/api/v1/system/volumes/orphaned", "").Body.String()
	if !strings.Contains(list, `"node_name":"node-a","moved_from":"app/web"`) {
		t.Fatalf("copy left by a volume move not listed as moved: %s", list)
	}
	if _, err := rt.ensureAppLinked(ctx, "web", "web"); err != nil {
		t.Fatal(err)
	}
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	moved, err := rt.movedAway(ctx, store.NodeMoveKindApp, "web", rt.appCreatedAt(ctx, *svc))
	if err != nil || len(moved) != 1 || moved[0].node != "node-a" {
		t.Fatalf("movedAway = %+v, %v", moved, err)
	}

	record("avm-2", "node-b", "node-a", store.BackupStatusRunning)
	list = do(t, rt, cookie, http.MethodGet, "/api/v1/system/volumes/orphaned", "").Body.String()
	if strings.Contains(list, `"name":"app-web-data"`) {
		t.Fatalf("in-flight copy listed: %s", list)
	}
	do(t, rt, cookie, http.MethodPost, "/api/v1/system/volumes/orphaned/cleanup", `{"node_id":"node-a","names":["app-web-data"]}`)
	if len(remote.removed) != 0 {
		t.Fatalf("in-flight copy removed: %v", remote.removed)
	}
}

func TestDeleteApp_PerNodeDeleteDataReachesEveryReplicaNode(t *testing.T) {
	ctx := context.Background()
	nodes := map[string]*fakeVolumeNode{"node-a": {Runtime: &runningAppRuntime{}}, "node-b": {Runtime: &runningAppRuntime{}}}
	rt, db, cookie := leftoverRouter(t, nodes)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/thesvg:abc1234", Workload: spec.WorkloadPerNode,
		Volumes: []store.ServiceVolume{{Name: "app-web-data", ContainerPath: "/data"}}}); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{db.UpdateServiceNode(ctx, "web", "node-a"), db.UpdateServiceReplicaNodes(ctx, "web", []string{"node-a", "node-b"})} {
		if err != nil {
			t.Fatal(err)
		}
	}
	rec := do(t, rt, cookie, http.MethodDelete, "/api/v1/apps/web?delete_data=true&confirm=web", "")
	for id, n := range nodes {
		if strings.Join(n.removed, ",") != "app-web-data" {
			t.Errorf("%s removed %v (delete = %d %s)", id, n.removed, rec.Code, rec.Body.String())
		}
	}
}

// A rolled back major upgrade keeps its snapshot; deleting the database's data must take it too, and
// never a volume of a database whose name merely starts the same.
func TestDeleteDatabase_DeleteDataRemovesOnlyItsOwnUpgradeSnapshots(t *testing.T) {
	ctx := context.Background()
	vols := &fakeOrphanedVolumeManager{removeErr: map[string]error{"db-pg-data-pre8-mubusy": errors.New("volume is in use")}}
	rt, db := newTestRouterWithOrphanedVolumeManager(t, vols)
	rt.execRuntime = func(string) (docker.Runtime, error) { return &runningAppRuntime{}, nil }
	cookie := loginTestSession(t, rt, db)
	const other = "pg-data-pre8-x"
	seedDatabaseForCoverage(t, db, "pg")
	seedDatabaseForCoverage(t, db, other)
	after := time.Now().Add(time.Second).UTC().Format(time.RFC3339Nano)
	for _, u := range []store.MajorUpgrade{
		{ID: "mu_mine", DatabaseName: "pg", StartedAt: after, SnapshotVolume: "db-pg-data-pre8-mumine"},
		{ID: "mu_busy", DatabaseName: "pg", StartedAt: after, SnapshotVolume: "db-pg-data-pre8-mubusy"},
		{ID: "mu_old", DatabaseName: "pg", StartedAt: "2000-01-01T00:00:00Z", SnapshotVolume: "db-pg-data-pre7-muold"},
		{ID: "mu_other", DatabaseName: other, StartedAt: after, SnapshotVolume: "db-" + other + "-data-pre8-muother"},
	} {
		if err := db.StartMajorUpgrade(ctx, u); err != nil {
			t.Fatal(err)
		}
		if err := db.UpdateMajorUpgradePhase(ctx, u.ID, "snapshot", u.SnapshotVolume); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishMajorUpgrade(ctx, u.ID, store.MajorUpgradeStatusRolledBack, "", after); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.CreateDBUpgradeRun(ctx, store.DBUpgradeRun{ID: "dbu_1", DatabaseName: "pg", Kind: "patch", Source: "manual", State: store.DBUpgradeStateFailed, SnapshotVolume: "db-pg-data-preupgrade-1", CreatedAt: after}); err != nil {
		t.Fatal(err)
	}

	rec := do(t, rt, cookie, http.MethodDelete, "/api/v1/databases/pg?delete_data=true&confirm=pg", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "db-pg-data-pre8-mubusy") {
		t.Fatalf("delete = %d %s, want the busy snapshot reported as kept", rec.Code, rec.Body.String())
	}
	want := "db-pg-data-pre8-mumine,db-pg-data-preupgrade-1,db-pg-data,db-pg-certs,db-pg-wal-archive"
	if got := strings.Join(vols.removed, ","); got != want {
		t.Fatalf("removed %q, want %q", got, want)
	}
	for id, recorded := range map[string]bool{"mu_mine": false, "mu_busy": true, "mu_old": true, "mu_other": true} {
		if u, err := db.GetMajorUpgrade(ctx, id); err != nil || (u.SnapshotVolume != "") != recorded {
			t.Errorf("%s snapshot record = %q, err = %v, want recorded %v", id, u.SnapshotVolume, err, recorded)
		}
	}
}

// The snapshot of a running upgrade is the way back, wherever the database runs.
func TestVolumeUse_KeepsTheSnapshotOfARunningUpgrade(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouterWithOrphanedVolumeManager(t, &fakeOrphanedVolumeManager{})
	seedDatabaseForCoverage(t, db, "pg")
	const snapshot = "db-pg-data-preupgrade-1"
	run := store.DBUpgradeRun{ID: "dbu_1", DatabaseName: "pg", Kind: "patch", Source: "manual", State: store.DBUpgradeStateVerifying,
		SnapshotVolume: snapshot, CreatedAt: time.Now().Add(time.Second).UTC().Format(time.RFC3339Nano)}
	if err := db.CreateDBUpgradeRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	check := func(held bool) {
		t.Helper()
		use, err := rt.volumeUse(ctx, "", "")
		if err != nil {
			t.Fatal(err)
		}
		names, err := rt.desiredVolumeNames(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if use.leftover("n2", snapshot) == held || names[snapshot] != held {
			t.Fatalf("snapshot held = %v and %v, want %v", !use.leftover("n2", snapshot), names[snapshot], held)
		}
	}
	check(true)
	run.State = store.DBUpgradeStateFailed
	if err := db.UpdateDBUpgradeRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	check(false)

	d, err := db.GetDesiredDatabase(ctx, "pg")
	if err != nil {
		t.Fatal(err)
	}
	d.NodeID = "n2"
	got, err := rt.databaseUpgradeSnapshots(ctx, *d)
	if err != nil || len(got) != 1 || got[0].node != "n2" {
		t.Fatalf("databaseUpgradeSnapshots() = %+v, %v, want the copy on the database's server", got, err)
	}
}
