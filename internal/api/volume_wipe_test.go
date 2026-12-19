package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/mailcert"
	"github.com/glincker/levelrail/internal/store"
)

type wipeRemover struct {
	removed []string
	present []string
	err     error
}

func (w *wipeRemover) ListNamedVolumes(context.Context) ([]docker.NamedVolume, error) {
	var out []docker.NamedVolume
	for _, n := range w.present {
		out = append(out, docker.NamedVolume{Name: n})
	}
	return out, nil
}
func (w *wipeRemover) RemoveVolume(_ context.Context, name string) error {
	if w.err != nil {
		return w.err
	}
	w.removed = append(w.removed, name)
	return nil
}

type wipeFixture struct {
	*teamFixture
	rm *wipeRemover
}

func newWipeFixture(t *testing.T) *wipeFixture {
	f := &wipeFixture{teamFixture: newTeamFixture(t), rm: &wipeRemover{}}
	f.rt.orphanedVolumes = f.rm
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
		f.rm.present = append(f.rm.present, "app-"+app+"-data")
	}
	return f
}

func (f *wipeFixture) wipe(t *testing.T, app, volume, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodPost, "/api/v1/apps/"+app+"/volumes/"+volume+"/wipe", body))
	return rec
}

func (f *wipeFixture) grant(app string) {
	owner := f.members[store.TeamRoleOwner]
	f.rt.envProtect.grants.issue(f.cookies[store.TeamRoleOwner].Value, owner.ID, stepUpActionManage, volumeWipeStepUpPrefix+app, stepUpMethodPassword, time.Minute, time.Now())
}

func TestVolumeWipeGuards(t *testing.T) {
	f := newWipeFixture(t)
	const ok = `{"confirm_name":"data"}`

	if rec := f.wipe(t, appA, "data", `{"confirm_name":"dat"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong name: status = %d, want 400", rec.Code)
	}
	rec := f.wipe(t, appA, "data", ok)
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != errCodeStepUpRequired {
		t.Fatalf("no step-up: status = %d, code = %q", rec.Code, errorCode(t, rec))
	}
	// A valid grant for the caller's own app must not reach another team's app.
	f.grant(appA)
	f.grant(appB)
	if rec := f.wipe(t, appB, "data", ok); rec.Code != http.StatusNotFound && rec.Code != http.StatusForbidden {
		t.Fatalf("other team's app: status = %d, want 403 or 404", rec.Code)
	}
	if len(f.rm.removed) != 0 {
		t.Fatalf("a refused wipe removed %v", f.rm.removed)
	}
}

func TestVolumeWipeSucceedsOnceAndConsumesStepUp(t *testing.T) {
	f := newWipeFixture(t)
	f.grant(appA)
	rec := f.wipe(t, appA, "data", `{"confirm_name":"data"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("wipe: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(f.rm.removed) != 1 || f.rm.removed[0] != "app-"+appA+"-data" {
		t.Fatalf("removed = %v, want the app's docker volume only", f.rm.removed)
	}
	rec = f.wipe(t, appA, "data", `{"confirm_name":"data"}`)
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != errCodeStepUpRequired {
		t.Fatalf("grant reuse: status = %d, code = %q, want step-up required", rec.Code, errorCode(t, rec))
	}
	if len(f.rm.removed) != 1 {
		t.Fatalf("reuse removed again: %v", f.rm.removed)
	}
}

func TestVolumeWipeRefusals(t *testing.T) {
	const ok = `{"confirm_name":"data"}`
	ctx := context.Background()
	t.Run("running app", func(t *testing.T) {
		f := newWipeFixture(t)
		f.grant(appA)
		if err := f.db.UpdateServiceSuspended(ctx, appA, false); err != nil {
			t.Fatal(err)
		}
		if rec := f.wipe(t, appA, "data", ok); rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409", rec.Code)
		}
	})
	t.Run("import running", func(t *testing.T) {
		f := newWipeFixture(t)
		f.grant(appA)
		release, err := f.rt.volumeTransfers.beginImport(appA, "app-"+appA+"-data", 4, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		if rec := f.wipe(t, appA, "data", ok); rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409", rec.Code)
		}
	})
	t.Run("protected app", func(t *testing.T) {
		f := newWipeFixture(t)
		f.grant(appA)
		if err := f.db.SetAppProtection(ctx, appA, "keep", "test"); err != nil {
			t.Fatal(err)
		}
		if rec := f.wipe(t, appA, "data", ok); rec.Code != http.StatusLocked {
			t.Fatalf("status = %d, want 423", rec.Code)
		}
	})
	t.Run("protected environment", func(t *testing.T) {
		f := newWipeFixture(t)
		f.grant(appA)
		if err := f.db.SaveEnvironment(ctx, store.Environment{ID: "env_prot_wipe", ProjectID: projA, Name: "production", Protected: true, CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
		if err := f.db.SetServiceEnvironment(ctx, appA, "env_prot_wipe"); err != nil {
			t.Fatal(err)
		}
		if rec := f.wipe(t, appA, "data", ok); rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409", rec.Code)
		}
	})
	t.Run("mail managed volume", func(t *testing.T) {
		f := newWipeFixture(t)
		f.grant(appA)
		const mail = "mail"
		svc := store.DesiredService{Name: mail, Image: "i:1", Port: 8080, TemplateID: mailcert.TemplateID,
			Volumes: []store.ServiceVolume{{Name: store.ServiceVolumeName(mail, mailcert.ConfigVolume), ContainerPath: "/mox/config"}}}
		if err := f.db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
		if err := f.db.UpdateServiceProject(ctx, mail, projA); err != nil {
			t.Fatal(err)
		}
		if err := f.db.UpdateServiceSuspended(ctx, mail, true); err != nil {
			t.Fatal(err)
		}
		f.grant(mail)
		if rec := f.wipe(t, mail, mailcert.ConfigVolume, `{"confirm_name":"`+mailcert.ConfigVolume+`"}`); rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
	})
	t.Run("volume in use", func(t *testing.T) {
		f := newWipeFixture(t)
		f.grant(appA)
		f.rm.err = errors.New("remove volume: volume is in use")
		if rec := f.wipe(t, appA, "data", ok); rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409", rec.Code)
		}
	})
}

func TestVolumeWipeNoteNamesOtherNodeCopies(t *testing.T) {
	f := newWipeFixture(t)
	f.grant(appA)
	rec := f.wipe(t, appA, "data", `{"confirm_name":"data"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "other nodes") || !strings.Contains(rec.Body.String(), "not removed") {
		t.Fatalf("status = %d, body = %s, want a note about copies on other nodes", rec.Code, rec.Body.String())
	}
}

func TestVolumeWipeAlreadyGoneKeepsStepUp(t *testing.T) {
	f := newWipeFixture(t)
	f.grant(appA)
	if rec := f.wipe(t, appA, "data", `{"confirm_name":"data"}`); rec.Code != http.StatusOK {
		t.Fatalf("first wipe: status = %d", rec.Code)
	}
	f.rm.present = nil
	f.grant(appA)
	rec := f.wipe(t, appA, "data", `{"confirm_name":"data"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "already deleted") {
		t.Fatalf("second wipe: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(f.rm.removed) != 1 {
		t.Fatalf("removed = %v", f.rm.removed)
	}
}
