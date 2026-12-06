package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/hostdiag"
	"github.com/glincker/levelrail/internal/rollbackref"
	"github.com/glincker/levelrail/internal/store"
)

// guardRuntime is a daemon holding refs by name and ID, plus holders.
type guardRuntime struct {
	stubResolver
	refs    map[string]string
	ids     map[string]bool
	holders map[string]docker.ImageHolder
}

func (g *guardRuntime) InspectImageID(_ context.Context, ref string) (string, error) {
	if g.ids[ref] {
		return ref, nil
	}
	return g.refs[ref], nil
}

func (g *guardRuntime) TagImage(_ context.Context, source, target string) error {
	g.refs[target] = source
	return nil
}

func (g *guardRuntime) CreateImageHolder(_ context.Context, s docker.HolderSpec) error {
	g.holders[s.Name] = docker.ImageHolder{ID: s.Name, Name: s.Name, App: s.App, DeployID: s.DeployID, ImageID: g.refs[s.Image]}
	return nil
}

func (g *guardRuntime) ListImageHolders(context.Context) ([]docker.ImageHolder, error) {
	var out []docker.ImageHolder
	for _, h := range g.holders {
		out = append(out, h)
	}
	return out, nil
}

func (g *guardRuntime) RemoveImageHolder(_ context.Context, id string) error {
	delete(g.holders, id)
	return nil
}

const guardPinRef = "t-rollback/web:dep_old"

func newGuardRouter(t *testing.T) (*Router, *store.DB, *alerting.DB, *guardRuntime, *http.Cookie) {
	t.Helper()
	daemon := &guardRuntime{
		refs:    map[string]string{guardPinRef: "sha256:old", "nginx:1": "sha256:now"},
		ids:     map[string]bool{"sha256:old": true},
		holders: map[string]docker.ImageHolder{},
	}
	rt, db, cookie := newGateRouter(t)
	rt.imageResolver = daemon
	adb := newTestAlertingDB(t)
	WithInbox(adb)(rt)
	rt.SetImageGuard(&rollbackref.Guard{Store: db, Images: daemon, Holders: daemon, Namespace: "t", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	rt.pruneScan = func() hostdiag.PruneScan {
		return hostdiag.PruneScan{Status: hostdiag.PruneScanClean, Findings: []hostdiag.PruneFinding{}}
	}
	seedTarget(t, db, store.DeployAttempt{ID: "dep_old", Image: "web:abc", CommitSHA: "abc", ImageDigest: "sha256:old", DigestReason: store.DigestReasonLocalBuild})
	if err := db.SaveRollbackPin(context.Background(), store.RollbackPin{ServiceName: "web", DeployAttemptID: "dep_old", Image: "web:abc", ImageID: "sha256:old", PinRef: guardPinRef, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	return rt, db, adb, daemon, cookie
}

func getTargets(t *testing.T, rt *Router, cookie *http.Cookie) rollbackTargetResource {
	t.Helper()
	rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/rollback-targets", ""))
	var out map[string][]rollbackTargetResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != http.StatusOK || err != nil || len(out["targets"]) == 0 {
		t.Fatalf("targets = %d %s", rec.Code, rec.Body.String())
	}
	return out["targets"][0]
}

func TestImageIntegrity_LostPinIsReportedOnceAndRollbackRefuses(t *testing.T) {
	rt, _, adb, daemon, cookie := newGuardRouter(t)
	ctx := context.Background()
	check := func() imageIntegrityResource {
		rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/system/images/integrity", ""))
		var out imageIntegrityResource
		if err := json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != http.StatusOK || err != nil {
			t.Fatalf("check = %d %s", rec.Code, rec.Body.String())
		}
		return out
	}
	if first := check(); first.Missing != 0 || first.HoldersCreated != 1 {
		t.Fatalf("first check = %+v", first)
	}
	if got := getTargets(t, rt, cookie); got.State != rollbackStateHeld || !got.Held || got.Present == nil || !*got.Present {
		t.Fatalf("target = %+v, want protected", got)
	}

	// Only the tag is gone: the pass restores it.
	delete(daemon.refs, guardPinRef)
	if r := check(); r.Missing != 0 || r.Repaired != 1 || daemon.refs[guardPinRef] != "sha256:old" {
		t.Fatalf("repair = %+v", r)
	}

	// Tag and content are gone.
	delete(daemon.refs, guardPinRef)
	delete(daemon.ids, "sha256:old")
	clear(daemon.holders)
	check()
	lost := check()
	if lost.Missing != 1 {
		t.Fatalf("lost = %+v", lost)
	}
	got := getTargets(t, rt, cookie)
	if got.State != rollbackStateGone || got.Present == nil || *got.Present || !strings.Contains(got.Reason, "commit abc") {
		t.Fatalf("target = %+v, want gone", got)
	}
	rec := rollbackTo(rt, cookie, t, "dep_old", "")
	if rec.Code != http.StatusGone || !strings.Contains(rec.Body.String(), "outside the control plane") {
		t.Fatalf("rollback = %d %s", rec.Code, rec.Body.String())
	}
	history, err := adb.ListHistory(ctx, alerting.HistoryFilter{RuleID: imageLostRuleID, Limit: 10})
	if err != nil || len(history) != 1 || history[0].App != "web" {
		t.Fatalf("alerts = %+v, %v; want exactly one", history, err)
	}
	if c := rt.doctorCheckOutsideCleanup(ctx); c.Status != doctorStatusWarn {
		t.Fatalf("doctor = %+v", c)
	}
}

func TestOutsideCleanupDoctorHidesPathsAndNeverPassesUnknown(t *testing.T) {
	rt, _, _, _, _ := newGuardRouter(t)
	ctx := context.Background()
	rt.pruneScan = func() hostdiag.PruneScan {
		return hostdiag.PruneScan{Status: hostdiag.PruneScanFound, Findings: []hostdiag.PruneFinding{{Path: "/etc/cron.d/private", Command: "docker system prune -a"}}}
	}
	c := rt.doctorCheckOutsideCleanup(ctx)
	if c.Status != doctorStatusWarn || strings.Contains(c.Message+c.Fix+c.Evidence, "private") {
		t.Fatalf("doctor = %+v", c)
	}
	rt.pruneScan = func() hostdiag.PruneScan {
		return hostdiag.PruneScan{Status: hostdiag.PruneScanUnknown, Reason: "no access"}
	}
	if c := rt.doctorCheckOutsideCleanup(ctx); c.Status != doctorStatusUnknown {
		t.Fatalf("doctor = %+v, want unknown", c)
	}
}

func TestDeleteAppDropsItsHolders(t *testing.T) {
	rt, _, _, daemon, _ := newGuardRouter(t)
	ctx := context.Background()
	if _, _, err := rt.imageGuard.SyncHolders(ctx); err != nil || len(daemon.holders) != 1 {
		t.Fatalf("sync = %v, holders %v", err, daemon.holders)
	}
	rt.removeAppArtifacts(ctx, "web", "")
	if len(daemon.holders) != 0 {
		t.Fatalf("holders left: %v", daemon.holders)
	}
}

func TestRollbackTargetsTenantScope(t *testing.T) {
	rt, db, _, _, _ := newGuardRouter(t)
	user := storeUserWithAbilitiesForTest(t, db, "scoped@example.com", []string{AbilityRead})
	attachTestPolicy(t, db, "deny-web", "Deny", AbilityRead, "app:web", store.PrincipalTypeUser, user.ID)
	cookie := sessionCookieForTest(t, rt, user.ID)
	for path, want := range map[string]int{"/api/v1/apps/web/rollback-targets": http.StatusForbidden, "/api/v1/system/images/integrity": http.StatusForbidden} {
		if rec := serve(rt, authedRequest(t, cookie, http.MethodGet, path, "")); rec.Code != want {
			t.Errorf("%s = %d %s, want %d", path, rec.Code, rec.Body.String(), want)
		}
	}
}
