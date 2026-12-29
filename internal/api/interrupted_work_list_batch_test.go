package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// goneAppStore makes one app look deleted after its work was listed.
type goneAppStore struct {
	*store.DB
	gone        string
	lists, gets int
}

func (s *goneAppStore) ListDesiredServices(ctx context.Context) ([]store.DesiredService, error) {
	s.lists++
	all, err := s.DB.ListDesiredServices(ctx)
	var out []store.DesiredService
	for _, svc := range all {
		if svc.Name != s.gone {
			out = append(out, svc)
		}
	}
	return out, err
}

func (s *goneAppStore) GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error) {
	s.gets++
	if name == s.gone {
		return nil, store.ErrServiceNotFound
	}
	return s.DB.GetDesiredService(ctx, name)
}

func TestListInterruptedWorkReadsAppsOnce(t *testing.T) {
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	for _, name := range []string{"api", "gone", "web"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "img:1"}); err != nil {
			t.Fatal(err)
		}
		if err := db.UpdateServiceSuspended(ctx, name, true); err != nil {
			t.Fatal(err)
		}
		if err := db.StartAppVolumeMove(ctx, store.AppVolumeMove{ID: "avm_" + name, ServiceName: name, ToNodeID: "node_2", StartedAt: cutOffStarted}); err != nil {
			t.Fatal(err)
		}
		// Only a move that had stopped the app waits for a person.
		if err := db.UpdateAppVolumeMoveSteps(ctx, "avm_"+name, []store.AppVolumeMoveStep{{Name: "stop_app", Status: store.BackupStatusSucceeded}}); err != nil {
			t.Fatal(err)
		}
	}
	s := cutOffServer{t: t, rt: rt, db: db, cookie: cookie}
	s.restart()
	apps := &goneAppStore{DB: db, gone: "gone"}
	rt.apps = apps

	rec := do(t, rt, cookie, http.MethodGet, "/api/v1/recovery/interrupted", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d: %s", rec.Code, rec.Body)
	}
	var out interruptedListResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 2 || out.Items[0].App != "api" || out.Items[1].App != "web" {
		t.Fatalf("items = %+v", out.Items)
	}
	if apps.lists != 1 || apps.gets != 1 {
		t.Errorf("lists = %d, gets = %d, want one list and one get for the deleted app", apps.lists, apps.gets)
	}
}
