package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/release"
	"github.com/glincker/levelrail/internal/store"
)

// releaseEventTypes returns the release_binding events in order and fails on any
// payload key that could carry more than ids and the actor.
func releaseEventTypes(t *testing.T, events *captureEvents) []string {
	t.Helper()
	events.mu.Lock()
	defer events.mu.Unlock()
	var got []string
	for _, e := range events.got {
		if !strings.HasPrefix(e.Type, "release_binding.") {
			continue
		}
		got = append(got, e.Type)
		for k := range e.Data {
			if k != "actor_type" && k != "actor_name" && k != "detail" {
				t.Errorf("unexpected payload key %q", k)
			}
		}
	}
	return got
}

func TestAPIPromoteSendsReleaseBindingEvent(t *testing.T) {
	t.Setenv(release.EnvBindings, "on")
	rt, db := newTestRouter(t)
	events := &captureEvents{}
	rt.SetEventWebhooks(events)
	cookie := loginTestSession(t, rt, db)
	seedPromotionFixture(t, db)
	seedSourceRelease(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web-staging/promote", `{"to":"env_prod","confirm":true}`))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("promote = %d %s", rec.Code, rec.Body.String())
	}
	if got := releaseEventTypes(t, events); !slices.Equal(got, []string{"release_binding.retargeted"}) {
		t.Fatalf("events = %v", got)
	}
}

func TestAPIBindingUndoSendsUnboundEvent(t *testing.T) {
	t.Setenv(release.EnvBindings, "on")
	rt, db := newTestRouter(t)
	events := &captureEvents{}
	rt.SetEventWebhooks(events)
	seedPromotionFixture(t, db)
	ctx := context.Background()
	if _, err := db.InsertRelease(ctx, store.Release{ID: "rel_a", SourceApp: "web-prod", SourceDeployAttemptID: "att_a", ImageRef: "levelrail/web@sha256:a", Config: "{}"}); err != nil {
		t.Fatal(err)
	}
	target, err := db.GetDesiredService(ctx, "web-prod")
	if err != nil {
		t.Fatal(err)
	}
	undo, err := rt.retargetBinding(ctx, *target, "rel_a", bindingReasonRollback, "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	undo()
	want := []string{"release_binding.retargeted", "release_binding.unbound"}
	if got := releaseEventTypes(t, events); !slices.Equal(got, want) {
		t.Fatalf("events = %v, want %v", got, want)
	}
}
