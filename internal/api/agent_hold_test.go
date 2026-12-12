package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func heldDeploySetup(t *testing.T) (rt *Router, db *store.DB, admin *http.Cookie, token string) {
	t.Helper()
	rt, db = newTestRouter(t)
	ctx := context.Background()
	if err := db.UpdateAIControlSettings(ctx, "operate", []string{"dev"}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "devapp", Image: "img:v1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "devapp", "env_dev"); err != nil {
		t.Fatal(err)
	}
	admin = loginTestSession(t, rt, db)
	created := createTestAgent(t, rt, admin)
	id, token := created.Agent.ID, created.Token
	if got := apiDo(t, rt, admin, "PUT", "/api/v1/agents/"+id+"/budget", `{"max_deploys_per_day":1,"max_deletes_per_day":0,"on_exceed":"hold"}`); got.Code != http.StatusOK {
		t.Fatalf("set budget = %d %s", got.Code, got.Body.String())
	}
	if got := gateDo(rt, "POST", "/api/v1/apps/devapp/deploys", token, `{}`); got.Code == http.StatusTooManyRequests || got.Code == http.StatusAccepted && strings.Contains(got.Body.String(), `"held"`) {
		t.Fatalf("first deploy must pass: %d %s", got.Code, got.Body.String())
	}
	return rt, db, admin, token
}

func heldApprovals(t *testing.T, db *store.DB) []store.DeployApproval {
	t.Helper()
	all, err := db.ListDeployApprovals(context.Background(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	var held []store.DeployApproval
	for _, a := range all {
		if a.Action == store.DeployApprovalActionAgentHold {
			held = append(held, a)
		}
	}
	return held
}

func TestAgentOverCapHoldCreatesOneApprovalAndDoesNotRun(t *testing.T) {
	rt, db, _, token := heldDeploySetup(t)
	before, _ := db.ListDeployAttempts(context.Background(), "devapp")
	var first heldActionResponse
	for i := 0; i < 2; i++ {
		got := gateDo(rt, "POST", "/api/v1/apps/devapp/deploys", token, `{}`)
		var h heldActionResponse
		if got.Code != http.StatusAccepted || json.Unmarshal(got.Body.Bytes(), &h) != nil || !h.Held || h.ApprovalID == "" || h.Message == "" {
			t.Fatalf("over cap try %d = %d %s, want 202 held", i+1, got.Code, got.Body.String())
		}
		if i == 0 {
			first = h
		} else if h.ApprovalID != first.ApprovalID {
			t.Fatalf("retry made a second approval: %s vs %s", h.ApprovalID, first.ApprovalID)
		}
	}
	if n := len(heldApprovals(t, db)); n != 1 {
		t.Fatalf("held approvals = %d, want exactly 1", n)
	}
	after, _ := db.ListDeployAttempts(context.Background(), "devapp")
	if len(after) != len(before) {
		t.Fatalf("held request ran: attempts %d -> %d", len(before), len(after))
	}
}

func TestAgentHoldApproveAuthzAndRelease(t *testing.T) {
	rt, db, admin, token := heldDeploySetup(t)
	got := gateDo(rt, "POST", "/api/v1/apps/devapp/deploys", token, `{}`)
	var h heldActionResponse
	if err := json.Unmarshal(got.Body.Bytes(), &h); err != nil || !h.Held {
		t.Fatalf("not held: %d %s", got.Code, got.Body.String())
	}
	approve := "/api/v1/deploy-approvals/" + h.ApprovalID + "/approve"

	// The holding agent token can never approve its own action.
	if r := gateDo(rt, "POST", approve, token, `{}`); r.Code == http.StatusOK {
		t.Fatalf("agent approved its own hold: %s", r.Body.String())
	}
	// A reader session without the deploy ability cannot either.
	reader := sessionCookieForTest(t, rt, storeUserWithAbilitiesForTest(t, db, "reader@example.com", []string{AbilityRead}).ID)
	if r := apiDo(t, rt, reader, "POST", approve, `{}`); r.Code != http.StatusForbidden && r.Code != http.StatusNotFound {
		t.Fatalf("reader approve = %d, want 403 or 404", r.Code)
	}
	if a, _ := db.GetDeployApproval(context.Background(), h.ApprovalID); a.Status != store.DeployApprovalStatusPending {
		t.Fatalf("status after refused approvals = %q, want pending", a.Status)
	}

	if r := apiDo(t, rt, admin, "POST", approve, `{}`); r.Code != http.StatusOK {
		t.Fatalf("admin approve = %d %s", r.Code, r.Body.String())
	}
	// The release is one-shot: the retry passes once, the next one holds again.
	if r := gateDo(rt, "POST", "/api/v1/apps/devapp/deploys", token, `{}`); r.Code == http.StatusAccepted && strings.Contains(r.Body.String(), `"held"`) || r.Code == http.StatusTooManyRequests {
		t.Fatalf("approved retry blocked: %d %s", r.Code, r.Body.String())
	}
	if r := gateDo(rt, "POST", "/api/v1/apps/devapp/deploys", token, `{}`); r.Code != http.StatusAccepted || !strings.Contains(r.Body.String(), `"held"`) {
		t.Fatalf("second retry = %d %s, want held again", r.Code, r.Body.String())
	}
}

func TestAgentHoldDenyRecordsAndStaysBlocked(t *testing.T) {
	rt, db, admin, token := heldDeploySetup(t)
	var h heldActionResponse
	_ = json.Unmarshal(gateDo(rt, "POST", "/api/v1/apps/devapp/deploys", token, `{}`).Body.Bytes(), &h)
	if r := apiDo(t, rt, admin, "POST", "/api/v1/deploy-approvals/"+h.ApprovalID+"/reject", `{}`); r.Code != http.StatusOK {
		t.Fatalf("reject = %d %s", r.Code, r.Body.String())
	}
	if a, _ := db.GetDeployApproval(context.Background(), h.ApprovalID); a.Status != store.DeployApprovalStatusRejected {
		t.Fatalf("status = %q, want rejected", a.Status)
	}
	if r := gateDo(rt, "POST", "/api/v1/apps/devapp/deploys", token, `{}`); !strings.Contains(r.Body.String(), `"held"`) {
		t.Fatalf("a denied hold must not release the action: %d %s", r.Code, r.Body.String())
	}
}

func TestAgentBudgetOnExceedValidation(t *testing.T) {
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	id := createTestAgent(t, rt, admin).Agent.ID
	if r := apiDo(t, rt, admin, "PUT", "/api/v1/agents/"+id+"/budget", `{"max_deploys_per_day":1,"on_exceed":"explode"}`); r.Code != http.StatusBadRequest && r.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad on_exceed = %d, want 4xx", r.Code)
	}
	if r := apiDo(t, rt, admin, "GET", "/api/v1/agents/"+id+"/budget", ""); !strings.Contains(r.Body.String(), `"on_exceed":"refuse"`) {
		t.Fatalf("default on_exceed not refuse: %s", r.Body.String())
	}
}

func TestPreviousGoodDeployUndoPresentAndAbsent(t *testing.T) {
	now := time.Now().UTC()
	at := now.Format(time.RFC3339Nano)
	tests := []struct {
		name     string
		attempts []store.DeployAttempt
		want     string
	}{
		{"earlier success gives an undo", []store.DeployAttempt{
			{ID: "new", StartedAt: now, Status: store.DeployAttemptStatusSucceeded},
			{ID: "old", StartedAt: now.Add(-time.Hour), Status: store.DeployAttemptStatusSucceeded}}, "old"},
		{"failed earlier attempt is skipped", []store.DeployAttempt{
			{ID: "new", StartedAt: now, Status: store.DeployAttemptStatusSucceeded},
			{ID: "bad", StartedAt: now.Add(-time.Hour), Status: "failed"}}, ""},
		{"first ever deploy has no undo", []store.DeployAttempt{{ID: "new", StartedAt: now, Status: store.DeployAttemptStatusSucceeded}}, ""},
		{"no attempt near the action has no undo", []store.DeployAttempt{
			{ID: "old", StartedAt: now.Add(-time.Hour), Status: store.DeployAttemptStatusSucceeded}}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := previousGoodDeploy(tc.attempts, at); got != tc.want {
				t.Errorf("undo = %q, want %q", got, tc.want)
			}
		})
	}
}
