package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestDiskMapGroupsByReadableApp(t *testing.T) {
	db := openTestDB(t)
	inv := &fakeImageInventory{records: []docker.ImageRecord{
		{ID: "sha256:web", Tags: []string{"web:v1"}, SizeBytes: 100, CreatedAt: time.Now().Add(-72 * time.Hour)},
		{ID: "sha256:other", Tags: []string{"other:v1"}, SizeBytes: 900, CreatedAt: time.Now().Add(-72 * time.Hour)},
	}}
	vols := &fakeOrphanedVolumeManager{volumes: []docker.NamedVolume{{Name: "web-data", SizeBytes: 40}, {Name: "nobody", SizeBytes: 7}}}
	rt := NewRouter(discardLogger(), testBrand(), db,
		WithImageInventory(func(string) (docker.ImageInventory, error) { return inv, nil }),
		WithOrphanedVolumeManager(vols))
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{
		Name: "web", Image: "web:v1", Port: 3000,
		Volumes: []store.ServiceVolume{{Name: "web-data", ContainerPath: "/data"}},
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/system/disk/map", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	var got DiskMapResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Apps) != 1 {
		t.Fatalf("apps = %+v, want only web", got.Apps)
	}
	a := got.Apps[0]
	if a.App != "web" || a.ImageBytes != 100 || a.VolumeBytes != 40 || a.TotalBytes != 140 || len(a.ReclaimImageIDs) != 0 {
		t.Errorf("web = %+v", a)
	}
	if len(got.Unavailable) != 2 {
		t.Errorf("unavailable = %v, want logs and build_cache", got.Unavailable)
	}
}
