package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/orphans"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type afterRestoreRuntime struct {
	orphanTestRuntime
	removed []string
}

func (r *afterRestoreRuntime) Remove(_ context.Context, id string, _ bool) error {
	r.removed = append(r.removed, id)
	return nil
}

func TestAfterRestoreReview(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "i:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	keep, drop := application.ContainerName("keepme", "i:1", ""), application.ContainerName("dropme", "i:1", "")
	label := map[string]string{spec.InstanceLabelKey: "inst"}
	fake := &afterRestoreRuntime{orphanTestRuntime: orphanTestRuntime{containers: []docker.ContainerState{
		{ID: "k", Name: keep, Labels: label}, {ID: "d", Name: drop, Labels: label},
	}}}
	dir := t.TempDir()
	if _, err := orphans.OpenHold(dir, orphans.HoldKindRestore, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	cfg := orphans.DefaultConfig()
	cfg.Grace = 0
	rt.SetOrphanReaper(orphans.New(orphans.Deps{
		Store:      db,
		NodeIDs:    func(context.Context) ([]string, error) { return []string{""}, nil },
		Resolve:    func(string) (docker.Runtime, error) { return fake, nil },
		Hold:       orphans.NewHoldStore(dir),
		InstanceID: "inst",
		Config:     cfg,
		Logger:     slog.New(slog.DiscardHandler),
	}))
	secret := "after-restore-agent-token"
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "ar", Name: "ar", TokenHash: hashToken(secret), Abilities: []string{AbilityRoot}, AgentName: "bot"}); err != nil {
		t.Fatal(err)
	}
	const base = "/api/v1/system/after-restore"
	call := func(method, target, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, target, body))
		if rec.Code != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, target, rec.Code, want, rec.Body.String())
		}
		return rec
	}
	review := func() orphans.Review {
		t.Helper()
		var rev orphans.Review
		if err := json.Unmarshal(call(http.MethodGet, base, "", http.StatusOK).Body.Bytes(), &rev); err != nil {
			t.Fatal(err)
		}
		return rev
	}

	rev := review()
	if rev.State != orphans.HoldOpen || rev.Undecided != 2 {
		t.Fatalf("review = %+v, want two undecided containers", rev)
	}
	if res := rt.doctorCheckAfterRestore(ctx); res.Status != doctorStatusWarn {
		t.Errorf("doctor = %+v, want a warning", res)
	}
	call(http.MethodPost, "/api/v1/system/orphans/reap", "", http.StatusOK)
	call(http.MethodPost, "/api/v1/system/orphans/reap", "", http.StatusOK)
	if len(fake.removed) != 0 {
		t.Fatalf("a manual clean up removed %v while the review is open", fake.removed)
	}

	removePath, removeBody := base+"/containers/"+drop+"/remove", `{"server_id":"","container_id":"d","confirm":"`+drop+`"}`
	keepBody, doneBody := `{"items":[{"server_id":"","name":"`+keep+`","container_id":"k"}]}`, `{"review_id":"`+rev.ReviewID+`"}`
	for target, body := range map[string]string{removePath: removeBody, base + "/keep": keepBody, base + "/done": doneBody} {
		req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+secret)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("agent POST %s = %d, want 403: %s", target, rec.Code, rec.Body.String())
		}
	}

	call(http.MethodPost, removePath, `{"container_id":"d","confirm":"dropme"}`, http.StatusBadRequest)
	call(http.MethodPost, removePath, `{"container_id":"other","confirm":"`+drop+`"}`, http.StatusNotFound)
	call(http.MethodPost, base+"/done", doneBody, http.StatusConflict)
	if len(fake.removed) != 0 {
		t.Fatalf("refused calls removed %v", fake.removed)
	}

	call(http.MethodPost, removePath, removeBody, http.StatusOK)
	if len(fake.removed) != 1 || fake.removed[0] != "d" {
		t.Fatalf("removed = %v, want only the confirmed container", fake.removed)
	}
	fake.containers = fake.containers[:1]
	call(http.MethodPost, base+"/keep", keepBody, http.StatusOK)
	call(http.MethodPost, base+"/done", doneBody, http.StatusConflict)
	call(http.MethodPost, base+"/done", `{"review_id":"`+review().ReviewID+`"}`, http.StatusOK)
	if res := rt.doctorCheckAfterRestore(ctx); res.Status != doctorStatusOK {
		t.Errorf("doctor = %+v after the review was closed", res)
	}
}

func TestHeldNameIsOnlyTakenBackByAnInstanceAdmin(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "i:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	held := application.ContainerName("held", "i:1", "")
	fake := &afterRestoreRuntime{orphanTestRuntime: orphanTestRuntime{containers: []docker.ContainerState{
		{ID: "h", Name: held, Labels: map[string]string{spec.InstanceLabelKey: "inst"}},
	}}}
	vols := heldVolumes{{Name: "app-held-data"}, {Name: "app-gone-data"}, {Name: "db-stock-data"}, {Name: "app-web-api-data"}}
	dir := t.TempDir()
	if _, err := orphans.OpenHold(dir, orphans.HoldKindRestore, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	rt.SetOrphanReaper(orphans.New(orphans.Deps{
		Store:      db,
		NodeIDs:    func(context.Context) ([]string, error) { return []string{""}, nil },
		Resolve:    func(string) (docker.Runtime, error) { return fake, nil },
		Volumes:    vols,
		Hold:       orphans.NewHoldStore(dir),
		InstanceID: "inst",
		Config:     orphans.DefaultConfig(),
		Logger:     slog.New(slog.DiscardHandler),
	}))
	db.SetNewNameGuard(rt.orphanReaper.CheckNewName)
	rt.orphanedVolumes = vols
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "member", Name: "member", TokenHash: hashToken("member-held-token"), Abilities: []string{AbilityRead, AbilityWrite}}); err != nil {
		t.Fatal(err)
	}
	const body = `{"name":"held","image":"i:1","port":80,"volumes":[{"name":"data","container_path":"/data"}]}`
	for _, b := range []string{body, `{"name":"held","image":"i:1","port":80}`} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/apps", strings.NewReader(b))
		req.Header.Set("Authorization", "Bearer member-held-token")
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "in use on the server") {
			t.Errorf("member = %d %s, want 409", rec.Code, rec.Body.String())
		}
	}
	admin := func(target, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, target, body))
		return rec
	}
	attach := func(name string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/volumes", `{"volumes":[{"name":"`+name+`","container_path":"/data"}]}`))
		return rec
	}
	if rec := attach("api-data"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "choose another volume name") {
		t.Errorf("attach a held volume = %d %s, want 409 with the next step", rec.Code, rec.Body.String())
	}
	if owner, err := db.GetAppVolumeInstance(ctx, "app-web-api-data"); err != nil || owner != "" {
		t.Errorf("owner of the refused volume = %q, %v, want none", owner, err)
	}
	if rec := attach("files"); rec.Code != http.StatusOK {
		t.Errorf("attach a new volume = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if rec := admin("/api/v1/databases", `{"name":"stock","engine":"postgres","version":"16"}`); rec.Code != http.StatusConflict {
		t.Errorf("database under a held name = %d %s, want 409", rec.Code, rec.Body.String())
	}
	if rec := admin("/api/v1/apps", body); rec.Code != http.StatusCreated {
		t.Fatalf("take back = %d %s, want 201", rec.Code, rec.Body.String())
	}
	svc, err := db.GetDesiredService(ctx, "held")
	if err != nil || len(svc.Volumes) != 1 || svc.Volumes[0].Name != "app-held-data" {
		t.Fatalf("app = %+v, %v, want it back on its volume", svc, err)
	}

	snap, err := json.Marshal(store.DesiredService{Name: "gone", Image: "i:1", Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AddRecentlyDeleted(ctx, store.RecentlyDeleted{Kind: store.RecentlyDeletedApp, Name: "gone", Snapshot: string(snap), DeletedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if rec := admin("/api/v1/recently-deleted/app/gone/restore", `{"confirm":"gone"}`); rec.Code != http.StatusOK {
		t.Errorf("undo of a deleted app = %d %s, want 200", rec.Code, rec.Body.String())
	}
}

type heldVolumes []docker.NamedVolume

func (h heldVolumes) ListNamedVolumes(context.Context) ([]docker.NamedVolume, error) { return h, nil }

func (heldVolumes) RemoveVolume(context.Context, string) error { return nil }
