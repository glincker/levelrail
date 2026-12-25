package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/agentaddr"
	"github.com/glincker/levelrail/internal/store"
)

type fakeAgentDials map[string]agent.SessionDial

func (fakeAgentDials) Disconnect(string) {}

func (f fakeAgentDials) SessionDials() map[string]agent.SessionDial { return f }

const agentAddressesURL = "/api/v1/mesh/agent-addresses"

func agentAddressesDo(t *testing.T, rt *Router, cookie *http.Cookie, method, target, body string) (*httptest.ResponseRecorder, agentAddressesResource) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, target, body))
	var res agentAddressesResource
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	return rec, res
}

func newAgentAddressRouter(t *testing.T) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	rt, db, cookie := newMeshSettingsRouter(t, false)
	WithFixit(db)(rt)
	WithDoctorAgentAdvertise("203.0.113.10", 9443)(rt)
	return rt, db, cookie
}

func TestAgentAddresses_ChangeShowsServersAndForgetIsBound(t *testing.T) {
	rt, db, cookie := newAgentAddressRouter(t)
	seedNode(t, db, "node_a", "alpha")
	seedNode(t, db, "node_b", "beta")
	dials := fakeAgentDials{
		"node_a": {LocalIP: "203.0.113.10"},
		"node_b": {ServerName: "cp.example.com"},
	}
	WithNodeSessionCloser(dials)(rt)

	if rec, _ := meshSettingsDo(t, rt, cookie, http.MethodPut, `{"agent_host":"cp.example.com"}`); rec.Code != http.StatusOK {
		t.Fatalf("change = %d %s", rec.Code, rec.Body)
	}
	_, res := agentAddressesDo(t, rt, cookie, http.MethodGet, agentAddressesURL, "")
	if res.Target != "cp.example.com:9443" || len(res.Old) != 1 || len(res.Servers) != 2 {
		t.Fatalf("list = %+v", res)
	}
	old := res.Old[0]
	if old.Address != "203.0.113.10" || len(old.Using) != 1 || old.Using[0] != "alpha" || old.Confirm == "" {
		t.Fatalf("old = %+v", old)
	}
	if res.Servers[0].State != agentUsesOld || res.Servers[1].State != agentUsesCurrent {
		t.Fatalf("servers = %+v", res.Servers)
	}

	target := agentAddressesURL + "/" + url.PathEscape(old.Address)
	rec, _ := agentAddressesDo(t, rt, cookie, http.MethodDelete, target, "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "alpha") {
		t.Fatalf("forget in use = %d %s", rec.Code, rec.Body)
	}
	// A server that turned up after the list was shown voids the confirmation.
	seedNode(t, db, "node_c", "gamma")
	rec, _ = agentAddressesDo(t, rt, cookie, http.MethodDelete, target+"?confirm="+old.Confirm, "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "gamma") {
		t.Fatalf("forget with an older list = %d %s", rec.Code, rec.Body)
	}
	dials["node_a"] = agent.SessionDial{ServerName: "cp.example.com"}
	dials["node_c"] = agent.SessionDial{ServerName: "cp.example.com"}
	rec, res = agentAddressesDo(t, rt, cookie, http.MethodDelete, target, "")
	if rec.Code != http.StatusOK || len(res.Old) != 0 {
		t.Fatalf("forget unused = %d %+v", rec.Code, res)
	}
	rec, _ = agentAddressesDo(t, rt, cookie, http.MethodDelete, agentAddressesURL+"/cp.example.com", "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("forget current = %d", rec.Code)
	}
}

func TestAgentAddresses_UnclearServersBlockOnlyWhatTheyMayUse(t *testing.T) {
	rt, db, cookie := newAgentAddressRouter(t)
	seedNode(t, db, "node_a", "alpha")
	WithNodeSessionCloser(fakeAgentDials{"node_a": {LocalIP: "172.17.0.2"}})(rt)
	for _, host := range []string{"198.51.100.7", "old.example.com"} {
		if rec, _ := agentAddressesDo(t, rt, cookie, http.MethodPost, agentAddressesURL, `{"address":"`+host+`"}`); rec.Code != http.StatusOK {
			t.Fatalf("add %s = %d %s", host, rec.Code, rec.Body)
		}
	}
	_, res := agentAddressesDo(t, rt, cookie, http.MethodGet, agentAddressesURL, "")
	if len(res.Old) != 2 || len(res.Old[0].Unclear) != 1 || len(res.Old[1].Unclear) != 0 {
		t.Fatalf("old = %+v", res.Old)
	}
	if res.Servers[0].State != agentUsesIP || res.Servers[0].Address != "" {
		t.Fatalf("server = %+v", res.Servers[0])
	}
}

func TestAgentAddresses_AddRefusals(t *testing.T) {
	rt, db, cookie := newAgentAddressRouter(t)
	for _, host := range []string{"", "*.example.com", "https://x.example.com", "x.example.com:9443", "0.0.0.0"} {
		if rec, _ := agentAddressesDo(t, rt, cookie, http.MethodPost, agentAddressesURL, `{"address":"`+host+`"}`); rec.Code != http.StatusBadRequest {
			t.Errorf("add %q = %d, want 400", host, rec.Code)
		}
	}
	user := storeUserWithAbilitiesForTest(t, db, "writer@example.com", []string{AbilityRead, AbilityWrite})
	writer := sessionCookieForTest(t, rt, user.ID)
	for _, m := range []string{http.MethodGet, http.MethodPost} {
		if rec, _ := agentAddressesDo(t, rt, writer, m, agentAddressesURL, `{"address":"old.example.com"}`); rec.Code != http.StatusForbidden {
			t.Errorf("%s without root = %d, want 403", m, rec.Code)
		}
	}
	if rec, _ := agentAddressesDo(t, rt, writer, http.MethodDelete, agentAddressesURL+"/203.0.113.10", ""); rec.Code != http.StatusForbidden {
		t.Errorf("DELETE without root = %d, want 403", rec.Code)
	}
}

// Both ways to change the address go through changeAgentHost, so both keep the old one.
func TestAgentAddresses_FixKeepsTheOldAddress(t *testing.T) {
	rt, db := newFixitRouter(t)
	WithDoctorAgentAdvertise("127.0.0.1", 9443)(rt)
	cookie := loginTestSession(t, rt, db)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/fixes/mesh.public_address.set/apply", `{"params":{"host":"203.0.113.9"}}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("apply = %d %s", rec.Code, rec.Body)
	}
	hosts, err := agentaddr.Known(t.Context(), db, "127.0.0.1")
	if err != nil || len(hosts) != 2 || hosts[1] != "127.0.0.1" {
		t.Fatalf("known = %v %v", hosts, err)
	}
}

func TestAgentAddresses_CommandOnlyFromACheckedHost(t *testing.T) {
	rt, db, cookie := newAgentAddressRouter(t)
	seedNode(t, db, "node_a", "alpha")
	if err := db.UpdateNodeAgentInfo(t.Context(), "node_a", store.NodeAgentInfo{OS: "linux"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]bool{"cp.example.com": true, "::ffff:1.2.3.4%'; cmd; '": false} {
		if err := db.SetFixitSetting(t.Context(), settingAgentAdvertiseHost, host, "test", time.Now()); err != nil {
			t.Fatal(err)
		}
		_, res := agentAddressesDo(t, rt, cookie, http.MethodGet, agentAddressesURL, "")
		if len(res.Servers) != 1 || (res.Servers[0].Command != "") != want || (res.Target != "") != want {
			t.Errorf("host %q: target %q servers %+v", host, res.Target, res.Servers)
		}
	}
}

func TestAgentAddresses_AgentTokensAreRefused(t *testing.T) {
	rt, db, _ := newAgentAddressRouter(t)
	const token = "address-agent-token"
	if err := db.SaveAPIToken(t.Context(), store.APIToken{ID: "agent", Name: "agent", AgentName: "bot", TokenHash: hashToken(token), Abilities: []string{AbilityRoot}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][3]string{
		{http.MethodPut, "/api/v1/mesh/settings", `{"agent_host":"cp.example.com"}`},
		{http.MethodPost, agentAddressesURL, `{"address":"cp.example.com"}`},
		{http.MethodDelete, agentAddressesURL + "/cp.example.com", ""},
	} {
		req := httptest.NewRequest(c[0], c[1], strings.NewReader(c[2]))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s = %d, want 403", c[0], c[1], rec.Code)
		}
	}
	if v, _, _ := db.GetFixitSetting(t.Context(), settingAgentAdvertiseHost); v != "" {
		t.Errorf("an agent token changed the address to %q", v)
	}
	if !agentSafetySettingWrite(http.MethodPost, publicAddressFixPath) {
		t.Error("the address fix is open to agent tokens")
	}
}
