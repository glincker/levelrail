package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

const refusedPushSHA = "2222222222222222222222222222222222222222"

// unreadableAppGroups fails every read, the state where a compose app cannot be told from a missing one.
type unreadableAppGroups struct{ AppGroupLister }

func (unreadableAppGroups) ListServicesByApp(context.Context, string) ([]store.DesiredService, error) {
	return nil, errReadFailed
}

func failProtectionReads(rt *Router) {
	rt.apps = envApps{rt.apps}
	rt.environments = failingEnvironments{rt.environments}
}

func failedAttempts(t *testing.T, db *store.DB, app string) []store.DeployAttempt {
	t.Helper()
	all, err := db.ListDeployAttempts(context.Background(), app)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.DeployAttempt
	for _, a := range all {
		if a.Status == store.DeployAttemptStatusFailed {
			out = append(out, a)
		}
	}
	return out
}

func seenHead(t *testing.T, db *store.DB, app string) string {
	t.Helper()
	rel, err := db.GetGitSourceReliability(context.Background(), app)
	if err != nil {
		t.Fatal(err)
	}
	return rel.LastSeenHead
}

func noteHead(t *testing.T, db *store.DB, app, sha string) {
	t.Helper()
	if err := db.NoteGitSourceHead(context.Background(), app, sha, time.Now(), false); err != nil {
		t.Fatal(err)
	}
}

// A push the server could not check is either left for the poller or shown as a failed attempt.
func TestPushRefusedByUnreadableProtectionIsNeverLost(t *testing.T) {
	branch := pushPayload(refusedPushSHA)
	for name, tc := range map[string]struct {
		body       []byte
		edit       func(*store.GitSource)
		first      bool
		wantHead   string
		wantFailed int
	}{
		"configured branch is left for the poller": {body: branch, wantHead: "aaa"},
		"first push has no head to go back to":     {body: branch, first: true, wantHead: refusedPushSHA, wantFailed: 1},
		"branch pattern":                           {body: branch, edit: func(gs *store.GitSource) { gs.BranchPattern = "ma*" }, wantFailed: 1},
		"tag":                                      {body: []byte(`{"ref":"refs/tags/v1.0.0","after":"` + refusedPushSHA + `"}`), edit: func(gs *store.GitSource) { gs.TriggerMode = "release" }, wantFailed: 1},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, gb, gs := newWebhookQueueRouter(t)
			rt.gitRel = db
			if !tc.first {
				noteHead(t, db, "web", "aaa")
			}
			failProtectionReads(rt)
			if tc.edit != nil {
				tc.edit(&gs)
			}
			status, msg := rt.processGitPushWebhookPayload(context.Background(), "web", gs, tc.body, http.Header{})
			if status != http.StatusServiceUnavailable {
				t.Fatalf("push = %d %q, want 503", status, msg)
			}
			gb.assertNoStart(t)
			failed := failedAttempts(t, db, "web")
			if len(failed) != tc.wantFailed {
				t.Fatalf("failed attempts = %+v, want %d", failed, tc.wantFailed)
			}
			for _, a := range failed {
				if a.CommitSHA != refusedPushSHA || strings.Contains(a.Error, "emergency lock") || strings.Contains(a.Error, "CI gate") {
					t.Errorf("attempt = %+v, want the pushed commit and a true reason", a)
				}
			}
			if got := seenHead(t, db, "web"); tc.wantHead != "" && got != tc.wantHead {
				t.Errorf("head = %q, want %q", got, tc.wantHead)
			}
		})
	}
}

func TestGatedPushRefusedByUnreadableProtectionIsDeferred(t *testing.T) {
	rt, db, fake, log := gateWebhookRigSafety(t)
	fake.set(`[{"name":"test","status":"success"}]`)
	noteHead(t, db, "web", gateSHA2)
	failProtectionReads(rt)
	if status, msg := rt.processGitPushWebhookPayload(context.Background(), "web", gatedPushSource(), gitLabPushBodyBefore(gateSHA, gateSHA2), http.Header{}); status != http.StatusAccepted {
		t.Fatalf("push = %d %q, want 202", status, msg)
	}
	waitGateBackground(t, rt)
	if len(log.seen()) > 0 {
		t.Fatalf("a refused deploy ran: %v", log.seen())
	}
	if got := seenHead(t, db, "web"); got != gateSHA2 {
		t.Errorf("head = %q, want it left for the poller", got)
	}
	failed := failedAttempts(t, db, "web")
	if len(failed) != 1 || strings.Contains(failed[0].Error, "emergency lock") {
		t.Fatalf("failed attempts = %+v, want one without the lock reason", failed)
	}
}

func TestEnqueueGitPushDeployTellsMissingFromUnreadable(t *testing.T) {
	rt, _, _, _ := newWebhookQueueRouter(t)
	if status, msg, _ := rt.enqueueGitPushDeploy(context.Background(), "ghost", deploy.HeldRequest{Kind: deploy.HeldKindGit, CheckoutRef: refusedPushSHA, CommitLabel: refusedPushSHA, CommitSHA: refusedPushSHA}); status != http.StatusNotFound {
		t.Fatalf("missing app = %d %q, want 404", status, msg)
	}
	rt.appGroups = unreadableAppGroups{rt.appGroups}
	if status, msg, _ := rt.enqueueGitPushDeploy(context.Background(), "ghost", deploy.HeldRequest{Kind: deploy.HeldKindGit, CheckoutRef: refusedPushSHA, CommitLabel: refusedPushSHA, CommitSHA: refusedPushSHA}); status != http.StatusInternalServerError {
		t.Fatalf("unreadable app = %d %q, want 500", status, msg)
	}
}

func TestPolledHeadStaysUnseenWhenProtectionIsUnreadable(t *testing.T) {
	rt, db, gb, gs := newWebhookQueueRouter(t)
	rt.gitRel = db
	noteHead(t, db, "web", "aaa")
	failProtectionReads(rt)
	if err := rt.enqueuePolledHead(context.Background(), "web", gs, refusedPushSHA, "aaa"); err == nil {
		t.Fatal("enqueuePolledHead() = nil, want the refusal")
	}
	gb.assertNoStart(t)
	if got := seenHead(t, db, "web"); got != "aaa" {
		t.Fatalf("head = %q, want it unseen", got)
	}
}

// A compose app has no service row and no poller, so its refusals need an attempt of their own.
func TestComposePushRefusalIsRecorded(t *testing.T) {
	refuseQueue := func(rt *Router, db *store.DB) { rt.deployAttempts = failingQueueSave{db} }
	for name, tc := range map[string]struct {
		run  func(*Router, *store.DB, store.GitSource)
		want int
	}{
		"gated refusal": {want: 1, run: func(rt *Router, _ *store.DB, gs store.GitSource) {
			rt.deferGatedPush(context.Background(), "stack", gs, webhook.PushEvent{Ref: "refs/heads/main", After: "bbb"}, "aaa", queueFailedPrefix+"\n")
		}},
		"push that cannot be queued": {want: 1, run: func(rt *Router, db *store.DB, gs store.GitSource) {
			refuseQueue(rt, db)
			if status, msg := rt.processGitPushWebhookPayload(context.Background(), "stack", gs, composePushAt("bbb", "aaa", 1), http.Header{}); status < http.StatusInternalServerError {
				t.Errorf("push = %d %q, want a 5xx", status, msg)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, cookie, calls, _ := newComposeGitRouter(t)
			gs := connectStack(t, rt, db, cookie)
			before := len(failedAttempts(t, db, "stack"))
			tc.run(rt, db, gs)
			if len(*calls) != 0 {
				t.Fatalf("a refused deploy ran: %v", *calls)
			}
			if got := len(failedAttempts(t, db, "stack")) - before; got != tc.want {
				t.Fatalf("new failed attempts = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestRefusedDeployOfDeletedAppLeavesNoAttempt(t *testing.T) {
	rt, db, _, _ := newWebhookQueueRouter(t)
	rt.recordRefusedPush(context.Background(), "ghost", refusedPushSHA, protectionUnreadableMessage)
	if got := failedAttempts(t, db, "ghost"); len(got) != 0 {
		t.Fatalf("attempts of a missing app = %+v", got)
	}
}

func TestReleaseRefusedByUnreadableProtectionIsRecordedOnce(t *testing.T) {
	stubReleaseTag(t, func() (string, error) { return refusedPushSHA, nil })
	for name, deliver := range map[string]func(*Router, store.GitSource) (int, string){
		"unpinned tag": func(rt *Router, gs store.GitSource) (int, string) {
			return rt.deployReleaseTag(context.Background(), "web", gs, "v1.0.0", "")
		},
		"pinned tag": func(rt *Router, gs store.GitSource) (int, string) {
			return rt.deployReleaseTag(context.Background(), "web", gs, "v1.0.0", refusedPushSHA)
		},
		"forge release": func(rt *Router, gs store.GitSource) (int, string) {
			gs.TriggerMode = "release"
			return rt.processForgeReleaseEvent(context.Background(), "web", gs, "gitlab", []byte(`{"object_kind":"release","action":"create","tag":"v1.0.0","commit":{"id":"`+refusedPushSHA+`"}}`))
		},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, gb, gs := newWebhookQueueRouter(t)
			failProtectionReads(rt)
			if status, msg := deliver(rt, gs); status != http.StatusServiceUnavailable {
				t.Fatalf("release = %d %q, want 503", status, msg)
			}
			gb.assertNoStart(t)
			if failed := failedAttempts(t, db, "web"); len(failed) != 1 {
				t.Fatalf("failed attempts = %+v, want one", failed)
			}
		})
	}
}
