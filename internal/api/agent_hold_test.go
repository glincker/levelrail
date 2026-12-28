package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	grantApprovalStepUp(t, rt, admin, "devapp")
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

	if r := approveHold(t, rt, admin, h.ApprovalID); r.Code != http.StatusOK {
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

// approveHold approves a hold the way the dashboard does: read it, then send back the state it showed.
func approveHold(t *testing.T, rt *Router, cookie *http.Cookie, id string) *httptest.ResponseRecorder {
	t.Helper()
	var seen deployApprovalResource
	got := apiDo(t, rt, cookie, "GET", "/api/v1/deploy-approvals/"+id, "")
	if err := json.Unmarshal(got.Body.Bytes(), &seen); err != nil {
		t.Fatalf("read approval = %d %s", got.Code, got.Body.String())
	}
	return apiDo(t, rt, cookie, "POST", "/api/v1/deploy-approvals/"+id+"/approve", `{"state_digest":"`+seen.CurrentStateDigest+`"}`)
}

func holdFor(t *testing.T, rt *Router, token, target, body string) heldActionResponse {
	t.Helper()
	var h heldActionResponse
	got := gateDo(rt, "POST", target, token, body)
	if got.Code != http.StatusAccepted || json.Unmarshal(got.Body.Bytes(), &h) != nil || !h.Held {
		t.Fatalf("not held: %d %s", got.Code, got.Body.String())
	}
	return h
}

func TestAgentHoldReleaseNeedsOwnerOrAdminSession(t *testing.T) {
	rt, db, admin, token := heldDeploySetup(t)
	ctx := context.Background()
	h := holdFor(t, rt, token, "/api/v1/apps/devapp/deploys", `{}`)
	h2 := holdFor(t, rt, token, "/api/v1/apps/devapp/deploys?x=2", `{}`)
	approve := "/api/v1/deploy-approvals/" + h.ApprovalID + "/approve"
	agentID := heldApprovals(t, db)[0].HeldAgentID

	ownerUser := storeUserWithAbilitiesForTest(t, db, "owner@example.com", []string{AbilityRead, AbilityWrite, AbilityDeploy})
	if _, err := db.ExecContext(ctx, `UPDATE agents SET owner_user_id = ? WHERE id = ?`, ownerUser.ID, agentID); err != nil {
		t.Fatal(err)
	}
	deployer := sessionCookieForTest(t, rt, storeUserWithAbilitiesForTest(t, db, "deployer@example.com", []string{AbilityRead, AbilityWrite, AbilityDeploy}).ID)
	ci, _, err := MintAPIToken(ctx, db, "ci", []string{AbilityRoot}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r := apiDo(t, rt, deployer, "POST", approve, `{}`); r.Code != http.StatusForbidden {
		t.Fatalf("non-owner deployer = %d, want 403", r.Code)
	}
	if r := gateDo(rt, "POST", approve, ci, `{}`); r.Code != http.StatusForbidden {
		t.Fatalf("CI token = %d %s, want 403", r.Code, r.Body.String())
	}
	if a, _ := db.GetDeployApproval(ctx, h.ApprovalID); a.Status != store.DeployApprovalStatusPending {
		t.Fatalf("status after refusals = %q, want pending", a.Status)
	}
	ownerCookie := sessionCookieForTest(t, rt, ownerUser.ID)
	grantApprovalStepUp(t, rt, ownerCookie, "devapp")
	if r := approveHold(t, rt, ownerCookie, h.ApprovalID); r.Code != http.StatusOK {
		t.Fatalf("owner approve = %d %s", r.Code, r.Body.String())
	}

	if r := approveHold(t, rt, admin, h2.ApprovalID); r.Code != http.StatusOK {
		t.Fatalf("admin approve = %d %s", r.Code, r.Body.String())
	}
}

func TestAgentHoldReleasesOnlyTheExactRequest(t *testing.T) {
	rt, db, admin, token := heldDeploySetup(t)
	target := "/api/v1/apps/devapp/deploys"
	h := holdFor(t, rt, token, target, `{"image":"img:v2"}`)
	if r := approveHold(t, rt, admin, h.ApprovalID); r.Code != http.StatusOK {
		t.Fatalf("approve = %d %s", r.Code, r.Body.String())
	}
	if a, _ := db.GetDeployApproval(context.Background(), h.ApprovalID); a.HeldMethod != "POST" || a.HeldPath != target || a.HeldRequestHash == "" {
		t.Fatalf("held request not recorded: %+v", a)
	}
	for name, tc := range map[string][2]string{
		"added query":    {target + "?pull=1", `{"image":"img:v2"}`},
		"different body": {target, `{"image":"img:evil"}`},
	} {
		if r := gateDo(rt, "POST", tc[0], token, tc[1]); r.Code != http.StatusAccepted || !strings.Contains(r.Body.String(), `"held"`) {
			t.Fatalf("%s was released: %d %s", name, r.Code, r.Body.String())
		}
	}
	if r := gateDo(rt, "POST", target, token, `{"image":"img:v2"}`); r.Code == http.StatusTooManyRequests || strings.Contains(r.Body.String(), `"held"`) {
		t.Fatalf("exact retry blocked: %d %s", r.Code, r.Body.String())
	}
	if r := gateDo(rt, "POST", target, token, `{"image":"img:v2"}`); !strings.Contains(r.Body.String(), `"held"`) {
		t.Fatalf("release was reusable: %d %s", r.Code, r.Body.String())
	}
	b, err := db.GetAgentBudget(context.Background(), heldApprovals(t, db)[0].HeldAgentID, agentBudgetDay(time.Now()))
	if err != nil || b.UsedDeploys != 2 {
		t.Fatalf("used_deploys = %d (%v), want the first deploy plus the released one", b.UsedDeploys, err)
	}
}

func TestAgentHoldOpenIndexRejectsDuplicates(t *testing.T) {
	rt, db, _, token := heldDeploySetup(t)
	holdFor(t, rt, token, "/api/v1/apps/devapp/deploys", `{}`)
	dup := heldApprovals(t, db)[0]
	dup.ID = "apr_dup"
	if err := db.SaveDeployApproval(context.Background(), dup); err == nil {
		t.Fatal("second open hold for the same request was saved")
	}
}
