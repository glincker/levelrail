package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func setAgentSetting(t *testing.T, rt *Router, key, raw string) {
	t.Helper()
	if _, err := rt.RuntimeSettings().Set(context.Background(), key, json.RawMessage(raw), "test"); err != nil {
		t.Fatalf("set %s: %v", key, err)
	}
}

func TestAgentDestructiveNeedsOneTimeApproval(t *testing.T) {
	rt, db, admin, token := heldDeploySetup(t)
	setAgentSetting(t, rt, runtimesettings.KeyAgentDestructiveApproval, `true`)
	stop := "/api/v1/apps/devapp/stop"

	h := holdFor(t, rt, token, stop, ``)
	svc, err := db.GetDesiredService(context.Background(), "devapp")
	if err != nil || svc.Suspended {
		t.Fatalf("held stop ran: %v %+v", err, svc)
	}
	if r := gateDo(rt, "POST", "/api/v1/deploy-approvals/"+h.ApprovalID+"/approve", token, `{}`); r.Code != http.StatusForbidden {
		t.Fatalf("agent approve = %d, want 403", r.Code)
	}
	if r := apiDo(t, rt, admin, "POST", "/api/v1/deploy-approvals/"+h.ApprovalID+"/approve", `{}`); r.Code != http.StatusOK {
		t.Fatalf("admin approve = %d %s", r.Code, r.Body.String())
	}
	if r := gateDo(rt, "POST", stop, token, ``); r.Code >= http.StatusMultipleChoices || r.Code == http.StatusAccepted {
		t.Fatalf("approved retry = %d %s", r.Code, r.Body.String())
	}
	if next := holdFor(t, rt, token, stop, ``); next.ApprovalID == h.ApprovalID {
		t.Fatal("a grant was reused")
	}
}

func TestAgentDestructiveRefusedWithoutApprovals(t *testing.T) {
	rt, _, _, token := heldDeploySetup(t)
	setAgentSetting(t, rt, runtimesettings.KeyAgentDestructiveApproval, `true`)
	rt.deployApprovals = nil
	if r := gateDo(rt, "DELETE", "/api/v1/apps/devapp", token, ``); r.Code != http.StatusForbidden {
		t.Fatalf("delete with nobody to ask = %d %s, want 403", r.Code, r.Body.String())
	}
}

func TestAgentProjectWriteScope(t *testing.T) {
	rt, db, admin, token := heldDeploySetup(t)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "loose", Image: "img:v1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	setAgentSetting(t, rt, runtimesettings.KeyAgentWriteScope, `"projects"`)
	setAgentSetting(t, rt, runtimesettings.KeyAgentWriteProjects, `["proj_other"]`)

	for _, c := range []struct{ method, path string }{
		{"POST", "/api/v1/apps/devapp/stop"},
		{"POST", "/api/v1/apps/loose/stop"},
		{"POST", "/api/v1/apps"},
	} {
		if r := gateDo(rt, c.method, c.path, token, `{}`); r.Code != http.StatusForbidden {
			t.Errorf("%s %s outside scope = %d, want 403", c.method, c.path, r.Code)
		}
	}
	if r := gateDo(rt, "GET", "/api/v1/apps/devapp", token, ``); r.Code != http.StatusOK {
		t.Errorf("read outside scope = %d, want 200", r.Code)
	}
	if r := gateDo(rt, "PUT", "/api/v1/settings/runtime/"+runtimesettings.KeyAgentWriteScope, token, `{"value":"all"}`); r.Code != http.StatusForbidden {
		t.Errorf("agent widened its own scope: %d", r.Code)
	}
	if r := apiDo(t, rt, admin, "POST", "/api/v1/apps/devapp/stop", ``); r.Code == http.StatusForbidden {
		t.Errorf("a person is not scoped: %s", r.Body.String())
	}
	setAgentSetting(t, rt, runtimesettings.KeyAgentWriteProjects, `["proj_global"]`)
	if r := gateDo(rt, "POST", "/api/v1/apps/devapp/stop", token, ``); r.Code == http.StatusForbidden {
		t.Errorf("in scope stop = %d %s", r.Code, r.Body.String())
	}
}
