package api

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/imagelife"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

// lightAttempts answers only the light read; any full read panics on the nil interface.
type lightAttempts struct {
	DeployAttemptStore
	rows []store.DeployAttempt
	err  error
}

func (l lightAttempts) ListDeployAttemptsLightByService(_ context.Context, names []string) (map[string][]store.DeployAttempt, error) {
	return map[string][]store.DeployAttempt{names[0]: l.rows}, l.err
}

func TestImageRecheckAndGitGuardReadLightHistory(t *testing.T) {
	rt, _ := newTestRouter(t)
	entry := imagelife.Entry{ID: "sha256:a", Tags: []string{"web:1"}, Apps: []imagelife.AppUse{{App: "web"}}}
	for _, status := range []string{store.DeployAttemptStatusQueued, store.DeployAttemptStatusRunning, store.DeployAttemptStatusHeld} {
		rt.deployAttempts = lightAttempts{rows: []store.DeployAttempt{{Status: status, Image: "web:1", CommitSHA: "abc"}}}
		if rt.removalStillSafe(t.Context(), entry) {
			t.Errorf("%s attempt did not keep the image", status)
		}
	}
	rt.deployAttempts = lightAttempts{err: errors.New("boom")}
	if rt.removalStillSafe(t.Context(), entry) {
		t.Error("a read error must keep the image")
	}
	rt.deployAttempts = lightAttempts{rows: []store.DeployAttempt{
		{Status: store.DeployAttemptStatusQueued, CommitSHA: "q"},
		{Status: store.DeployAttemptStatusRunning, CommitSHA: "r"},
		{Status: store.DeployAttemptStatusSucceeded, CommitSHA: "s"},
	}}
	if got, err := rt.knownGitHeads(t.Context(), "web"); err != nil || len(got) != 3 {
		t.Errorf("known heads = %+v, want queued, running and succeeded", got)
	}
}

func TestGitPushDefersWhenHistoryUnreadable(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.deploySafety = db
	rt.deployAttempts = lightAttempts{DeployAttemptStore: rt.deployAttempts, err: errReadFailed}
	status, msg, handled := rt.admitGitPushCheck(t.Context(), "web", webhook.PushEvent{After: "abc", Ref: "refs/heads/main"})
	if !handled || status != http.StatusServiceUnavailable || !holdCheckFailed(msg) {
		t.Errorf("admit = %d %q %v, want a retryable 503", status, msg, handled)
	}
}

// flakyAttempts fails its first *fails full reads; it has no paged read.
type flakyAttempts struct {
	DeployAttemptStore
	fails *int
}

func (f flakyAttempts) ListDeployAttempts(ctx context.Context, name string) ([]store.DeployAttempt, error) {
	if *f.fails > 0 {
		*f.fails--
		return nil, errReadFailed
	}
	return f.DeployAttemptStore.ListDeployAttempts(ctx, name)
}

func TestCommitStateReadRetriesThenDefers(t *testing.T) {
	rt, _ := newTestRouter(t)
	fails := defaultGitHistoryReadAttempts - 1
	rt.deployAttempts = flakyAttempts{DeployAttemptStore: rt.deployAttempts, fails: &fails}
	if state, err := rt.commitDeployState(t.Context(), "web", "abc"); err != nil || state != "" {
		t.Fatalf("state = %q, %v, want a retried read to succeed", state, err)
	}
	fails = defaultGitHistoryReadAttempts
	status, msg, handled := rt.admitGitPushCheck(t.Context(), "web", webhook.PushEvent{After: "abc", Ref: "refs/heads/main"})
	if !handled || status != http.StatusServiceUnavailable {
		t.Errorf("admit = %d %q %v, want a 503", status, msg, handled)
	}
	if got := gatedRefusalReason(msg); got != "the deploy history could not be read" {
		t.Errorf("refusal reason = %q", got)
	}
}
