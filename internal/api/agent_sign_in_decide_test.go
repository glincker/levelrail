package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func agentSignInStart(t *testing.T, rt *Router) deviceStartResponse {
	t.Helper()
	rec := agentSignInPost(rt, "start", "192.0.2.1", `{"name":"coder","client_kind":"codex","abilities":["read","deploy"]}`)
	var out deviceStartResponse
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
	}
	return out
}

func agentSignInAs(rt *Router, c *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1/agents/sign-in/requests"+path, strings.NewReader(body))
	if c != nil {
		req.AddCookie(c)
	}
	req.RemoteAddr = "198.51.100.7:5000"
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

func TestAgentSignInApproveFlow(t *testing.T) {
	env := map[string]string{"APP_AGENT_SIGN_IN_ENABLED": "true"}
	rt, db := agentSignInRouter(t, env)
	ctx := context.Background()
	admin := loginTestSession(t, rt, db)
	if err := db.UpdateAIControlSettings(ctx, "operate", []string{"dev", "custom"}, "test"); err != nil {
		t.Fatal(err)
	}
	reader := storeUserWithAbilitiesForTest(t, db, "reader@example.com", []string{AbilityRead})
	readerCookie := sessionCookieForTest(t, rt, reader.ID)

	s := agentSignInStart(t, rt)
	list := agentSignInAs(rt, admin, http.MethodGet, "", "")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"coder"`) || strings.Contains(list.Body.String(), s.UserCode) ||
		strings.Contains(list.Body.String(), strings.ReplaceAll(s.UserCode, "-", "")) || !strings.Contains(list.Body.String(), `"ip_mismatch":true`) {
		t.Fatalf("list = %d %s", list.Code, list.Body.String())
	}

	// No token, agent or anonymous caller reaches a review or a decision.
	if rec := agentSignInAs(rt, nil, http.MethodPost, "/"+s.UserCode+"/approve", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous approve = %d", rec.Code)
	}
	rootToken, _, err := MintAPIToken(ctx, db, "ops", []string{AbilityRoot}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rec := gateDo(rt, http.MethodPost, "/api/v1/agents/sign-in/requests/"+s.UserCode+"/approve", rootToken, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("token approve = %d %s", rec.Code, rec.Body.String())
	}

	review := agentSignInAs(rt, readerCookie, http.MethodGet, "/"+strings.ToLower(s.UserCode), "")
	var got agentSignInReviewResponse
	if review.Code != http.StatusOK || json.Unmarshal(review.Body.Bytes(), &got) != nil {
		t.Fatalf("review = %d %s", review.Code, review.Body.String())
	}
	if strings.Join(got.GrantableAbilities, ",") != AbilityRead || got.Request.Name != "coder" || got.MaxDays != 90 {
		t.Errorf("review = %+v", got)
	}
	if rec := agentSignInAs(rt, readerCookie, http.MethodPost, "/"+s.UserCode+"/approve", `{"abilities":["read","deploy"]}`); rec.Code != http.StatusForbidden {
		t.Errorf("grant above the approver = %d %s", rec.Code, rec.Body.String())
	}
	for _, body := range []string{`{"abilities":["root"]}`, `{"abilities":["write:sensitive"]}`, `{"expires_in_days":400}`} {
		if rec := agentSignInAs(rt, admin, http.MethodPost, "/"+s.UserCode+"/approve", body); rec.Code != http.StatusBadRequest {
			t.Errorf("approve %s = %d %s", body, rec.Code, rec.Body.String())
		}
	}

	// The admins only setting applies live.
	env["APP_AGENT_SIGN_IN_APPROVERS"] = runtimesettings.AgentSignInApproversAdmins
	if rec := agentSignInAs(rt, readerCookie, http.MethodPost, "/"+s.UserCode+"/approve", ""); rec.Code != http.StatusForbidden {
		t.Errorf("non admin with admins only = %d %s", rec.Code, rec.Body.String())
	}
	delete(env, "APP_AGENT_SIGN_IN_APPROVERS")

	if rec := agentSignInAs(rt, readerCookie, http.MethodPost, "/"+s.UserCode+"/approve", `{"expires_in_days":2}`); rec.Code != http.StatusNoContent {
		t.Fatalf("approve = %d %s", rec.Code, rec.Body.String())
	}
	if rec := agentSignInAs(rt, admin, http.MethodPost, "/"+s.UserCode+"/deny", ""); rec.Code != http.StatusNotFound {
		t.Errorf("second decision = %d %s", rec.Code, rec.Body.String())
	}
	rec := agentSignInPost(rt, "token", "192.0.2.1", `{"device_code":"`+s.DeviceCode+`"}`)
	var issued agentTokenResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &issued) != nil {
		t.Fatalf("redeem = %d %s", rec.Code, rec.Body.String())
	}
	if issued.Agent.OwnerUserID != reader.ID || strings.Join(issued.Agent.Abilities, ",") != AbilityRead {
		t.Errorf("agent = %+v", issued.Agent)
	}
	// The agent itself cannot approve another agent.
	other := agentSignInStart(t, rt)
	if rec := gateDo(rt, http.MethodPost, "/api/v1/agents/sign-in/requests/"+other.UserCode+"/approve", issued.Token, ""); rec.Code == http.StatusNoContent {
		t.Errorf("agent approved an agent")
	}
	if rec := agentSignInAs(rt, admin, http.MethodPost, "/"+other.UserCode+"/deny", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("deny = %d %s", rec.Code, rec.Body.String())
	}
	if rec := agentSignInPost(rt, "token", "192.0.2.1", `{"device_code":"`+other.DeviceCode+`"}`); !strings.Contains(rec.Body.String(), msgAgentSignInDenied) {
		t.Errorf("denied poll = %d %s", rec.Code, rec.Body.String())
	}

	entries, err := db.ListAuditEntries(ctx, 500, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.Action] = true
		held := strings.ToUpper(e.Detail + e.Path)
		if strings.Contains(e.Detail+e.Path, s.DeviceCode) || strings.Contains(held, s.UserCode) || strings.Contains(held, other.UserCode) {
			t.Errorf("audit %s holds a code: %s", e.Action, e.Detail)
		}
	}
	if !seen[auditAgentSignInApproved] || !seen[auditAgentSignInDenied] {
		t.Errorf("audit actions = %v", seen)
	}
}

func TestAgentSignInApproverMissesPause(t *testing.T) {
	rt, db := agentSignInRouter(t, map[string]string{"APP_AGENT_SIGN_IN_ENABLED": "true", "APP_AGENT_SIGN_IN_APPROVER_MISSES_PER_HOUR": "2"})
	admin := loginTestSession(t, rt, db)
	s := agentSignInStart(t, rt)
	for i := range 2 {
		if rec := agentSignInAs(rt, admin, http.MethodGet, "/BBBB-CCCC", ""); rec.Code != http.StatusNotFound {
			t.Fatalf("miss %d = %d", i, rec.Code)
		}
	}
	if rec := agentSignInAs(rt, admin, http.MethodGet, "/"+s.UserCode, ""); rec.Code != http.StatusTooManyRequests {
		t.Errorf("after misses = %d %s", rec.Code, rec.Body.String())
	}
}

func TestAgentSignInReviewOffByDefault(t *testing.T) {
	rt, db := agentSignInRouter(t, map[string]string{})
	admin := loginTestSession(t, rt, db)
	if rec := agentSignInAs(rt, admin, http.MethodGet, "", ""); rec.Code != http.StatusForbidden {
		t.Errorf("list while off = %d", rec.Code)
	}
}

func TestAgentSignInApproverMissesConcurrent(t *testing.T) {
	rt, db := agentSignInRouter(t, map[string]string{"APP_AGENT_SIGN_IN_ENABLED": "true", "APP_AGENT_SIGN_IN_APPROVER_MISSES_PER_HOUR": "2"})
	admin := loginTestSession(t, rt, db)
	var mu sync.Mutex
	codes := map[int]int{}
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			rec := agentSignInAs(rt, admin, http.MethodGet, "/BBBB-CCCC", "")
			mu.Lock()
			codes[rec.Code]++
			mu.Unlock()
		})
	}
	wg.Wait()
	if codes[http.StatusNotFound] != 2 || codes[http.StatusTooManyRequests] != 10 {
		t.Errorf("parallel guesses = %v, want 2 misses then pauses", codes)
	}
}

type failingDecisionAudit struct{ AuditStore }

func (f failingDecisionAudit) SaveAuditEntry(ctx context.Context, e store.AuditEntry) error {
	if e.Action == auditAgentSignInApproved || e.Action == auditAgentSignInDenied {
		return errors.New("audit disk full")
	}
	return f.AuditStore.SaveAuditEntry(ctx, e)
}

func TestAgentSignInDecisionAuditFailsClosed(t *testing.T) {
	rt, db := agentSignInRouter(t, map[string]string{"APP_AGENT_SIGN_IN_ENABLED": "true"})
	admin := loginTestSession(t, rt, db)
	s := agentSignInStart(t, rt)
	rt.auditLog = failingDecisionAudit{rt.auditLog}
	for _, verb := range []string{"approve", "deny"} {
		if rec := agentSignInAs(rt, admin, http.MethodPost, "/"+s.UserCode+"/"+verb, ""); rec.Code != http.StatusInternalServerError {
			t.Errorf("%s without audit = %d %s", verb, rec.Code, rec.Body.String())
		}
	}
	if rec := agentSignInAs(rt, admin, http.MethodGet, "/"+s.UserCode, ""); rec.Code != http.StatusOK {
		t.Errorf("request not left waiting = %d %s", rec.Code, rec.Body.String())
	}
}

func TestAgentSignInRedeemRechecksApprovers(t *testing.T) {
	env := map[string]string{"APP_AGENT_SIGN_IN_ENABLED": "true"}
	rt, db := agentSignInRouter(t, env)
	reader := storeUserWithAbilitiesForTest(t, db, "reader@example.com", []string{AbilityRead})
	s := agentSignInStart(t, rt)
	if rec := agentSignInAs(rt, sessionCookieForTest(t, rt, reader.ID), http.MethodPost, "/"+s.UserCode+"/approve", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("approve = %d %s", rec.Code, rec.Body.String())
	}
	env["APP_AGENT_SIGN_IN_APPROVERS"] = runtimesettings.AgentSignInApproversAdmins
	rec := agentSignInPost(rt, "token", "192.0.2.1", `{"device_code":"`+s.DeviceCode+`"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), msgAgentSignInDenied) {
		t.Errorf("redeem after admins only = %d %s", rec.Code, rec.Body.String())
	}
	agents, err := db.ListAgents(context.Background(), "")
	if err != nil || len(agents) != 0 {
		t.Errorf("agents = %v %v", agents, err)
	}
}

func TestAgentSignInCodeRedactedFromPaths(t *testing.T) {
	for in, want := range map[string]string{
		"/api/v1/agents/sign-in/requests/ABCD-EFGH":         "/api/v1/agents/sign-in/requests/redacted",
		"/api/v1/agents/sign-in/requests/ABCD-EFGH/approve": "/api/v1/agents/sign-in/requests/redacted/approve",
		"/api/v1/agents/sign-in/requests":                   "/api/v1/agents/sign-in/requests",
	} {
		if got := loggablePath(in); got != want {
			t.Errorf("loggablePath(%q) = %q", in, got)
		}
		if got := auditRequestPath(in); got != want {
			t.Errorf("auditRequestPath(%q) = %q", in, got)
		}
	}
}
