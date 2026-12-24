package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func leftoverJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestLeftoverDatabaseVolumes_RemovedOnlyWithoutAnOwner(t *testing.T) {
	own := func(name string) docker.NamedVolume {
		return docker.NamedVolume{Name: name, SizeBytes: 10, InstanceOwned: true}
	}
	foreign := own("db-foreign-data")
	foreign.InstanceOwned = false
	mounted := own("db-busy-data")
	mounted.Mounted = true

	cases := []struct {
		volume docker.NamedVolume
		remove bool
		reason string
	}{
		{own("db-gone-data"), true, ""},
		{own("db-gone-certs"), true, ""},
		// The live database "shop" does not own the data of the deleted "shop-eu".
		{own("db-shop-eu-data"), true, ""},
		{own("db-gone-data-premove-1"), true, ""},
		{own("db-shop-data"), false, dbVolumeLive},
		{own("db-shop-data-premove-1"), false, dbVolumeLive},
		{own("db-undo-data"), false, dbVolumeRestorable},
		{own("db-undo-data-premove-1"), false, dbVolumeRestorable},
		{own("db-gone-data-pre16-ab12"), true, ""},
		{own("db-shop-eu-data-preupgrade-1"), true, ""},
		{own("db-undo-pitr-staging"), false, dbVolumeRestorable},
		{own("db-byapp-data"), false, dbVolumeRestorable},
		{own("db-odd"), false, dbVolumeUnnamed},
		{foreign, false, dbVolumeUnproven},
		{mounted, false, ""},
	}
	vols := &fakeOrphanedVolumeManager{}
	var names, want []string
	for _, c := range cases {
		vols.volumes = append(vols.volumes, c.volume)
		names = append(names, c.volume.Name)
		if c.remove {
			want = append(want, c.volume.Name)
		}
	}
	rt, db, cookie := newCoverageRouter(t, &fakeBackupProtection{}, vols)
	seedDatabaseForCoverage(t, db, "shop")
	for _, e := range []store.RecentlyDeleted{
		{Kind: store.RecentlyDeletedDatabase, Name: "undo", Snapshot: "{}"},
		{Kind: store.RecentlyDeletedApp, Name: "web", Snapshot: leftoverJSON(t, store.DesiredService{Name: "web", Volumes: []store.ServiceVolume{{Name: "db-byapp-data"}}})},
	} {
		if err := db.AddRecentlyDeleted(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}

	rec := do(t, rt, cookie, http.MethodPost, "/api/v1/system/volumes/orphaned/cleanup", leftoverJSON(t, cleanupOrphanedVolumesRequest{Names: names}))
	if rec.Code != http.StatusOK || !slices.Equal(vols.removed, want) {
		t.Fatalf("cleanup = %d %s, removed %v, want %v", rec.Code, rec.Body.String(), vols.removed, want)
	}
	var got cleanupOrphanedVolumesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if c.reason != "" && !slices.Contains(got.Errors, c.volume.Name+": "+c.reason) {
			t.Errorf("%s: want reason %q in %v", c.volume.Name, c.reason, got.Errors)
		}
	}

	vols.removed = nil
	for _, c := range cases {
		n := c.volume.Name
		before := len(vols.removed)
		rec := do(t, rt, cookie, http.MethodDelete, "/api/v1/storage/orphans/"+n, `{"confirm":"`+n+`"}`)
		if removed := len(vols.removed) > before; removed != c.remove || (rec.Code == http.StatusOK) != c.remove {
			t.Errorf("reclaim %s = %d %s, removed %v, want %v", n, rec.Code, rec.Body.String(), removed, c.remove)
		}
	}
}

func TestLeftoverDatabaseVolumes_UnreadableOwnerRemovesNothing(t *testing.T) {
	vols := &fakeOrphanedVolumeManager{volumes: []docker.NamedVolume{{Name: "db-gone-data", InstanceOwned: true}}}
	rt, db, cookie := newCoverageRouter(t, &fakeBackupProtection{}, vols)
	if err := db.AddRecentlyDeleted(context.Background(), store.RecentlyDeleted{Kind: store.RecentlyDeletedApp, Name: "web", Snapshot: "not json"}); err != nil {
		t.Fatal(err)
	}
	cleanup := do(t, rt, cookie, http.MethodPost, "/api/v1/system/volumes/orphaned/cleanup", `{"names":["db-gone-data"]}`)
	reclaim := do(t, rt, cookie, http.MethodDelete, "/api/v1/storage/orphans/db-gone-data", `{"confirm":"db-gone-data"}`)
	if cleanup.Code != http.StatusInternalServerError || reclaim.Code != http.StatusInternalServerError || len(vols.removed) != 0 {
		t.Fatalf("cleanup = %d, reclaim = %d, removed %v", cleanup.Code, reclaim.Code, vols.removed)
	}
}

func TestLeftoverDatabaseVolumes_RemoteCopyStaysLocked(t *testing.T) {
	remote := &fakeVolumeNode{Runtime: &runningAppRuntime{}, volumes: []docker.NamedVolume{{Name: "db-gone-data", SizeBytes: -1}}}
	rt, _, cookie := leftoverRouter(t, map[string]*fakeVolumeNode{"node-a": remote})
	rec := do(t, rt, cookie, http.MethodPost, "/api/v1/system/volumes/orphaned/cleanup", `{"node_id":"node-a","names":["db-gone-data"]}`)
	if len(remote.removed) != 0 || !strings.Contains(rec.Body.String(), unverifiedVolume) {
		t.Fatalf("cleanup = %d %s, removed %v", rec.Code, rec.Body.String(), remote.removed)
	}
}

func TestLeftoverDatabaseVolumes_NeedRootAndNoPolicyDeny(t *testing.T) {
	vols := &fakeOrphanedVolumeManager{volumes: []docker.NamedVolume{
		{Name: "db-gone-data", InstanceOwned: true}, {Name: "db-kept-data-premove-1", InstanceOwned: true}, {Name: "app-old-data", InstanceOwned: true},
	}}
	rt, db, _ := newCoverageRouter(t, &fakeBackupProtection{}, vols)
	ctx := context.Background()
	sensitive := seedMatrixToken(t, db, "sens", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive})
	root := seedMatrixToken(t, db, "root", []string{AbilityRoot})
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_kept", Name: "kept", Document: `{"Statement":[{"Effect":"Deny","Action":["write"],"Resource":["database:kept"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_kept", "pol_kept", store.PrincipalTypeToken, "root"); err != nil {
		t.Fatal(err)
	}
	reclaim := func(token, volume string) int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodDelete, "/api/v1/storage/orphans/"+volume, `{"confirm":"`+volume+`"}`, token))
		return rec.Code
	}
	if code := reclaim(sensitive, "db-gone-data"); code != http.StatusForbidden {
		t.Errorf("write:sensitive reclaim of database data = %d, want 403", code)
	}
	if code := reclaim(root, "db-kept-data-premove-1"); code != http.StatusForbidden {
		t.Errorf("policy denied reclaim = %d, want 403", code)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, "/api/v1/system/volumes/orphaned/cleanup", `{"names":["db-gone-data","db-kept-data-premove-1"]}`, root))
	if rec.Code != http.StatusForbidden || len(vols.removed) != 0 {
		t.Fatalf("policy denied cleanup = %d %s, removed %v", rec.Code, rec.Body.String(), vols.removed)
	}
	if a, b := reclaim(sensitive, "app-old-data"), reclaim(root, "db-gone-data"); a != http.StatusOK || b != http.StatusOK {
		t.Errorf("app reclaim = %d, root reclaim = %d, want 200", a, b)
	}
}

func TestLeftoverDatabaseVolumes_CopiesWaitForTheNameLock(t *testing.T) {
	for volume, name := range map[string]string{
		"db-gone-data": "gone", "db-gone-data-premove-mv-1": "gone", "db-gone-data-preupgrade-1": "gone",
		"db-gone-data-pre16-ab12": "gone", "db-a-data-pre-b-data-premove-1": "a-data-pre-b",
	} {
		vols := &fakeOrphanedVolumeManager{volumes: []docker.NamedVolume{{Name: volume, InstanceOwned: true}}}
		rt, db, cookie := newCoverageRouter(t, &fakeBackupProtection{}, vols)
		unlock := lockAppName(name)
		done := make(chan int, 1)
		req := authedRequest(t, cookie, http.MethodDelete, "/api/v1/storage/orphans/"+volume, `{"confirm":"`+volume+`"}`)
		go func() {
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, req)
			done <- rec.Code
		}()
		select {
		case code := <-done:
			t.Errorf("%s: reclaim finished with %d while %q was locked", volume, code, name)
		case <-time.After(50 * time.Millisecond):
			// The delete holding the lock leaves an undo entry, which the reclaim must see.
			if err := db.AddRecentlyDeleted(context.Background(), store.RecentlyDeleted{Kind: store.RecentlyDeletedDatabase, Name: name, Snapshot: "{}"}); err != nil {
				t.Error(err)
			}
			unlock()
			if code := <-done; code != http.StatusConflict || len(vols.removed) != 0 {
				t.Errorf("%s: reclaim = %d, removed %v, want 409 and nothing removed", volume, code, vols.removed)
			}
		}
		unlock()
	}
}
