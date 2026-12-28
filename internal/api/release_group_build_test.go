package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// startProtectedRun releases web, which sits in a protected environment, and waits for the run to reach want.
func startProtectedRun(t *testing.T, rt *Router, db *store.DB, cookie *http.Cookie, want string) store.ReleaseGroupRun {
	t.Helper()
	ctx := context.Background()
	seedProtectedDeployFixture(t, db)
	if err := db.SaveReleaseGroup(ctx, store.ReleaseGroup{Name: "shop", Apps: []string{"web"}, HealthTimeoutSeconds: 30}); err != nil {
		t.Fatal(err)
	}
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/release-groups/shop/runs", `{"images":{"web":"levelrail/web:2"}}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		runs, err := db.ListReleaseGroupRuns(ctx, "shop", 1)
		if err != nil || len(runs) != 1 || time.Now().After(deadline) {
			t.Fatalf("run = %+v, %v, want %s", runs, err, want)
		}
		if runs[0].Status == want {
			return runs[0]
		}
	}
}

func TestReleaseGroupProtectedRunWaitsAndCancelWithdraws(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	ctx := context.Background()
	run := startProtectedRun(t, rt, db, cookie, deploy.GroupRunWaiting)
	pending, err := db.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, "web")
	if err != nil || len(pending) != 1 || pending[0].BatchID != run.ID {
		t.Fatalf("approvals = %+v, %v", pending, err)
	}
	const pinned = "levelrail/web:2@sha256:abc"
	if step := toReleaseGroupRun(run).Steps[0]; step.Image != pinned || pending[0].Image != pinned {
		t.Fatalf("step image = %q, approval image = %q, want both %q", step.Image, pending[0].Image, pinned)
	}
	if rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/deploy-approvals/"+pending[0].ID+"/approve", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("starter approving = %d %s", rec.Code, rec.Body.String())
	}
	if rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/release-groups/shop/runs/"+run.ID+"/cancel", ""); rec.Code != http.StatusAccepted {
		t.Fatalf("cancel = %d %s", rec.Code, rec.Body.String())
	}
	if left, err := db.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, "web"); err != nil || len(left) != 0 {
		t.Fatalf("approvals after cancel = %+v, %v", left, err)
	}
	if svc, err := db.GetDesiredService(ctx, "web"); err != nil || svc.Image != "levelrail/web:1" {
		t.Fatalf("image changed: %+v, %v", svc, err)
	}
}

func TestReleaseGroupUnresolvableTagAsksNobody(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, stubResolver{err: errors.New("registry down")})
	run := startProtectedRun(t, rt, db, cookie, deploy.GroupRunFailed)
	if step := toReleaseGroupRun(run).Steps[0]; !strings.Contains(step.Error, "digest") {
		t.Fatalf("step = %+v", step)
	}
	if pending, err := db.ListDeployApprovals(context.Background(), "", "web"); err != nil || len(pending) != 0 {
		t.Fatalf("approvals = %+v, %v, want none", pending, err)
	}
}

type localTagResolver struct{ id string }

func (l localTagResolver) ResolveImage(_ context.Context, ref string, _ *docker.RegistryAuth, _ bool) (docker.ResolvedImage, error) {
	return docker.ResolvedImage{Ref: ref, LocalID: l.id, Source: docker.ImageSourceCache}, nil
}

func TestReleaseGroupLocalTagMovedAfterApprovalIsRefused(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, localTagResolver{id: "sha256:one"})
	step := toReleaseGroupRun(startProtectedRun(t, rt, db, cookie, deploy.GroupRunWaiting)).Steps[0]
	step.Approved = true
	if err := rt.releaseImageUnchanged(context.Background(), step); err != nil {
		t.Fatalf("unchanged tag = %v", err)
	}
	rt.imageResolver = localTagResolver{id: "sha256:two"}
	if _, err := (releaseGroupTarget{rt: rt}).Deploy(context.Background(), step); err == nil || !strings.Contains(err.Error(), "other content") {
		t.Fatalf("moved tag = %v, want a refusal", err)
	}
}

// lockProbe reports whether the release group lock was free while a channel was told.
type lockProbe struct{ free chan bool }

func (p lockProbe) SendApprovalRequest(context.Context, alerting.NotificationChannel, alerting.ApprovalRequestInfo) error {
	free := releaseGroupStart.TryLock()
	if free {
		releaseGroupStart.Unlock()
	}
	p.free <- free
	return nil
}

func TestReleaseGroupNotifiesApproversWithoutTheLock(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	adb := newTestAlertingDB(t)
	rt.notificationChannels = adb
	if err := adb.SaveNotificationChannel(context.Background(), alerting.NotificationChannel{ID: "chn_a", Name: "ops", Kind: alerting.NotifySlack,
		NotifyURL: "https://hooks.example.com/x", Enabled: true, InteractiveApprovals: true}); err != nil {
		t.Fatal(err)
	}
	probe := lockProbe{free: make(chan bool, 1)}
	rt.approvalChatNotifier = probe
	startProtectedRun(t, rt, db, cookie, deploy.GroupRunWaiting)
	select {
	case free := <-probe.free:
		if !free {
			t.Fatal("the notification went out under the release group lock")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nobody was notified")
	}
}

// unsavedRuns fails the save of a run in one status.
type unsavedRuns struct {
	*store.DB
	status string
}

func (u unsavedRuns) SaveReleaseGroupRun(ctx context.Context, r store.ReleaseGroupRun) error {
	if r.Status == u.status {
		return errors.New("disk full")
	}
	return u.DB.SaveReleaseGroupRun(ctx, r)
}

func TestReleaseGroupUnsavedStateStopsTheRun(t *testing.T) {
	ctx := context.Background()
	t.Run("start", func(t *testing.T) {
		rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
		rt.gitSources = unsavedRuns{db, deploy.GroupRunRunning}
		if err := db.SaveReleaseGroup(ctx, store.ReleaseGroup{Name: "shop", Apps: []string{"web"}, HealthTimeoutSeconds: 30}); err != nil {
			t.Fatal(err)
		}
		rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/release-groups/shop/runs", `{"images":{"web":"nginx:2"}}`)
		if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "disk full") {
			t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
		}
		if svc, err := db.GetDesiredService(ctx, "web"); err != nil || svc.Image != "nginx:1" {
			t.Fatalf("deployed anyway: %+v, %v", svc, err)
		}
	})
	t.Run("waiting", func(t *testing.T) {
		rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
		rt.gitSources = unsavedRuns{db, deploy.GroupRunWaiting}
		startProtectedRun(t, rt, db, cookie, deploy.GroupRunFailed)
		if left, err := db.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, "web"); err != nil || len(left) != 0 {
			t.Fatalf("approvals of a run nobody can find = %+v, %v", left, err)
		}
	})
	t.Run("cancel", func(t *testing.T) {
		rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
		run := startProtectedRun(t, rt, db, cookie, deploy.GroupRunWaiting)
		rt.gitSources = unsavedRuns{db, deploy.GroupRunCancelled}
		if rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/release-groups/shop/runs/"+run.ID+"/cancel", ""); rec.Code != http.StatusInternalServerError {
			t.Fatalf("cancel = %d %s, want a failure the caller sees", rec.Code, rec.Body.String())
		}
	})
}
