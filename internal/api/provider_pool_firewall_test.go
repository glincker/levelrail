package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/provision/hostingerfake"
	"github.com/glincker/levelrail/internal/store"
)

const poolTestAccount = "hostinger-main"

// poolFixture connects a fake Hostinger account and seeds one node linked to machine 101 when link is true.
func poolFixture(t *testing.T, link bool) (*Router, *http.Cookie, *hostingerfake.Server) {
	t.Helper()
	fake := hostingerfake.New()
	t.Cleanup(fake.Close)
	rt, cookie, _ := hostingerAccountRouter(t, fake.URL)
	body := `{"provider":"hostinger","method":"api_token","token":"` + fake.Token + `","label":"main","id":"` + poolTestAccount + `"}`
	if code, resp := teamDo(t, rt, http.MethodPost, "/api/v1/cloud-accounts", body, withCookie(cookie)); code != http.StatusCreated {
		t.Fatalf("create account = %d %s", code, resp)
	}
	if link {
		db := rt.apps.(*store.DB)
		seedNode(t, db, "n1", "edge")
		if err := db.SaveNodeProviderLink(context.Background(), store.NodeProviderLink{NodeID: "n1", AccountID: poolTestAccount, Provider: "hostinger", MachineID: "101"}); err != nil {
			t.Fatal(err)
		}
	}
	return rt, cookie, fake
}

func TestFirewallSyncOwnsOnlyItsRules(t *testing.T) {
	rt, cookie, fake := poolFixture(t, false)
	base := "/api/v1/cloud-accounts/" + poolTestAccount + "/machines/101/firewall"
	code, resp := teamDo(t, rt, http.MethodGet, base, "", withCookie(cookie))
	var view providerFirewallWire
	if code != http.StatusOK || json.Unmarshal([]byte(resp), &view) != nil || view.FirewallID != "7" || len(view.Desired) == 0 || view.InSync {
		t.Fatalf("get = %d %s", code, resp)
	}
	if code, _ := teamDo(t, rt, http.MethodPost, base+"/sync", `{"firewall_id":"7"}`, withCookie(cookie)); code != http.StatusConflict {
		t.Fatalf("sync without a node link = %d, want 409", code)
	}
	db := rt.apps.(*store.DB)
	seedNode(t, db, "n1", "edge")
	if err := db.SaveNodeProviderLink(context.Background(), store.NodeProviderLink{NodeID: "n1", AccountID: poolTestAccount, Provider: "hostinger", MachineID: "101"}); err != nil {
		t.Fatal(err)
	}
	if code, _ := teamDo(t, rt, http.MethodPost, base+"/sync", `{"firewall_id":"9"}`, withCookie(cookie)); code != http.StatusBadRequest {
		t.Fatalf("sync on a firewall not attached = %d, want 400", code)
	}
	if code, _ := teamDo(t, rt, http.MethodPost, base+"/sync", `{}`, withCookie(cookie)); code != http.StatusBadRequest {
		t.Fatalf("sync without firewall_id = %d, want 400", code)
	}
	code, resp = teamDo(t, rt, http.MethodPost, base+"/sync", `{"firewall_id":"7"}`, withCookie(cookie))
	var out providerFirewallWire
	if code != http.StatusOK || json.Unmarshal([]byte(resp), &out) != nil || !out.InSync || len(out.Owned) != len(out.Desired) {
		t.Fatalf("sync = %d %s", code, resp)
	}
	l, err := db.GetNodeProviderLink(context.Background(), "n1")
	if err != nil || l.OwnedFirewallRules == "[]" || !strings.Contains(l.OwnedFirewallRules, "UDP") {
		t.Fatalf("owned rules not persisted: %q %v", l.OwnedFirewallRules, err)
	}
	fake.Mu.Lock()
	defer fake.Mu.Unlock()
	foreign := false
	for _, r := range fake.Firewalls[0].Rules {
		if r.ID == 1 && r.Protocol == "SSH" {
			foreign = true
		}
	}
	if !foreign {
		t.Fatal("the rule this install does not own was changed")
	}
	for _, c := range fake.Calls {
		if strings.Contains(c, "activate") || strings.HasPrefix(c, "PUT") || (strings.HasPrefix(c, "POST") && strings.HasSuffix(c, "/firewall")) {
			t.Fatalf("forbidden provider call %q", c)
		}
	}
}

func TestFirewallSyncNeedsAttachedFirewall(t *testing.T) {
	rt, cookie, _ := poolFixture(t, false)
	base := "/api/v1/cloud-accounts/" + poolTestAccount + "/machines/102/firewall"
	code, resp := teamDo(t, rt, http.MethodGet, base, "", withCookie(cookie))
	var view providerFirewallWire
	if code != http.StatusOK || json.Unmarshal([]byte(resp), &view) != nil || view.FirewallID != "" {
		t.Fatalf("get = %d %s", code, resp)
	}
	if code, _ := teamDo(t, rt, http.MethodPost, base+"/sync", `{"firewall_id":"7"}`, withCookie(cookie)); code != http.StatusBadRequest {
		t.Fatalf("sync on a machine without a firewall = %d, want 400", code)
	}
}

func TestFirewallSyncPowerConfirmAndAgents(t *testing.T) {
	rt, cookie, _ := poolFixture(t, true)
	act := "/api/v1/cloud-accounts/" + poolTestAccount + "/instances/101/actions"
	for _, body := range []string{`{"action":"stop"}`, `{"action":"reboot","confirm":"other"}`} {
		if code, resp := teamDo(t, rt, http.MethodPost, act, body, withCookie(cookie)); code != http.StatusBadRequest || !strings.Contains(resp, "edge") {
			t.Fatalf("%s = %d %s, want 400 naming the node", body, code, resp)
		}
	}
	if code, resp := teamDo(t, rt, http.MethodPost, act, `{"action":"reboot","confirm":"edge"}`, withCookie(cookie)); code != http.StatusAccepted {
		t.Fatalf("confirmed reboot = %d %s", code, resp)
	}
	// Start never needs the name, and a machine behind no node never does either.
	if code, resp := teamDo(t, rt, http.MethodPost, act, `{"action":"start"}`, withCookie(cookie)); code != http.StatusAccepted {
		t.Fatalf("start = %d %s", code, resp)
	}
	free := "/api/v1/cloud-accounts/" + poolTestAccount + "/instances/102/actions"
	if code, resp := teamDo(t, rt, http.MethodPost, free, `{"action":"reboot"}`, withCookie(cookie)); code != http.StatusAccepted {
		t.Fatalf("unlinked reboot = %d %s", code, resp)
	}

	db := rt.apps.(*store.DB)
	ctx := context.Background()
	owner := store.User{ID: "user_power", Email: "power@example.com", DisplayName: "P", Abilities: []string{AbilityRoot}, CreatedAt: time.Now()}
	if err := db.CreateUser(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "agent", Name: "agent", TokenHash: hashToken("power-agent"), Abilities: []string{AbilityRoot}, OwnerUserID: owner.ID, AgentName: "bot"}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, act, strings.NewReader(`{"action":"stop","confirm":"edge"}`))
	req.Header.Set("Authorization", "Bearer power-agent")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("agent stop = %d %s, want 403", rec.Code, rec.Body)
	}
}

func TestPowerRefusedWhenBackingNodesUnknown(t *testing.T) {
	rt, cookie, _ := poolFixture(t, true)
	rt.nodes = nil
	act := "/api/v1/cloud-accounts/" + poolTestAccount + "/instances/102/actions"
	for _, a := range []string{"stop", "reboot"} {
		if code, resp := teamDo(t, rt, http.MethodPost, act, `{"action":"`+a+`"}`, withCookie(cookie)); code != http.StatusConflict {
			t.Fatalf("%s with unknown nodes = %d %s, want 409", a, code, resp)
		}
	}
	if code, resp := teamDo(t, rt, http.MethodPost, act, `{"action":"start"}`, withCookie(cookie)); code != http.StatusAccepted {
		t.Fatalf("start with unknown nodes = %d %s, want 202", code, resp)
	}
}

func TestFirewallSyncRefusesGroupSharedWithNonNodes(t *testing.T) {
	rt, cookie, fake := poolFixture(t, true)
	fake.Mu.Lock()
	fake.VMs[1].FirewallID = 7
	fake.Mu.Unlock()
	base := "/api/v1/cloud-accounts/" + poolTestAccount + "/machines/101/firewall"
	if code, resp := teamDo(t, rt, http.MethodPost, base+"/sync", `{"firewall_id":"7"}`, withCookie(cookie)); code != http.StatusConflict {
		t.Fatalf("sync on a shared group = %d %s, want 409", code, resp)
	}
}

func TestFirewallDesiredForWorkerOmitsControlPlanePorts(t *testing.T) {
	rt, _, _ := poolFixture(t, false)
	rt.firewallRequiredPorts = []int{8443, 7946}
	has := func(rules []provision.FirewallRule, port string) bool {
		for _, r := range rules {
			if r.Port == port && r.Protocol == "TCP" {
				return true
			}
		}
		return false
	}
	worker := rt.desiredNodeFirewallRules(context.Background(), store.NodeProviderLink{NodeID: "n1"})
	if has(worker, "8443") || has(worker, "7946") || !has(worker, "80") || !has(worker, "443") {
		t.Fatalf("worker rules = %+v", worker)
	}
	rt.localNodeID = "n1"
	cp := rt.desiredNodeFirewallRules(context.Background(), store.NodeProviderLink{NodeID: "n1"})
	if !has(cp, "8443") || !has(cp, "7946") {
		t.Fatalf("control plane rules = %+v", cp)
	}
}
