package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestVolumeWipeGuards(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	for _, app := range []string{appA, appB} {
		svc, err := f.db.GetDesiredService(ctx, app)
		if err != nil {
			t.Fatal(err)
		}
		svc.Volumes = []store.ServiceVolume{{Name: store.ServiceVolumeName(app, "data"), ContainerPath: "/data"}}
		if err := f.db.SaveDesiredService(ctx, *svc); err != nil {
			t.Fatal(err)
		}
		if err := f.db.UpdateServiceSuspended(ctx, app, true); err != nil {
			t.Fatal(err)
		}
	}
	owner := f.cookies[store.TeamRoleOwner]
	do := func(app, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, authedRequest(t, owner, http.MethodPost, "/api/v1/apps/"+app+"/volumes/data/wipe", body))
		return rec
	}

	if rec := do(appA, `{"confirm_name":"dat"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong name: status = %d, want 400", rec.Code)
	}
	rec := do(appA, `{"confirm_name":"data"}`)
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != errCodeStepUpRequired {
		t.Fatalf("no step-up: status = %d, code = %q", rec.Code, errorCode(t, rec))
	}
	if rec := do(appB, `{"confirm_name":"data"}`); rec.Code != http.StatusNotFound && rec.Code != http.StatusForbidden {
		t.Fatalf("other team's app: status = %d, want 403 or 404", rec.Code)
	}

	// A grant for another app must not unlock this one.
	f.rt.envProtect.grants.issue(owner.Value, f.members[store.TeamRoleOwner].ID, stepUpActionManage, volumeWipeStepUpPrefix+appB, stepUpMethodPassword, time.Minute, time.Now())
	if rec := do(appA, `{"confirm_name":"data"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("other app's grant: status = %d, want 403", rec.Code)
	}

	// A running app is refused before anything is deleted.
	if err := f.db.UpdateServiceSuspended(ctx, appA, false); err != nil {
		t.Fatal(err)
	}
	if rec := do(appA, `{"confirm_name":"data"}`); rec.Code != http.StatusConflict {
		t.Fatalf("running app: status = %d, want 409", rec.Code)
	}
}

func TestVolumeGrowRefusesLocalDriver(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	svc, _ := f.db.GetDesiredService(ctx, appA)
	svc.Volumes = []store.ServiceVolume{{Name: store.ServiceVolumeName(appA, "data"), ContainerPath: "/data"}}
	if err := f.db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodPost, "/api/v1/apps/"+appA+"/volumes/data/grow", `{"size":"20G"}`))
	if rec.Code != http.StatusConflict || errorCode(t, rec) != "volume_grow_unsupported" {
		t.Fatalf("grow: status = %d, code = %q", rec.Code, errorCode(t, rec))
	}
}
