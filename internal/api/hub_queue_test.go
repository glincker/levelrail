package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/store"
)

func TestHubQueueActiveState(t *testing.T) {
	tests := []struct {
		name, phase, reason, state, code string
	}{
		{"slot", build.ActiveWaiting, "waiting: for a free build slot", hubqStateWaiting, hubqBlockSlot},
		{"paused", build.ActiveHeld, "Waiting: builds are paused by ann", hubqStateWaiting, hubqBlockQueuePaused},
		{"pressure", build.ActiveHeld, "host memory is low", hubqStateWaiting, hubqBlockMemory},
		{"building", build.ActiveBuilding, "", hubqStateRunning, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			state, b := hubqActiveState(build.ActiveBuild{Phase: tc.phase, WaitReason: tc.reason})
			code := ""
			if b != nil {
				code = b.Code
			}
			if state != tc.state || code != tc.code {
				t.Fatalf("got %s %q, want %s %q", state, code, tc.state, tc.code)
			}
		})
	}
}

func TestHubQueuePipelineItems(t *testing.T) {
	runs := []store.HubRun{
		{ID: "r1", AppName: "web", Status: store.PipelineStatusQueued, HoldState: store.HoldPending},
		{ID: "r2", AppName: "web", Status: store.PipelineStatusQueued, Reason: `queued behind run #1 in concurrency group "web/ci/x"`},
		{ID: "r3", AppName: "web", Status: store.PipelineStatusRunning},
	}
	jobs := []store.HubJob{
		{RunID: "r3", Key: "a", Status: store.PipelineStatusRunning, NodeID: "n1"},
		{RunID: "r3", Key: "b", Status: store.PipelineStatusPending, Reason: "waiting for a node: secret-node is full"},
		{RunID: "r3", Key: "c", Status: store.PipelineStatusPending},
		{RunID: "r3", Key: "d", Status: store.PipelineStatusWaitingApproval},
	}
	var got []string
	for _, it := range hubqPipelineItems(runs, jobs) {
		code := it.State
		if it.Blocker != nil {
			code = it.Blocker.Code
		}
		got = append(got, it.ID+"="+code)
	}
	want := "r1=approval r2=concurrency r3/a=running r3/b=runner r3/c=dependency r3/d=approval"
	if strings.Join(got, " ") != want {
		t.Fatalf("got %q, want %q", strings.Join(got, " "), want)
	}
}

func TestHubQueue_ScopesRowsAndBlockers(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	now := time.Now().UTC()
	seedOverviewRuns(t, db, []overviewSeed{
		{"r1", "web", "ci", "push", store.PipelineStatusQueued, store.HoldPending, time.Minute},
		{"r2", "api", "ci", "push", store.PipelineStatusSucceeded, "", time.Minute},
	})
	queued := now.Add(-2 * time.Minute)
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "d1", ServiceName: "web", Image: "web:1", Source: store.DeployAttemptSourceManual,
		Status: store.DeployAttemptStatusAwaitingApproval, StartedAt: queued, QueuedAt: &queued}); err != nil {
		t.Fatalf("save attempt: %v", err)
	}

	code, body := getOverview(t, rt, cookie, "/api/v1/hub/queue")
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, body)
	}
	var res hubqQueueResponse
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if res.Waiting != 2 || res.Blockers[hubqBlockApproval] != 2 || len(res.Runners) == 0 || res.Runners[0].Kind != "control_plane" || strings.Contains(string(body), `"r2"`) {
		t.Fatalf("unexpected queue: %s", body)
	}
	if first := res.Items[0]; first.ID != "d1" || !first.CanCancel || first.CancelPath != "/api/v1/apps/web/deploys/d1/cancel" || first.AgeSeconds < 100 {
		t.Fatalf("unexpected first row: %+v", first)
	}

	code, body = getOverview(t, rt, cookie, "/api/v1/hub/queue?kind=pipeline_run")
	if code != http.StatusOK || strings.Contains(string(body), `"d1"`) || !strings.Contains(string(body), `"r1"`) {
		t.Fatalf("kind filter %d: %s", code, body)
	}
	if code, _ = getOverview(t, rt, cookie, "/api/v1/hub/queue?blocker=nope"); code != http.StatusBadRequest {
		t.Fatalf("bad blocker status %d", code)
	}
}

func TestHubQueue_RequireAuth(t *testing.T) {
	rt, _, _ := newPipelineRouter(t)
	assertRoutesRequireAuth(t, rt, []routeCase{
		{http.MethodGet, "/api/v1/hub/queue"},
	})
}
