package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
)

type protectHubFake struct{ consoleHubFake }

func (protectHubFake) Status(context.Context) (cloudflarehub.Status, error) {
	return cloudflarehub.Status{Check: &cloudflarehub.Check{AccountID: "acc1"}}, nil
}

func TestCloudflareProtectApplyConfirmRollback(t *testing.T) {
	var deletes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodDelete:
			deletes.Add(1)
			_, _ = fmt.Fprint(w, `{"success":true,"result":{}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			_, _ = fmt.Fprint(w, `{"success":true,"result":[{"id":"z1","name":"example.com","status":"active"}],"result_info":{"page":1,"total_pages":1}}`)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/settings"):
			_, _ = fmt.Fprint(w, `{"success":true,"result":[]}`)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/token"):
			_, _ = fmt.Fprint(w, `{"success":true,"result":"connector-secret"}`)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/access/organizations"):
			_, _ = fmt.Fprint(w, `{"success":true,"result":{"auth_domain":"team.cloudflareaccess.com"}}`)
		default:
			_, _ = fmt.Fprint(w, `{"success":true,"result":{"id":"x1","aud":"aud1","client_id":"cid","client_secret":"svc-secret"}}`)
		}
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })

	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	rt.dashboardListenAddr = "0.0.0.0:8080"
	cookie := loginTestSession(t, rt, db)

	rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/protect/plan", `{"target":"dashboard","hostname":"panel.example.com","zone":"example.com","access":{"emails":["me@example.com"]}}`)
	var plan cloudflarehub.ProtectPlan
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("plan %d: %s", rec.Code, rec.Body)
	}
	body := fmt.Sprintf(`{"plan_id":%q}`, plan.PlanID)

	if rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/protect/apply", body); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "step_up_required") {
		t.Fatalf("apply without grant: %d %s", rec.Code, rec.Body)
	}
	userID, _ := rt.currentSessionUserID(authedRequest(t, cookie, http.MethodGet, "/", ""))
	rt.envProtect.grants.issue(cookie.Value, userID, stepUpActionHubCritical, hubProviderCloudflare, stepUpMethodPassword, time.Minute, time.Now())

	rec = doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/protect/apply", body)
	var ro cloudflarehub.Rollout
	if err := json.Unmarshal(rec.Body.Bytes(), &ro); err != nil || rec.Code != http.StatusOK || ro.State != cloudflarehub.RolloutPendingVerify || ro.ExpiresAt == nil {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body)
	}
	if ro.ServiceTokenSecret != "svc-secret" || strings.Contains(rec.Body.String(), "connector-secret") {
		t.Fatalf("secrets handled wrong: %s", rec.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/protect/apply", body); rec.Code != http.StatusConflict {
		t.Fatalf("second apply: %d %s", rec.Code, rec.Body)
	}

	stale := func() { cloudflareHubLayer.put("x", &hubLayerEntry{}, cloudflareHubLayer.generation(), 100) }
	conf := fmt.Sprintf(`{"rollout_id":%q}`, ro.ID)
	if rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/protect/confirm", conf); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "confirm_wrong_path") {
		t.Fatalf("confirm from wrong host: %d %s", rec.Code, rec.Body)
	}

	stale()
	if rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/protect/rollback", conf); rec.Code != http.StatusOK || deletes.Load() == 0 {
		t.Fatalf("rollback: %d %s deletes=%d", rec.Code, rec.Body, deletes.Load())
	}
	if cloudflareHubLayer.get("x") != nil {
		t.Fatal("a rollback must drop the cached Cloudflare lists")
	}
	rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/protect/rollouts", "")
	if !strings.Contains(rec.Body.String(), `"state":"reverted"`) {
		t.Fatalf("rollouts: %s", rec.Body)
	}

	rec = doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/protect/apply", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("reapply: %d %s", rec.Code, rec.Body)
	}
	before := deletes.Load()
	if err := rt.tickProtectExpiry(context.Background(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if deletes.Load() == before {
		t.Fatal("expiry tick did not revert the lapsed rollout")
	}
	rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/protect/rollouts", "")
	if strings.Contains(rec.Body.String(), `"state":"pending_verify"`) {
		t.Fatalf("rollout still pending: %s", rec.Body)
	}
}

func TestCloudflareProtectApplyFinishesAfterClientDisconnect(t *testing.T) {
	ctx, disconnect := context.WithCancel(context.Background())
	defer disconnect()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			_, _ = fmt.Fprint(w, `{"success":true,"result":[{"id":"z1","name":"example.com","status":"active"}],"result_info":{"page":1,"total_pages":1}}`)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/settings"):
			_, _ = fmt.Fprint(w, `{"success":true,"result":[]}`)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/token"):
			_, _ = fmt.Fprint(w, `{"success":true,"result":"connector-secret"}`)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/access/organizations"):
			_, _ = fmt.Fprint(w, `{"success":true,"result":{"auth_domain":"team.cloudflareaccess.com"}}`)
		default:
			if r.Method == http.MethodPost {
				disconnect()
			}
			_, _ = fmt.Fprint(w, `{"success":true,"result":{"id":"x1","aud":"aud1","client_id":"cid","client_secret":"svc-secret"}}`)
		}
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })

	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	rt.dashboardListenAddr = "0.0.0.0:8080"
	cookie := loginTestSession(t, rt, db)
	rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/protect/plan", `{"target":"dashboard","hostname":"panel.example.com","zone":"example.com","access":{"emails":["me@example.com"]}}`)
	var plan cloudflarehub.ProtectPlan
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("plan %d: %s", rec.Code, rec.Body)
	}
	userID, _ := rt.currentSessionUserID(authedRequest(t, cookie, http.MethodGet, "/", ""))
	rt.envProtect.grants.issue(cookie.Value, userID, stepUpActionHubCritical, hubProviderCloudflare, stepUpMethodPassword, time.Minute, time.Now())

	req := authedRequest(t, cookie, http.MethodPost, "/api/v1/cloudflare/protect/apply", fmt.Sprintf(`{"plan_id":%q}`, plan.PlanID))
	rt.Handler().ServeHTTP(httptest.NewRecorder(), req.WithContext(ctx))
	if ctx.Err() == nil {
		t.Fatal("the client never disconnected")
	}
	rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/protect/rollouts", "")
	if !strings.Contains(rec.Body.String(), `"state":"pending_verify"`) || strings.Contains(rec.Body.String(), `"status":"pending","error"`) || strings.Contains(rec.Body.String(), `"status":"failed"`) {
		t.Fatalf("rollout after disconnect: %s", rec.Body)
	}
}
