package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestHandleDeleteSystemVolume_AttachedRefusedUnattachedRemoved(t *testing.T) {
	fake := &fakeOrphanedVolumeManager{volumes: []docker.NamedVolume{
		{Name: "app-busy-data", SizeBytes: -1, Mounted: true},
		{Name: "app-idle-data", SizeBytes: 10},
	}}
	rt, db := newTestRouterWithOrphanedVolumeManager(t, fake)
	cookie := loginTestSession(t, rt, db)

	del := func(name string) int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/system/volumes/"+name, ""))
		return rec.Code
	}
	if got := del("app-busy-data"); got != http.StatusConflict {
		t.Fatalf("attached volume status = %d, want %d", got, http.StatusConflict)
	}
	if len(fake.removed) != 0 {
		t.Fatalf("attached volume was removed: %v", fake.removed)
	}
	if got := del("app-idle-data"); got != http.StatusNoContent {
		t.Fatalf("unattached volume status = %d, want %d", got, http.StatusNoContent)
	}
	if len(fake.removed) != 1 || fake.removed[0] != "app-idle-data" {
		t.Fatalf("removed = %v, want [app-idle-data]", fake.removed)
	}
}

func TestHandleDeleteSystemVolume_OldCopyOfMove(t *testing.T) {
	const vol = "app-web-data"
	tests := []struct {
		name      string
		node      string
		status    string
		moveID    string
		otherUser bool
		running   bool
		want      int
	}{
		{name: "moved away", node: "n1", status: store.NodeMoveStatusSucceeded, moveID: "mv_1", want: http.StatusNoContent},
		{name: "moved back", node: "", status: store.NodeMoveStatusSucceeded, moveID: "mv_1", want: http.StatusConflict},
		{name: "move failed", node: "n1", status: store.NodeMoveStatusFailed, moveID: "mv_1", want: http.StatusConflict},
		{name: "unknown move", node: "n1", status: store.NodeMoveStatusSucceeded, moveID: "mv_none", want: http.StatusConflict},
		{name: "another app uses it", node: "n1", status: store.NodeMoveStatusSucceeded, moveID: "mv_1", otherUser: true, want: http.StatusConflict},
		{name: "a move is running", node: "n1", status: store.NodeMoveStatusSucceeded, moveID: "mv_1", running: true, want: http.StatusConflict},
		{name: "running move without move_id", node: "n1", status: store.NodeMoveStatusSucceeded, running: true, want: http.StatusConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, db, cookie := newMultiNodeRouter(t)
			fake := &fakeOrphanedVolumeManager{volumes: []docker.NamedVolume{{Name: vol, SizeBytes: 1}}}
			rt.orphanedVolumes = fake
			ctx := context.Background()
			seedMNNode(t, db, "n1", nil)
			apps := []string{"web"}
			if tt.otherUser {
				apps = append(apps, "other")
			}
			for _, app := range apps {
				svc := store.DesiredService{Name: app, Image: "img:v1", Port: 80,
					Volumes: []store.ServiceVolume{{Name: vol, ContainerPath: "/data"}}}
				if err := db.SaveDesiredService(ctx, svc); err != nil {
					t.Fatal(err)
				}
				if err := db.UpdateServiceNode(ctx, app, tt.node); err != nil {
					t.Fatal(err)
				}
			}
			move := store.NodeMove{ID: "mv_1", Kind: store.NodeMoveKindApp, Resource: "web", ToNodeID: "n1", Stateful: true,
				Volumes: []string{vol}, Phase: "done", StartedAt: "2026-01-01T00:00:00Z"}
			if err := db.CreateNodeMove(ctx, move); err != nil {
				t.Fatal(err)
			}
			move.Status = tt.status
			if err := db.SaveNodeMove(ctx, move); err != nil {
				t.Fatal(err)
			}
			if tt.running {
				back := move
				back.ID, back.FromNodeID, back.ToNodeID = "mv_2", "n1", ""
				if err := db.CreateNodeMove(ctx, back); err != nil {
					t.Fatal(err)
				}
			}
			path := "/api/v1/system/volumes/" + vol + "?force=true&confirm=" + vol
			if tt.moveID != "" {
				path += "&move_id=" + tt.moveID
			}
			rec := mnDo(t, rt, cookie, http.MethodDelete, path, "")
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tt.want, rec.Body.String())
			}
			if removed := len(fake.removed) == 1; removed != (tt.want == http.StatusNoContent) {
				t.Fatalf("removed = %v", fake.removed)
			}
		})
	}
}
