package api

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/failure"
	"github.com/glincker/levelrail/internal/store"
)

// Retries only run for full commit ids, so the fixtures use real length ones.
var (
	sha40a = strings.Repeat("a", 40)
	sha40b = strings.Repeat("b", 40)
)

const rateLimitErr = "pull access: toomanyrequests: You have reached your pull rate limit"

// seedFailedAttempt records a failed webhook deploy of sha with errMsg, started a minute ago.
func seedFailedAttempt(t *testing.T, db *store.DB, id, source, sha, errMsg string, held string) store.DeployAttempt {
	t.Helper()
	ctx := context.Background()
	a := store.DeployAttempt{ID: id, ServiceName: "web", Image: "web:" + sha, CommitSHA: sha, Source: source, Status: store.DeployAttemptStatusFailed, StartedAt: time.Now().Add(-time.Minute), HeldRequest: held, Sequence: 1}
	if err := db.SaveDeployAttempt(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishDeployAttempt(ctx, id, store.DeployAttemptStatusFailed, time.Now(), errMsg); err != nil {
		t.Fatal(err)
	}
	return a
}

func retriesOf(t *testing.T, db *store.DB, id string) []store.DeployAttempt {
	t.Helper()
	all, err := db.ListDeployAttempts(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	var out []store.DeployAttempt
	for _, a := range all {
		if a.RerunOf == id {
			out = append(out, a)
		}
	}
	return out
}

func TestRetryOnlyAllowListedCodes(t *testing.T) {
	cases := []struct {
		name, err string
		want      bool
	}{
		{"rate limit", rateLimitErr, true},
		{"git host", "git host unreachable: could not resolve host", true},
		{"registry push", "error pushing image: failed to push registry.local/web", true},
		{"docker daemon", "cannot connect to the docker daemon at unix:///var/run/docker.sock", true},
		{"dockerfile error", "failed to read dockerfile: open Dockerfile: no such file", false},
		{"lockfile", "npm ci can only install packages when your package.json and package-lock.json are in sync", false},
		{"disk full", "write /var/lib/docker: no space left on device", false},
		{"image corrupt", "image is corrupt: digest mismatch", false},
		{"out of memory", "build failed: exit code 137", false},
		{"unknown", "something odd happened", false},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, _, _ := newWebhookQueueRouter(t)
			id := fmt.Sprintf("da_f%d", i)
			seedFailedAttempt(t, db, id, store.DeployAttemptSourceWebhook, sha40a, tc.err, "")
			got := rt.scheduleAutoRetry(context.Background(), id, tc.err)
			if got != tc.want || (len(retriesOf(t, db, id)) == 1) != tc.want {
				t.Fatalf("scheduled = %v with %d rows, want %v", got, len(retriesOf(t, db, id)), tc.want)
			}
		})
	}
}

func TestRetryPolicyAllowListIsExactlyTheNetworkClasses(t *testing.T) {
	for _, code := range []string{failure.CodeRegistryRateLimited, failure.CodeGitHostUnreachable, failure.CodeRegistryPushFailed, failure.CodeDockerUnreachable} {
		if !failure.AutoRetryAllowed(code) {
			t.Fatalf("%s must retry", code)
		}
	}
	for _, code := range []string{failure.CodeDockerfileError, failure.CodeDiskFull, failure.CodeImageCorrupt, failure.CodeNodeOutOfRoom, failure.CodeBuiltImageMissing, failure.CodeUnknown, failure.CodeFreezeWindow} {
		if failure.AutoRetryAllowed(code) {
			t.Fatalf("%s must never retry", code)
		}
	}
}

func TestRetryQueuesLinkedDelayedAttempt(t *testing.T) {
	rt, db, _, _ := newWebhookQueueRouter(t)
	retryJitter = func() float64 { return 0 }
	prev := retryJitter
	t.Cleanup(func() { retryJitter = prev })
	seedFailedAttempt(t, db, "da_first", store.DeployAttemptSourceWebhook, sha40a, rateLimitErr, "")
	if !rt.scheduleAutoRetry(context.Background(), "da_first", rateLimitErr) {
		t.Fatal("no retry queued")
	}
	rows := retriesOf(t, db, "da_first")
	if len(rows) != 1 || rows[0].Status != store.DeployAttemptStatusQueued || rows[0].CommitSHA != sha40a || rows[0].Source != store.DeployAttemptSourceWebhook {
		t.Fatalf("retry rows = %+v", rows)
	}
	res := toDeployAttemptResource(rows[0])
	if res.Retry == nil || res.Retry.Attempt != 1 || res.Retry.Max != 2 || res.Retry.Code != failure.CodeRegistryRateLimited || res.Retry.NextAt == nil {
		t.Fatalf("retry resource = %+v", res.Retry)
	}
	if d := time.Until(*res.Retry.NextAt); d < 50*time.Second || d > 61*time.Second {
		t.Fatalf("first retry waits %v, want about the 60s base backoff", d)
	}
	// Backing off, it neither starts nor blocks a new deploy of the app.
	if started := rt.startQueued(context.Background()); len(started) != 0 {
		t.Fatalf("started %d before the backoff ended", len(started))
	}
	if rt.deployBlocker(context.Background(), "web") {
		t.Fatal("a waiting retry blocks the app")
	}
}

func TestRetryStopsAtTheConfiguredMax(t *testing.T) {
	rt, db, _, _ := newWebhookQueueRouter(t)
	held := `{"kind":"git","retry":{"attempt":2,"max":2,"code":"registry_rate_limited","next_at":"2026-12-05T10:00:00Z"}}`
	seedFailedAttempt(t, db, "da_third", store.DeployAttemptSourceWebhook, sha40a, rateLimitErr, held)
	if rt.scheduleAutoRetry(context.Background(), "da_third", rateLimitErr) || len(retriesOf(t, db, "da_third")) != 0 {
		t.Fatal("a third retry was queued with a max of 2")
	}
}

func TestRetrySkipsWhenNewerDeploy(t *testing.T) {
	t.Run("at schedule time", func(t *testing.T) {
		rt, db, _, _ := newWebhookQueueRouter(t)
		seedFailedAttempt(t, db, "da_old", store.DeployAttemptSourceWebhook, sha40a, rateLimitErr, "")
		if err := db.SaveDeployAttempt(context.Background(), store.DeployAttempt{ID: "da_new", ServiceName: "web", Image: "web:" + sha40b, CommitSHA: sha40b, Source: store.DeployAttemptSourceWebhook, Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if rt.scheduleAutoRetry(context.Background(), "da_old", rateLimitErr) {
			t.Fatal("retried an older commit over a newer deploy")
		}
	})
	t.Run("while backing off", func(t *testing.T) {
		rt, db, _, _ := newWebhookQueueRouter(t)
		seedFailedAttempt(t, db, "da_old", store.DeployAttemptSourceWebhook, sha40a, rateLimitErr, "")
		if !rt.scheduleAutoRetry(context.Background(), "da_old", rateLimitErr) {
			t.Fatal("no retry queued")
		}
		retry := retriesOf(t, db, "da_old")[0]
		if err := db.SaveDeployAttempt(context.Background(), store.DeployAttempt{ID: "da_push", ServiceName: "web", Image: "web:" + sha40b, CommitSHA: sha40b, Source: store.DeployAttemptSourceWebhook, Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now().Add(time.Second)}); err != nil {
			t.Fatal(err)
		}
		rt.startQueued(context.Background())
		got := attemptStatus(t, db, retry.ID)
		if got.Status != store.DeployAttemptStatusSuperseded || got.SupersededBy != "da_push" {
			t.Fatalf("retry = %s by %q, want superseded by the newer deploy", got.Status, got.SupersededBy)
		}
	})
}

func TestRetryKeepsFreezeAndApproval(t *testing.T) {
	ctx := context.Background()
	t.Run("freeze window keeps the due retry waiting", func(t *testing.T) {
		t.Setenv("APP_DEPLOY_AUTO_RETRY_BACKOFF_SECONDS", "1")
		rt, db, _, _ := newWebhookQueueRouter(t)
		if _, err := db.ReplaceDeployFreezeWindows(ctx, store.DeployFreezeScopeApp("web"), []store.DeployFreezeWindow{{Cron: "* * * * *", Duration: time.Hour, Timezone: "UTC", Reason: "test"}}); err != nil {
			t.Fatal(err)
		}
		seedFailedAttempt(t, db, "da_fz", store.DeployAttemptSourceWebhook, sha40a, rateLimitErr, "")
		if !rt.scheduleAutoRetry(ctx, "da_fz", rateLimitErr) {
			t.Fatal("no retry recorded")
		}
		time.Sleep(1300 * time.Millisecond)
		if started := rt.startQueued(ctx); len(started) != 0 {
			t.Fatalf("a due retry started inside a freeze window: %+v", started)
		}
		rows := retriesOf(t, db, "da_fz")
		if len(rows) != 1 || rows[0].Status != store.DeployAttemptStatusQueued {
			t.Fatalf("rows = %+v, want one retry still queued", rows)
		}
		if hr, ok := queuedRequest(rows[0]); !ok || hr.FreezeNote != "" {
			t.Fatalf("held request = %+v, a retry must never carry a freeze override", hr)
		}
	})
	t.Run("emergency lock refuses", func(t *testing.T) {
		rt, db, _, _ := newWebhookQueueRouter(t)
		if err := db.SetEmergencyLock(ctx, "tester", "test", time.Now()); err != nil {
			t.Fatal(err)
		}
		seedFailedAttempt(t, db, "da_lk", store.DeployAttemptSourceWebhook, sha40a, rateLimitErr, "")
		if rt.scheduleAutoRetry(ctx, "da_lk", rateLimitErr) {
			t.Fatal("retried under an emergency lock")
		}
	})
}

func TestRetryNeverRerunsMigration(t *testing.T) {
	rt, db, _, _ := newWebhookQueueRouter(t)
	ctx := context.Background()
	seedFailedAttempt(t, db, "da_mig", store.DeployAttemptSourceWebhook, sha40a, rateLimitErr, "")
	if err := db.RecordPreDeployRun(ctx, "web", "sha256:img", "hash"); err != nil {
		t.Fatal(err)
	}
	if rt.scheduleAutoRetry(ctx, "da_mig", rateLimitErr) || len(retriesOf(t, db, "da_mig")) != 0 {
		t.Fatal("retried a deploy whose pre-deploy command already ran")
	}
}

func TestRetryNeverReplaysRollbackManualOrCanceled(t *testing.T) {
	for _, source := range []string{store.DeployAttemptSourceAutoRollback, store.DeployAttemptSourceManual, store.DeployAttemptSourceImage, store.DeployAttemptSourceUpload} {
		t.Run(source, func(t *testing.T) {
			rt, db, _, _ := newWebhookQueueRouter(t)
			seedFailedAttempt(t, db, "da_src", source, sha40a, rateLimitErr, "")
			if rt.scheduleAutoRetry(context.Background(), "da_src", rateLimitErr) {
				t.Fatalf("retried a %s deploy", source)
			}
		})
	}
	t.Run("canceled", func(t *testing.T) {
		rt, db, _, _ := newWebhookQueueRouter(t)
		a := seedFailedAttempt(t, db, "da_cx", store.DeployAttemptSourceWebhook, sha40a, rateLimitErr, "")
		if _, err := db.CancelDeployAttempt(context.Background(), a.ID, store.DeployAttemptStatusFailed, "tester", time.Now()); err != nil {
			t.Fatal(err)
		}
		if rt.scheduleAutoRetry(context.Background(), a.ID, rateLimitErr) {
			t.Fatal("retried a canceled deploy")
		}
	})
}

func TestRetrySwitchAndMaxSettings(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"switch off": {"APP_DEPLOY_AUTO_RETRY": "false"},
		"max zero":   {"APP_DEPLOY_AUTO_RETRY_MAX": "0"},
	} {
		t.Run(name, func(t *testing.T) {
			for k, v := range env {
				t.Setenv(k, v)
			}
			rt, db, _, _ := newWebhookQueueRouter(t)
			seedFailedAttempt(t, db, "da_off", store.DeployAttemptSourceWebhook, sha40a, rateLimitErr, "")
			if rt.scheduleAutoRetry(context.Background(), "da_off", rateLimitErr) {
				t.Fatal("retried with auto retry off")
			}
		})
	}
}

// flakyBuilder fails its first failures builds with a rate limit, then builds for real.
type flakyBuilder struct {
	*gateBuilder
	mu       sync.Mutex
	calls    int
	failures int
}

func (f *flakyBuilder) Deploy(_ context.Context, req deploy.Request, _ func(build.ProgressEvent)) (string, error) {
	f.mu.Lock()
	f.calls++
	n := f.calls
	f.mu.Unlock()
	if n <= f.failures {
		return "", errors.New(rateLimitErr)
	}
	if req.Commit != nil {
		if err := req.Commit(); err != nil {
			return "", err
		}
	}
	return req.ImageRepo + ":" + req.CommitSHA, nil
}

func TestRetryFailingTwiceThenSucceedingGivesThreeLinkedAttemptsAndOneNotification(t *testing.T) {
	t.Setenv("APP_DEPLOY_AUTO_RETRY_BACKOFF_SECONDS", "1")
	t.Setenv("APP_DEPLOY_AUTO_RETRY_REGISTRY_COOLDOWN_SECONDS", "0")
	retryJitter = func() float64 { return 0 }
	t.Cleanup(func() { retryJitter = rand.Float64 })
	db := openTestDB(t)
	fb := &flakyBuilder{gateBuilder: newGateBuilder(), failures: 2}
	t.Cleanup(func() { close(fb.stop) })
	notifier := &fakeDeployNotifier{}
	rt := NewRouter(nil, testBrand(), db, WithBuilder(fb), WithDeploySafety(db, nil), WithDeployNotifier(notifier))
	rt.fetch = newFakeFetch(t.TempDir(), nil).fetch
	seedWebApp(t, db)
	gs := store.GitSource{ServiceName: "web", RepoURL: "https://github.com/org/web.git", Branch: "main", BuildType: "dockerfile"}
	if err := db.SaveGitSource(context.Background(), gs); err != nil {
		t.Fatal(err)
	}
	rt.gitSourceSecrets = newFakeGitSourceSecrets()
	rt.gitSourceFetch = newFakeGitSourceFetch(&[]fakeGitSourceFetchCall{}, t.TempDir(), new(bool), nil)

	ctx := context.Background()
	rt.processGitPushWebhookPayload(ctx, "web", gs, pushPayload(sha40b), http.Header{})
	deadline := time.Now().Add(15 * time.Second)
	for {
		rt.DrainDeployQueue(ctx)
		all, _ := db.ListDeployAttempts(ctx, "web")
		done := 0
		for _, a := range all {
			if a.Status == store.DeployAttemptStatusSucceeded {
				done++
			}
		}
		if done == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no success in time: %+v", all)
		}
		time.Sleep(100 * time.Millisecond)
	}
	all, _ := db.ListDeployAttempts(ctx, "web")
	var webhook []store.DeployAttempt
	for _, a := range all {
		if a.Source == store.DeployAttemptSourceWebhook {
			webhook = append(webhook, a)
		}
	}
	if len(webhook) != 3 {
		t.Fatalf("attempts = %d, want 3: %+v", len(webhook), webhook)
	}
	byID := map[string]store.DeployAttempt{}
	for _, a := range webhook {
		byID[a.ID] = a
	}
	links := 0
	for _, a := range webhook {
		if _, ok := byID[a.RerunOf]; ok {
			links++
		}
	}
	if links != 2 {
		t.Fatalf("linked retries = %d, want 2", links)
	}
	// Success is announced from the rollout result, so stand in for the reconciler seeing it serve.
	var okImage string
	for _, a := range webhook {
		if a.Status == store.DeployAttemptStatusSucceeded {
			okImage = a.Image
		}
	}
	if err := db.RecordRollout(ctx, "web", okImage, store.RolloutStateServing, ""); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); len(notifier.snapshot()) == 0 && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	calls := notifier.snapshot()
	if len(calls) != 1 || !calls[0].ev.Succeeded {
		t.Fatalf("notifications = %+v, want exactly one success", calls)
	}
}
