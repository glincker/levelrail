package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func agentSignInPost(rt *Router, path, ip, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/sign-in/"+path, strings.NewReader(body))
	req.RemoteAddr = ip + ":4000"
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

func TestAgentSignInStartAndPoll(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	env := map[string]string{"APP_AGENT_SIGN_IN_ENABLED": "true", "APP_AGENT_SIGN_IN_START_PER_IP_PER_HOUR": "5", "APP_AGENT_SIGN_IN_PENDING_MAX": "6"}
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	loginTestSession(t, rt, db)
	if err := db.UpdateAIControlSettings(ctx, "operate", []string{"dev", "custom"}, "test"); err != nil {
		t.Fatal(err)
	}
	owner, err := db.GetUserByEmail(ctx, testAdminUsername)
	if err != nil {
		t.Fatal(err)
	}

	for _, body := range []string{
		`{"name":"","client_kind":"codex"}`,
		`{"name":"a\u202eb","client_kind":"codex"}`,
		`{"name":"c","client_kind":"nope"}`,
		`{"name":"c","client_kind":"codex","abilities":["root"]}`,
		`{"name":"c","client_kind":"codex","channel":"browser"}`,
	} {
		if rec := agentSignInPost(rt, "start", "192.0.2.9", body); rec.Code != http.StatusBadRequest {
			t.Errorf("start %s = %d %s", body, rec.Code, rec.Body.String())
		}
	}

	start := func(ip string) deviceStartResponse {
		t.Helper()
		rec := agentSignInPost(rt, "start", ip, `{"name":"coder","client_kind":"codex","abilities":["read","write"]}`)
		var out deviceStartResponse
		if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
		}
		return out
	}
	poll := func(code string) *httptest.ResponseRecorder {
		return agentSignInPost(rt, "token", "192.0.2.1", `{"device_code":"`+code+`"}`)
	}
	wantErr := func(step string, rec *httptest.ResponseRecorder, msg string) {
		t.Helper()
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), msg) {
			t.Errorf("%s = %d %s, want %s", step, rec.Code, rec.Body.String(), msg)
		}
	}
	lookup := func(s deviceStartResponse) *store.AgentSignInRequest {
		t.Helper()
		hash, err := rt.agentUserCodeHash(normalizeAgentUserCode(s.UserCode))
		if err != nil || hash == hashToken(normalizeAgentUserCode(s.UserCode)) {
			t.Fatalf("user code hash is not keyed: %v", err)
		}
		req, err := db.AgentSignInByUserCodeHash(ctx, hash)
		if err != nil {
			t.Fatal(err)
		}
		return req
	}
	decide := func(s deviceStartResponse, d store.AgentSignInDecision) {
		t.Helper()
		d.DecidedBy = owner.ID
		if err := db.DecideAgentSignIn(ctx, lookup(s).ID, d, time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	first := start("192.0.2.1")
	if !strings.HasSuffix(first.VerificationURIComplete, "/agent-sign-in?code="+first.UserCode) || len(first.UserCode) != 9 || first.Interval != 5 || first.ExpiresIn != 600 {
		t.Errorf("start response = %+v", first)
	}
	if row := lookup(first); strings.Contains(row.DeviceCodeHash+row.UserCodeHash, first.DeviceCode) || row.DeviceCodeHash != hashToken(first.DeviceCode) {
		t.Errorf("codes not stored hashed: %+v", row)
	}
	wantErr("unknown code", poll("nope"), msgAgentSignInExpired)
	wantErr("pending", poll(first.DeviceCode), msgAgentSignInPending)
	slow := poll(first.DeviceCode)
	wantErr("too fast", slow, msgAgentSignInSlow)
	if got := slow.Header().Get("Retry-After"); got != "10" {
		t.Errorf("Retry-After = %q", got)
	}

	denied := start("192.0.2.1")
	decide(denied, store.AgentSignInDecision{})
	wantErr("denied", poll(denied.DeviceCode), msgAgentSignInDenied)

	approved := start("192.0.2.1")
	// A grant that somehow holds root must still never reach the agent.
	decide(approved, store.AgentSignInDecision{Approve: true, GrantedAbilities: []string{AbilityRead, AbilityRoot}, LifetimeDays: 400})
	rec := poll(approved.DeviceCode)
	var got agentTokenResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.Token == "" {
		t.Fatalf("redeem = %d %s", rec.Code, rec.Body.String())
	}
	if got.Agent.OwnerUserID != owner.ID || len(got.Agent.Abilities) != 1 || got.Agent.Abilities[0] != AbilityRead || time.Until(got.Agent.ExpiresAt) > 90*24*time.Hour {
		t.Errorf("agent = %+v", got.Agent)
	}
	wantErr("single use", poll(approved.DeviceCode), msgAgentSignInExpired)
	if me := gateDo(rt, "GET", "/api/v1/agents/me", got.Token, ""); me.Code != http.StatusOK {
		t.Errorf("agent token = %d %s", me.Code, me.Body.String())
	}
	rows, err := db.ListAuditEntries(ctx, 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range rows {
		seen[e.Action] = true
		if e.Action == auditAgentSignInRequested && (e.ActorName != auditAgentSignInAnonymous || e.AgentName != "") {
			t.Errorf("anonymous audit row names the caller: %+v", e)
		}
		if strings.Contains(e.Detail+e.Path, approved.DeviceCode) {
			t.Errorf("audit row holds the device code: %+v", e)
		}
	}
	if !seen[auditAgentSignInRequested] || !seen[auditAgentSignInRedeemed] {
		t.Errorf("audit actions = %v", seen)
	}

	start("192.0.2.1")
	start("192.0.2.1")
	body := `{"name":"coder","client_kind":"codex"}`
	if rec := agentSignInPost(rt, "start", "192.0.2.1", body); rec.Code != http.StatusTooManyRequests {
		t.Errorf("per IP limit = %d %s", rec.Code, rec.Body.String())
	}
	for range 3 {
		start("192.0.2.2")
	}
	if rec := agentSignInPost(rt, "start", "192.0.2.3", body); rec.Code != http.StatusTooManyRequests {
		t.Errorf("pending cap = %d %s", rec.Code, rec.Body.String())
	}

	env["APP_AGENT_SIGN_IN_ENABLED"] = "false"
	for path, b := range map[string]string{"start": body, "token": `{"device_code":"` + first.DeviceCode + `"}`} {
		if rec := agentSignInPost(rt, path, "192.0.2.4", b); rec.Code != http.StatusForbidden {
			t.Errorf("disabled %s = %d %s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestAgentSignInPollLapsed(t *testing.T) {
	rt, db := agentSignInRouter(t, map[string]string{"APP_AGENT_SIGN_IN_ENABLED": "true"})
	now := time.Now().UTC()
	err := db.CreateAgentSignInRequest(context.Background(), store.AgentSignInRequest{
		ID: "asr_old", DeviceCodeHash: hashToken("old-code"), UserCodeHash: "u", Channel: "cli", Name: "x", ClientKind: "other",
		PollInterval: 5 * time.Second, CreatedAt: now.Add(-time.Hour), ExpiresAt: now.Add(-time.Minute),
	}, store.AgentSignInLimits{PendingMax: 5, PerIPMax: 5, PerIPSpan: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	rec := agentSignInPost(rt, "token", "192.0.2.1", `{"device_code":"old-code"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), msgAgentSignInExpired) {
		t.Errorf("lapsed = %d %s", rec.Code, rec.Body.String())
	}
}

func agentSignInRouter(t *testing.T, env map[string]string) (*Router, *store.DB) {
	t.Helper()
	rt, db := newTestRouter(t)
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	return rt, db
}

const agentSignInBody = `{"name":"coder","client_kind":"codex"}`

func TestAgentSignInOffByDefault(t *testing.T) {
	rt, _ := agentSignInRouter(t, map[string]string{})
	if rec := agentSignInPost(rt, "start", "192.0.2.1", agentSignInBody); rec.Code != http.StatusForbidden {
		t.Errorf("default start = %d %s", rec.Code, rec.Body.String())
	}
}

func TestAgentSignInIPv6Prefix(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"pending cap": {"APP_AGENT_SIGN_IN_ENABLED": "true"},
		"hourly cap":  {"APP_AGENT_SIGN_IN_ENABLED": "true", "APP_AGENT_SIGN_IN_START_PER_IP_PER_HOUR": "3", "APP_AGENT_SIGN_IN_PENDING_PER_IP_MAX": "50"},
	} {
		t.Run(name, func(t *testing.T) {
			rt, _ := agentSignInRouter(t, env)
			for _, host := range []string{"1", "2", "3"} {
				if rec := agentSignInPost(rt, "start", "[2001:db8:1:1::"+host+"]", agentSignInBody); rec.Code != http.StatusCreated {
					t.Fatalf("start %s = %d %s", host, rec.Code, rec.Body.String())
				}
			}
			if rec := agentSignInPost(rt, "start", "[2001:db8:1:1:ffff::9]", agentSignInBody); rec.Code != http.StatusTooManyRequests {
				t.Errorf("same /64 = %d %s", rec.Code, rec.Body.String())
			}
			if rec := agentSignInPost(rt, "start", "[2001:db8:1:2::1]", agentSignInBody); rec.Code != http.StatusCreated {
				t.Errorf("other /64 = %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}

// approvedAgentSignIn starts a request and approves it as owner, returning its device code.
func approvedAgentSignIn(t *testing.T, rt *Router, db *store.DB, ownerID string) string {
	t.Helper()
	rec := agentSignInPost(rt, "start", "192.0.2.1", agentSignInBody)
	var out deviceStartResponse
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
	}
	req, err := db.AgentSignInByDeviceHash(context.Background(), hashToken(out.DeviceCode))
	if err != nil {
		t.Fatal(err)
	}
	d := store.AgentSignInDecision{Approve: true, DecidedBy: ownerID, GrantedAbilities: []string{AbilityRead}, LifetimeDays: 1}
	if err := db.DecideAgentSignIn(context.Background(), req.ID, d, time.Now()); err != nil {
		t.Fatal(err)
	}
	return out.DeviceCode
}

func agentSignInOwner(t *testing.T) (*Router, *store.DB, string) {
	t.Helper()
	rt, db := agentSignInRouter(t, map[string]string{"APP_AGENT_SIGN_IN_ENABLED": "true"})
	loginTestSession(t, rt, db)
	owner, err := db.GetUserByEmail(context.Background(), testAdminUsername)
	if err != nil {
		t.Fatal(err)
	}
	return rt, db, owner.ID
}

func TestAgentSignInRedeemEmergencyLock(t *testing.T) {
	rt, db, owner := agentSignInOwner(t)
	ctx := context.Background()
	poll := func(code string) *httptest.ResponseRecorder {
		return agentSignInPost(rt, "token", "192.0.2.1", `{"device_code":"`+code+`"}`)
	}
	before := approvedAgentSignIn(t, rt, db, owner)
	if err := db.SetEmergencyLock(ctx, owner, "incident", time.Now()); err != nil {
		t.Fatal(err)
	}
	during := approvedAgentSignIn(t, rt, db, owner)
	if rec := poll(during); rec.Code != http.StatusLocked {
		t.Errorf("redeem while locked = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := db.ClearEmergencyLock(ctx, owner, time.Now()); err != nil {
		t.Fatal(err)
	}
	if rec := poll(before); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), msgAgentSignInExpired) {
		t.Errorf("approved before the lock = %d %s", rec.Code, rec.Body.String())
	}
}

func TestAgentSignInRedeemAfterRevokeAll(t *testing.T) {
	rt, db, owner := agentSignInOwner(t)
	code := approvedAgentSignIn(t, rt, db, owner)
	if err := db.RevokeAllAgents(context.Background(), owner); err != nil {
		t.Fatal(err)
	}
	rec := agentSignInPost(rt, "token", "192.0.2.1", `{"device_code":"`+code+`"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), msgAgentSignInExpired) {
		t.Errorf("redeem after revoke all = %d %s", rec.Code, rec.Body.String())
	}
}

type failingRedeemAudit struct{ AuditStore }

func (f failingRedeemAudit) SaveAuditEntry(ctx context.Context, e store.AuditEntry) error {
	if e.Action == auditAgentSignInRedeemed {
		return errors.New("audit disk full")
	}
	return f.AuditStore.SaveAuditEntry(ctx, e)
}

func TestAgentSignInRedeemFailsClosed(t *testing.T) {
	rt, db, owner := agentSignInOwner(t)
	ctx := context.Background()
	poll := func(code string) *httptest.ResponseRecorder {
		return agentSignInPost(rt, "token", "192.0.2.1", `{"device_code":"`+code+`"}`)
	}
	rt.auditLog = failingRedeemAudit{rt.auditLog}
	rec := poll(approvedAgentSignIn(t, rt, db, owner))
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "token\":") {
		t.Errorf("redeem without audit = %d %s", rec.Code, rec.Body.String())
	}
	agents, err := db.ListAgents(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range agents {
		if a.Status != store.AgentStatusRevoked {
			t.Errorf("unaudited agent left %s", a.Status)
		}
	}
	disabled := approvedAgentSignIn(t, rt, db, owner)
	if err := rt.authEngine.DisableUser(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if rec := poll(disabled); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), msgAgentSignInDenied) {
		t.Errorf("disabled approver = %d %s", rec.Code, rec.Body.String())
	}
}
