package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

func setRetryJitterZero(t *testing.T) {
	t.Helper()
	prev := retryJitter
	retryJitter = func() float64 { return 0 }
	t.Cleanup(func() { retryJitter = prev })
}

// orderBuilder records the order each build was started with.
type orderBuilder struct {
	*gateBuilder
	orders chan store.DeployOrder
}

func (o *orderBuilder) Deploy(_ context.Context, req deploy.Request, _ func(build.ProgressEvent)) (string, error) {
	if req.Order != nil {
		o.orders <- *req.Order
	}
	return "", errors.New("stop")
}

func TestRetryOfOlderCommitKeepsItsOrderAndCannotOvertakeANewerOne(t *testing.T) {
	ctx := context.Background()
	rt, db, _, _ := newWebhookQueueRouter(t)
	ob := &orderBuilder{gateBuilder: newGateBuilder(), orders: make(chan store.DeployOrder, 1)}
	rt.builder = ob
	seqA, _ := db.NextDeploySequence(ctx, "web")
	seqB, _ := db.NextDeploySequence(ctx, "web")
	// Commit B (a later trigger) is the one running now.
	if err := db.AdvanceDeployCursor(ctx, "web", store.DeployOrder{Sequence: seqB, Automatic: true, CommitSHA: sha40b}); err != nil {
		t.Fatal(err)
	}
	hr := deploy.HeldRequest{Kind: deploy.HeldKindGit, CheckoutRef: sha40a, CommitLabel: sha40a, CommitSHA: sha40a, Sequence: seqA, Retry: &deploy.RetryInfo{Attempt: 1, Max: 2}}
	_ = rt.replayGitDeploy(ctx, "", "web", hr)
	got := <-ob.orders
	if got.Sequence != seqA {
		t.Fatalf("retry order sequence = %d, want the original %d, not a fresh one", got.Sequence, seqA)
	}
	cursor, err := db.GetDeployCursor(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if err := deploy.CheckOrder(cursor, got); !errors.Is(err, deploy.ErrSuperseded) {
		t.Fatalf("CheckOrder = %v, want the retry of the older commit superseded", err)
	}
}

func TestRetryQueuedCarriesTheOriginalSequence(t *testing.T) {
	ctx := context.Background()
	rt, db, _, _ := newWebhookQueueRouter(t)
	a := seedFailedAttempt(t, db, "da_seq", store.DeployAttemptSourceWebhook, sha40a, rateLimitErr, "")
	if a.Sequence != 1 || !rt.scheduleAutoRetry(ctx, a.ID, rateLimitErr) {
		t.Fatal("no retry queued")
	}
	hr, ok := queuedRequest(retriesOf(t, db, a.ID)[0])
	if !ok || hr.Sequence != 1 || hr.Retry.FirstAt.IsZero() {
		t.Fatalf("held request = %+v", hr)
	}
}

func TestRetryRefusesWhatCannotBeReplayedSafely(t *testing.T) {
	ctx := context.Background()
	t.Run("tag is not a full sha", func(t *testing.T) {
		rt, db, _, _ := newWebhookQueueRouter(t)
		seedFailedAttempt(t, db, "da_tag", store.DeployAttemptSourceWebhook, "v1.2.3", rateLimitErr, "")
		if rt.scheduleAutoRetry(ctx, "da_tag", rateLimitErr) {
			t.Fatal("retried a tag deploy")
		}
	})
	t.Run("failed at the deploy step", func(t *testing.T) {
		rt, db, _, _ := newWebhookQueueRouter(t)
		seedFailedAttempt(t, db, "da_dep", store.DeployAttemptSourceWebhook, sha40a, rateLimitErr, "")
		if err := db.SaveDeployTraceStep(ctx, store.DeployTraceStep{AttemptID: "da_dep", Step: "deploying", Status: "running", StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if rt.scheduleAutoRetry(ctx, "da_dep", rateLimitErr) {
			t.Fatal("retried a deploy that reached the deploy step")
		}
	})
	t.Run("credential problem is not retried", func(t *testing.T) {
		rt, db, _, _ := newWebhookQueueRouter(t)
		msg := "error pushing image: failed to push registry.local/web: push access denied, repository does not exist or may require authorization"
		seedFailedAttempt(t, db, "da_auth", store.DeployAttemptSourceWebhook, sha40a, msg, "")
		if rt.scheduleAutoRetry(ctx, "da_auth", msg) {
			t.Fatal("retried a registry credential failure")
		}
	})
}

func TestRetryStartRechecksProtectionAndSendsTheHeldNotice(t *testing.T) {
	t.Setenv("APP_DEPLOY_AUTO_RETRY_BACKOFF_SECONDS", "1")
	setRetryJitterZero(t)
	ctx := context.Background()
	notifier := &fakeDeployNotifier{}
	rt, db, _, _ := newWebhookQueueRouter(t, WithDeployNotifier(notifier))
	seedFailedAttempt(t, db, "da_p", store.DeployAttemptSourceWebhook, sha40a, rateLimitErr, "")
	if !rt.scheduleAutoRetry(ctx, "da_p", rateLimitErr) {
		t.Fatal("no retry queued")
	}
	// The app moves into a protected environment while the retry waits.
	if err := db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1", CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env-prod", ProjectID: "p1", Name: "production", Protected: true, CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web", "env-prod"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1300 * time.Millisecond)
	if started := rt.startQueued(ctx); len(started) != 0 {
		t.Fatalf("a retry started in a protected environment: %+v", started)
	}
	if got := attemptStatus(t, db, retriesOf(t, db, "da_p")[0].ID).Status; got != store.DeployAttemptStatusCanceled {
		t.Fatalf("retry status = %s, want canceled", got)
	}
	calls := notifier.snapshot()
	if len(calls) != 1 || calls[0].ev.Succeeded || calls[0].ev.AttemptID != "da_p" || !strings.Contains(calls[0].ev.Error, "toomanyrequests") {
		t.Fatalf("notifications = %+v, want the held back failure notice", calls)
	}
}

func TestRetrySupersededSendsTheHeldNotice(t *testing.T) {
	ctx := context.Background()
	notifier := &fakeDeployNotifier{}
	rt, db, _, _ := newWebhookQueueRouter(t, WithDeployNotifier(notifier))
	seedFailedAttempt(t, db, "da_old", store.DeployAttemptSourceWebhook, sha40a, rateLimitErr, "")
	if !rt.scheduleAutoRetry(ctx, "da_old", rateLimitErr) {
		t.Fatal("no retry queued")
	}
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "da_push", ServiceName: "web", Image: "web:" + sha40b, CommitSHA: sha40b, Source: store.DeployAttemptSourceWebhook, Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now().Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
	rt.startQueued(ctx)
	if calls := notifier.snapshot(); len(calls) != 1 || calls[0].ev.Succeeded || calls[0].ev.AttemptID != "da_old" {
		t.Fatalf("notifications = %+v, want the held back failure notice", calls)
	}
}

func TestRetryCapsInFlightWaitAndRegistrySpacing(t *testing.T) {
	ctx := context.Background()
	setRetryJitterZero(t)
	t.Run("global cap", func(t *testing.T) {
		t.Setenv("APP_DEPLOY_AUTO_RETRY_MAX_IN_FLIGHT", "1")
		rt, db, _, _ := newWebhookQueueRouter(t)
		seedFailedAttempt(t, db, "da_1", store.DeployAttemptSourceWebhook, sha40a, rateLimitErr, "")
		if !rt.scheduleAutoRetry(ctx, "da_1", rateLimitErr) {
			t.Fatal("first retry not queued")
		}
		// Started after the first retry, so the newer-deploy check does not hide the cap.
		if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "da_2", ServiceName: "web", Image: "web:" + sha40b, CommitSHA: sha40b, Source: store.DeployAttemptSourceWebhook, Status: store.DeployAttemptStatusFailed, StartedAt: time.Now().Add(time.Minute), Sequence: 2}); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishDeployAttempt(ctx, "da_2", store.DeployAttemptStatusFailed, time.Now(), rateLimitErr); err != nil {
			t.Fatal(err)
		}
		if rt.scheduleAutoRetry(ctx, "da_2", rateLimitErr) {
			t.Fatal("second retry queued past the in flight cap")
		}
	})
	t.Run("total wait", func(t *testing.T) {
		t.Setenv("APP_DEPLOY_AUTO_RETRY_BACKOFF_SECONDS", "3600")
		t.Setenv("APP_DEPLOY_AUTO_RETRY_MAX_WAIT_SECONDS", "600")
		rt, db, _, _ := newWebhookQueueRouter(t)
		seedFailedAttempt(t, db, "da_w", store.DeployAttemptSourceWebhook, sha40a, rateLimitErr, "")
		if rt.scheduleAutoRetry(ctx, "da_w", rateLimitErr) {
			t.Fatal("queued a retry that starts after the wait limit")
		}
	})
	t.Run("registry spacing", func(t *testing.T) {
		t.Setenv("APP_DEPLOY_AUTO_RETRY_REGISTRY_COOLDOWN_SECONDS", "300")
		rt, db, _, _ := newWebhookQueueRouter(t)
		rt.retryRegistryNext = map[string]time.Time{"docker.io": time.Now().Add(10 * time.Minute)}
		seedFailedAttempt(t, db, "da_r", store.DeployAttemptSourceWebhook, sha40a, rateLimitErr, "")
		if !rt.scheduleAutoRetry(ctx, "da_r", rateLimitErr) {
			t.Fatal("no retry queued")
		}
		res := toDeployAttemptResource(retriesOf(t, db, "da_r")[0])
		if res.Retry == nil || res.Retry.NextAt == nil || time.Until(*res.Retry.NextAt) < 14*time.Minute {
			t.Fatalf("next_at = %+v, want spaced a cooldown after the last retry on that registry", res.Retry)
		}
	})
}
