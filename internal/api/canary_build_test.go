package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// newGitCanaryRouter has an app "web" that runs a release built from its connected source.
func newGitCanaryRouter(t *testing.T, during func()) (rt *Router, db *store.DB, sha string) {
	t.Helper()
	rt, db, _ = newSafetyRouter(t, stubResolver{digest: newDigest})
	live := "web:" + strings.Repeat("b", 40)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: live, ImageID: "sha256:live", ImageIDRef: live, Port: 80}); err != nil {
		t.Fatal(err)
	}
	return rt, db, connectCandidateSource(t, rt, db, during)
}

func waitCanaryBuild(t *testing.T, rt *Router) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, busy := rt.runningCanaryBuild("web"); !busy {
			return
		}
	}
	t.Fatal("the canary build did not finish")
}

func TestCanaryBuildsFromGitThenTakesTrafficAndPromotes(t *testing.T) {
	ctx := context.Background()
	release := make(chan struct{})
	rt, db, sha := newGitCanaryRouter(t, func() { <-release })
	if rec := canaryCall(t, rt.handleStartCanary, http.MethodPost, `{"image":"nginx:2"}`); rec.Code != http.StatusConflict {
		t.Fatalf("image canary on a built app = %d, want 409", rec.Code)
	}
	rec := canaryCall(t, rt.handleStartCanary, http.MethodPost, `{"ref":"main","weight":20}`)
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"build":{"ref":"main","weight":20`) {
		t.Fatalf("start = %d %s", rec.Code, rec.Body)
	}
	if _, ok, _ := db.GetCanaryRelease(ctx, "web"); ok {
		t.Fatal("the canary takes traffic before it is built")
	}
	if rec := canaryCall(t, rt.handleStartCanary, http.MethodPost, `{"ref":"main"}`); rec.Code != http.StatusConflict {
		t.Fatalf("second start = %d, want 409", rec.Code)
	}
	close(release)
	waitCanaryBuild(t, rt)

	c, ok, err := db.GetCanaryRelease(ctx, "web")
	if err != nil || !ok || c.Image != "web:"+sha || c.CommitSHA != sha || c.Weight != 20 {
		t.Fatalf("canary = %+v %v %v", c, ok, err)
	}
	clone, err := db.GetDesiredService(ctx, "web--canary")
	if err != nil || clone.ImageID != "sha256:built" || clone.ImageIDRef != c.Image {
		t.Fatalf("clone = %+v, %v; want the local build pinned by ID", clone, err)
	}
	if status, msg := rt.checkFinalImageRepo(ctx, "web", "web", true); status != 0 {
		t.Fatalf("the canary blocks the app's own builds: %s", msg)
	}
	if rec := canaryCall(t, rt.handlePromoteCanary, http.MethodPost, ``); rec.Code != http.StatusOK {
		t.Fatalf("promote = %d %s", rec.Code, rec.Body)
	}
	if live, _ := db.GetDesiredService(ctx, "web"); !strings.HasPrefix(live.Image, "web:"+sha) {
		t.Fatalf("live image = %s", live.Image)
	}
}

func TestCanaryFromGitNeverReplacesANewerDeploy(t *testing.T) {
	ctx := context.Background()
	rt, db, _ := newGitCanaryRouter(t, nil)
	if rec := canaryCall(t, rt.handleStartCanary, http.MethodPost, `{"ref":"main"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("start = %d %s", rec.Code, rec.Body)
	}
	waitCanaryBuild(t, rt)
	c, ok, _ := db.GetCanaryRelease(ctx, "web")
	if !ok {
		t.Fatal("no canary")
	}
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	newer := "web:" + strings.Repeat("c", 40)
	svc.Image, svc.ImageID, svc.ImageIDRef = newer, "sha256:newer", newer
	if err := db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatal(err)
	}
	if rec := canaryCall(t, rt.handlePromoteCanary, http.MethodPost, ``); rec.Code != http.StatusConflict {
		t.Fatalf("promote = %d %s, want 409", rec.Code, rec.Body)
	}
	if why := (canaryActions{rt}).AdvanceBlocked(ctx, c); why == "" {
		t.Fatal("a staged canary keeps advancing against another release")
	}
	if live, _ := db.GetDesiredService(ctx, "web"); live.Image != newer {
		t.Fatalf("live image = %s", live.Image)
	}
}

func TestCanaryBuildAbortAndClosedGateStartNothing(t *testing.T) {
	ctx := context.Background()
	for name, want := range map[string]string{"abort": store.CanaryOutcomeAborted, "freeze": store.CanaryOutcomeBuildFailed} {
		t.Run(name, func(t *testing.T) {
			entered, release := make(chan struct{}), make(chan struct{})
			rt, db, _ := newGitCanaryRouter(t, func() { close(entered); <-release })
			if rec := canaryCall(t, rt.handleStartCanary, http.MethodPost, `{"ref":"main"}`); rec.Code != http.StatusAccepted {
				t.Fatalf("start = %d %s", rec.Code, rec.Body)
			}
			<-entered
			if name == "abort" {
				if rec := canaryCall(t, rt.handleAbortCanary, http.MethodDelete, ``); rec.Code != http.StatusOK {
					t.Fatalf("abort = %d %s", rec.Code, rec.Body)
				}
			} else if _, err := db.ReplaceDeployFreezeWindows(ctx, store.DeployFreezeScopeApp("web"), []store.DeployFreezeWindow{{Cron: "* * * * *", Duration: time.Hour, Timezone: "UTC", Reason: "test"}}); err != nil {
				t.Fatal(err)
			}
			close(release)
			waitCanaryBuild(t, rt)
			for deadline := time.Now().Add(10 * time.Second); rt.hasRunningDeployAttempt(ctx, "web--canary") && time.Now().Before(deadline); {
				time.Sleep(10 * time.Millisecond)
			}
			if _, ok, _ := db.GetCanaryRelease(ctx, "web"); ok {
				t.Fatal("a canary started anyway")
			}
			if o, _, _ := db.GetCanaryOutcome(ctx, "web"); o.Outcome != want || o.Image != "main" || o.Reason == canaryInterruptedReason {
				t.Fatalf("outcome = %+v, want %s", o, want)
			}
		})
	}
}
