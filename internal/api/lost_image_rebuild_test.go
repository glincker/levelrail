package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// seedLostBuild records a webhook build that produced ref with local image ID id, as finishDeploy does.
func seedLostBuild(t *testing.T, db *store.DB, source, ref, sha, id string) (store.DeployAttempt, store.DesiredService) {
	t.Helper()
	ctx := context.Background()
	a := store.DeployAttempt{ID: "da_built_" + sha, ServiceName: "web", Image: ref, CommitSHA: sha, Source: source, Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now()}
	if err := db.SaveDeployAttempt(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDeployAttemptDigest(ctx, a.ID, id, store.DigestReasonLocalBuild); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordRolloutFailure(ctx, "web", ref, "the built image is gone"); err != nil {
		t.Fatal(err)
	}
	return a, store.DesiredService{Name: "web", Image: ref, ImageID: id, ImageIDRef: ref, Port: 3000}
}

func rebuildsOf(t *testing.T, db *store.DB, builtID string) []store.DeployAttempt {
	t.Helper()
	all, err := db.ListDeployAttempts(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	var out []store.DeployAttempt
	for _, a := range all {
		if a.RerunOf == builtID {
			out = append(out, a)
		}
	}
	return out
}

func TestLostBuiltImageRebuildsTheSameCommitOnce(t *testing.T) {
	rt, db, gb, _ := newWebhookQueueRouter(t)
	ctx := context.Background()
	built, desired := seedLostBuild(t, db, store.DeployAttemptSourceWebhook, "web:sha1", "sha1", "sha256:built")

	v := rt.BuiltImageLost(ctx, desired)
	if !v.BuiltHere || !strings.Contains(v.Next, "rebuild of commit sha1 was queued") {
		t.Fatalf("verdict = %+v, want a queued rebuild", v)
	}
	again := rt.BuiltImageLost(ctx, desired)
	if !again.BuiltHere || !strings.Contains(again.Next, "in progress") {
		t.Fatalf("second pass verdict = %+v, want the rebuild in progress", again)
	}
	re := rebuildsOf(t, db, built.ID)
	if len(re) != 1 || re[0].CommitSHA != "sha1" || re[0].Image != "web:sha1" || re[0].Source != store.DeployAttemptSourceWebhook {
		t.Fatalf("rebuild attempts = %+v, want one webhook rebuild of sha1", re)
	}
	if got := gb.awaitStart(t); got != re[0].ID {
		t.Fatalf("queue ran %s, want the rebuild %s", got, re[0].ID)
	}
	gb.release <- struct{}{}
	awaitAttemptStatus(t, db, re[0].ID, store.DeployAttemptStatusSucceeded)

	// The claim is stored, so a removed rebuild (or a restarted control plane) never loops.
	after := NewRouter(nil, testBrand(), db, WithBuilder(gb), WithDeploySafety(db, nil))
	last := after.BuiltImageLost(ctx, desired)
	if !last.BuiltHere || !strings.Contains(last.Next, "already rebuilt once") {
		t.Fatalf("verdict after the rebuild = %+v, want no second rebuild", last)
	}
	if n := len(rebuildsOf(t, db, built.ID)); n != 1 {
		t.Fatalf("rebuilds = %d, want 1", n)
	}
	events, err := db.ListAppEvents(ctx, "web", nil, time.Time{}, []string{store.AppEventImageRebuild}, 0)
	if err != nil || len(events) != 1 || !strings.Contains(events[0].Title, "rebuilding commit sha1") {
		t.Fatalf("events = %+v, %v", events, err)
	}
}

func TestLostImageNeedsAStoredLocalBuild(t *testing.T) {
	rt, db, _, _ := newWebhookQueueRouter(t)
	ctx := context.Background()
	_, desired := seedLostBuild(t, db, store.DeployAttemptSourceWebhook, "web:sha1", "sha1", "sha256:built")

	other := desired
	other.ImageID = "sha256:someone-else"
	if v := rt.BuiltImageLost(ctx, other); v.BuiltHere {
		t.Fatalf("verdict = %+v: a different local image ID is not this build", v)
	}
	registry := store.DesiredService{Name: "web", Image: "ghcr.io/acme/web:typo", Port: 3000}
	if v := rt.BuiltImageLost(ctx, registry); v.BuiltHere {
		t.Fatalf("verdict = %+v: a registry image with a bad tag must keep the pull path", v)
	}
}

func TestLostImageReportsWithoutRebuilding(t *testing.T) {
	t.Run("upload", func(t *testing.T) {
		rt, db, _, _ := newWebhookQueueRouter(t)
		built, desired := seedLostBuild(t, db, store.DeployAttemptSourceUpload, "web:up1", "up1", "sha256:up")
		v := rt.BuiltImageLost(context.Background(), desired)
		if !v.BuiltHere || !strings.Contains(v.Next, "uploaded directory") {
			t.Fatalf("verdict = %+v", v)
		}
		if n := len(rebuildsOf(t, db, built.ID)); n != 0 {
			t.Fatalf("rebuilds = %d, want 0", n)
		}
	})
	t.Run("setting off", func(t *testing.T) {
		t.Setenv("APP_REBUILD_LOST_IMAGES", "false")
		rt, db, _, _ := newWebhookQueueRouter(t)
		built, desired := seedLostBuild(t, db, store.DeployAttemptSourceWebhook, "web:sha2", "sha2", "sha256:b2")
		v := rt.BuiltImageLost(context.Background(), desired)
		if !v.BuiltHere || !strings.Contains(v.Next, "deploys.rebuild_lost_images") {
			t.Fatalf("verdict = %+v", v)
		}
		if n := len(rebuildsOf(t, db, built.ID)); n != 0 {
			t.Fatalf("rebuilds = %d, want 0", n)
		}
	})
}

func TestLostImageRebuildKeepsTheDeployCursorHistory(t *testing.T) {
	rt, db, _, _ := newWebhookQueueRouter(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	if err := db.AdvanceDeployCursor(ctx, "web", store.DeployOrder{Sequence: 1, Automatic: true, CommitSHA: "sha1", Before: "sha0", CommitAt: at}); err != nil {
		t.Fatal(err)
	}
	built, desired := seedLostBuild(t, db, store.DeployAttemptSourceWebhook, "web:sha1", "sha1", "sha256:built")
	if v := rt.BuiltImageLost(ctx, desired); !strings.Contains(v.Next, "was queued") {
		t.Fatalf("verdict = %+v", v)
	}
	re := rebuildsOf(t, db, built.ID)
	if len(re) != 1 {
		t.Fatalf("rebuilds = %+v", re)
	}
	hr, ok := queuedRequest(re[0])
	if !ok || hr.Before != "sha0" || !hr.CommitAt.Equal(at) {
		t.Fatalf("held request = %+v, want before sha0 and the commit time", hr)
	}
}

func TestLostImageNotRebuiltWhenUnsafe(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, rt *Router, db *store.DB)
		want  string
	}{
		{"newer push still fetching", func(_ *testing.T, rt *Router, _ *store.DB) { rt.startingDeploys["web"] = 1 }, "newer deploy is starting"},
		{"rolled back to another commit", func(t *testing.T, _ *Router, db *store.DB) {
			if err := db.AdvanceDeployCursor(context.Background(), "web", store.DeployOrder{Sequence: 1, Automatic: true, CommitSHA: "sha9"}); err != nil {
				t.Fatal(err)
			}
		}, "last deployed from another commit"},
		{"auto deploy off", func(t *testing.T, _ *Router, db *store.DB) {
			if err := db.SetGitSourceTriggerMode(context.Background(), "web", "manual"); err != nil {
				t.Fatal(err)
			}
		}, "Automatic deploys are off"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, _, _ := newWebhookQueueRouter(t)
			built, desired := seedLostBuild(t, db, store.DeployAttemptSourceWebhook, "web:sha1", "sha1", "sha256:built")
			tc.setup(t, rt, db)
			v := rt.BuiltImageLost(context.Background(), desired)
			if !v.BuiltHere || !strings.Contains(v.Next, tc.want) {
				t.Fatalf("verdict = %+v, want %q", v, tc.want)
			}
			if n := len(rebuildsOf(t, db, built.ID)); n != 0 {
				t.Fatalf("rebuilds = %d, want 0", n)
			}
		})
	}
}

// An unreadable freeze must not burn the one-time claim, so a later pass still rebuilds.
func TestLostImageFreezeLookupFailureKeepsClaimFree(t *testing.T) {
	rt, db, _, _ := newWebhookQueueRouter(t)
	ctx := context.Background()
	built, desired := seedLostBuild(t, db, store.DeployAttemptSourceWebhook, "web:sha1", "sha1", "sha256:built")
	good := rt.deploySafety
	rt.deploySafety = lookupFailFreezeStore{good}
	if v := rt.BuiltImageLost(ctx, desired); strings.Contains(v.Next, "was queued") {
		t.Fatalf("verdict = %+v, want no rebuild while the freeze is unreadable", v)
	}
	if events, _ := db.ListAppEvents(ctx, "web", nil, time.Time{}, []string{store.AppEventImageRebuild}, 0); len(events) != 0 {
		t.Fatalf("claim events = %+v, want none", events)
	}
	rt.deploySafety = good
	if v := rt.BuiltImageLost(ctx, desired); !strings.Contains(v.Next, "was queued") || len(rebuildsOf(t, db, built.ID)) != 1 {
		t.Fatalf("verdict after recovery = %+v", v)
	}
}

// A freeze that turns unreadable after the precheck must release the claim so the rebuild is retried.
func TestLostImageHoldFailureAfterPrecheckKeepsClaimFree(t *testing.T) {
	rt, db, _, _ := newWebhookQueueRouter(t)
	ctx := context.Background()
	built, desired := seedLostBuild(t, db, store.DeployAttemptSourceWebhook, "web:sha1", "sha1", "sha256:built")
	good := rt.deploySafety
	rt.deploySafety = &failAfterFreezeStore{DeploySafetyStore: good, okCalls: 1}
	if v := rt.BuiltImageLost(ctx, desired); strings.Contains(v.Next, "was queued") {
		t.Fatalf("verdict = %+v, want no rebuild while the hold fails", v)
	}
	claimed, err := rebuildClaimed(ctx, rt.appEvents(), "web", desired.Image)
	if err != nil || claimed {
		t.Fatalf("claimed = %v, err = %v, want a free claim", claimed, err)
	}
	rt.deploySafety = good
	if v := rt.BuiltImageLost(ctx, desired); !strings.Contains(v.Next, "was queued") || len(rebuildsOf(t, db, built.ID)) != 1 {
		t.Fatalf("verdict after recovery = %+v", v)
	}
}

// failAfterFreezeStore lets the first window lookups through, then fails like a store that went down.
type failAfterFreezeStore struct {
	DeploySafetyStore
	okCalls int
}

func (s *failAfterFreezeStore) ListDeployFreezeWindows(ctx context.Context, names ...string) ([]store.DeployFreezeWindow, error) {
	if s.okCalls > 0 {
		s.okCalls--
		return s.DeploySafetyStore.ListDeployFreezeWindows(ctx, names...)
	}
	return nil, errors.New("freeze lookup down")
}
