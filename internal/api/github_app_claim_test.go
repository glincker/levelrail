package api

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type hookedGitSources struct {
	GitSourceStore
	onList func()
}

func (h hookedGitSources) ListGitSources(ctx context.Context) ([]store.GitSourceSummary, error) {
	h.onList()
	return h.GitSourceStore.ListGitSources(ctx)
}

func TestGitHubAppWebhook_RedeliveryDuringSlowDispatchIgnored(t *testing.T) {
	t.Setenv("APP_WEBHOOK_REPLAY_WINDOW", "1ns")
	f, _ := newAppWebhookFixture(t)
	var redelivery *httptest.ResponseRecorder
	started := false
	f.rt.gitSources = hookedGitSources{f.rt.gitSources, func() {
		if !started {
			started = true
			time.Sleep(time.Millisecond)
			redelivery = f.appHook(appHookOpts{delivery: "d1"})
		}
	}}
	f.appHook(appHookOpts{delivery: "d1"})
	if redelivery == nil || !strings.Contains(redelivery.Body.String(), webhookNoteDuplicate) {
		t.Fatalf("redelivery during dispatch was not ignored: %v", redelivery)
	}
}
