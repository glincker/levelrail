package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestNamedDeployFreezeRefusesWithConflictAndAllowsRootOverride(t *testing.T) {
	rt, _, cookie := newSafetyRouter(t, nil)
	now := time.Now().UTC()
	body := fmt.Sprintf(`{"name":"quarter end","kind":"once","starts_at":%q,"ends_at":%q,"scope":"apps","apps":["web"],"reason":"audit"}`,
		now.Add(-time.Hour).Format(time.RFC3339), now.Add(time.Hour).Format(time.RFC3339))
	created := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/deploy-freezes", body))
	if created.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", created.Code, created.Body.String())
	}
	var f struct{ ID string }
	_ = json.Unmarshal(created.Body.Bytes(), &f)
	if dup := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/deploy-freezes", body)); dup.Code != http.StatusConflict {
		t.Fatalf("duplicate name = %d", dup.Code)
	}
	if bad := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/deploy-freezes", `{"name":"x","kind":"weekly","scope":"all"}`)); bad.Code != http.StatusBadRequest {
		t.Fatalf("invalid weekly = %d", bad.Code)
	}

	blocked := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"nginx:2"}`))
	if blocked.Code != http.StatusConflict || !strings.Contains(blocked.Body.String(), `window \"quarter end\": audit`) {
		t.Fatalf("frozen deploy = %d %s", blocked.Code, blocked.Body.String())
	}
	ok := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"nginx:2","override_freeze":true,"override_reason":"hotfix"}`))
	if ok.Code != http.StatusAccepted {
		t.Fatalf("override = %d %s", ok.Code, ok.Body.String())
	}

	active := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/deploy-freezes/active?app=web", ""))
	if !strings.Contains(active.Body.String(), `"frozen":true`) {
		t.Fatalf("active = %s", active.Body.String())
	}
	if other := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/deploy-freezes/active?env=staging", "")); !strings.Contains(other.Body.String(), `"frozen":false`) {
		t.Fatalf("scoped freeze leaked to another app: %s", other.Body.String())
	}
	if del := serve(rt, authedRequest(t, cookie, http.MethodDelete, "/api/v1/deploy-freezes/"+f.ID, "")); del.Code != http.StatusNoContent {
		t.Fatalf("delete = %d", del.Code)
	}
	if after := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"nginx:3"}`)); after.Code != http.StatusAccepted {
		t.Fatalf("deploy after delete = %d %s", after.Code, after.Body.String())
	}
}
