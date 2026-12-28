package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type fakeChowner struct{ uid, gid int }

func (f fakeChowner) VolumeOwnership(context.Context, string) (docker.VolumeOwnership, error) {
	return docker.VolumeOwnership{UID: f.uid, GID: f.gid, Files: 3}, nil
}

func (f fakeChowner) ImageRunUser(context.Context, string) (int, int, error) { return 1000, 1000, nil }

func (f fakeChowner) ChownVolumeTree(context.Context, string, int, int) error { return nil }

func TestPlanVolumeOwner(t *testing.T) {
	ten := 10
	for _, tc := range []struct {
		name     string
		cur      fakeChowner
		uid      *int
		wantUID  int
		wantNeed bool
	}{
		{"root owned takes image user", fakeChowner{}, nil, 1000, true},
		{"already right", fakeChowner{1000, 1000}, nil, 1000, false},
		{"explicit ids for undo", fakeChowner{1000, 1000}, &ten, 10, true},
	} {
		got, err := planVolumeOwner(context.Background(), volumeOwnerTarget{chowner: tc.cur}, tc.uid, tc.uid)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got.TargetUID != tc.wantUID || got.NeedsChange != tc.wantNeed || got.PreviousUID != tc.cur.uid {
			t.Errorf("%s: got %+v", tc.name, got)
		}
	}
}

// A root token limited to one team is the strongest caller that must stay out of another team's app.
func TestVolumeOwnerStaysInsideTheTeam(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	for app, proj := range map[string]string{appA: projA, appB: projB} {
		svc := store.DesiredService{Name: app, Image: "nginx:1", Port: 80, Volumes: []store.ServiceVolume{{Name: store.ServiceVolumeName(app, "data"), ContainerPath: "/data"}}}
		if err := f.db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
		if err := f.db.UpdateServiceProject(ctx, app, proj); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.db.SaveAPIToken(ctx, store.APIToken{ID: "tok-root-a", Name: "root-a", TokenHash: hashToken("limited-root"), Abilities: []string{AbilityRoot}}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetAPITokenScope(ctx, store.APITokenScope{TokenID: "tok-root-a", TeamID: teamA, Role: store.TeamRoleOwner}); err != nil {
		t.Fatal(err)
	}
	call := func(method, app string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, bearerRequest(method, "/api/v1/apps/"+app+"/volumes/data/owner", `{"uid":0,"gid":0,"confirm":true}`, "limited-root"))
		return rec
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		if rec := call(method, appB); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "app not found") {
			t.Errorf("%s on another team's app = %d %s", method, rec.Code, rec.Body.String())
		}
	}
	if rec := call(http.MethodGet, appA); rec.Code != http.StatusNotImplemented {
		t.Errorf("preview on its own app never reached the handler: %d %s", rec.Code, rec.Body.String())
	}
}

func TestVolumeOwnerApplyRefusesMixedOwners(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	fake := &mixedOwnerRuntime{fakeExecAppRuntime: &fakeExecAppRuntime{}}
	rt.execRuntime = func(string) (docker.Runtime, error) { return fake, nil }
	svc := store.DesiredService{Name: "web", Image: "nginx:1", Port: 80, Volumes: []store.ServiceVolume{{Name: store.ServiceVolumeName("web", "data"), ContainerPath: "/data"}}}
	if err := db.SaveDesiredService(context.Background(), svc); err != nil {
		t.Fatal(err)
	}
	post := func(body string) *httptest.ResponseRecorder {
		return serveMobile(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/volumes/data/owner", body))
	}
	if rec := post(`{"confirm":true}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "mixed_owners") || fake.chowned {
		t.Fatalf("mixed = %d %s", rec.Code, rec.Body)
	}
	if rec := post(`{"confirm":true,"allow_mixed":true}`); rec.Code != http.StatusOK || !fake.chowned {
		t.Fatalf("accepted = %d %s", rec.Code, rec.Body)
	}
}

type mixedOwnerRuntime struct {
	*fakeExecAppRuntime
	chowned bool
}

func (*mixedOwnerRuntime) VolumeOwnership(context.Context, string) (docker.VolumeOwnership, error) {
	return docker.VolumeOwnership{Files: 3, Mixed: true}, nil
}

func (*mixedOwnerRuntime) ImageRunUser(context.Context, string) (int, int, error) {
	return 1000, 1000, nil
}

func (m *mixedOwnerRuntime) ChownVolumeTree(context.Context, string, int, int) error {
	m.chowned = true
	return nil
}
