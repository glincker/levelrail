package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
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
