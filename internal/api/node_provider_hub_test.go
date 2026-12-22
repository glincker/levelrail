package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/store"
)

func decodeHub(t *testing.T, rec *httptest.ResponseRecorder) nodeProviderHubResponse {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("hub status %d: %s", rec.Code, rec.Body.String())
	}
	var out nodeProviderHubResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func seedHubRows(t *testing.T, db *store.DB) {
	const m = spendMicros
	saveProv(t, db, heldRow("h-active", "hetzner", "t1", "u1", 730*m))
	unknown := heldRow("h-unknown", "hetzner", "t1", "u1", 365*m)
	unknown.Status, unknown.FailureReason = store.NodeProvisionStatusFailed, "boom"+store.NodeProvisionOutcomeUnknownNote
	saveProv(t, db, unknown)
	released := heldRow("h-released", "hetzner", "t1", "u1", 100*m)
	released.ReleasedAt = time.Now()
	saveProv(t, db, released)
	saveProv(t, db, heldRow("h-other", "hetzner", "other-team", "u9", 50*m))
	saveProv(t, db, heldRow("v-other-provider", "vultr", "t1", "u1", 7*m))
}

func TestHubBuiltinShapeSpendAndActions(t *testing.T) {
	rt, db, cookie := guardFixture(t, &fakeNodeProvisioner{})
	seedHubRows(t, db)
	putBudget(t, db, store.SpendBudget{ScopeType: "instance", Provider: "hetzner", AmountMicros: 1000 * spendMicros})
	rec := provReq(rt, cookie, t, http.MethodGet, "/api/v1/node-providers/hetzner/hub", "")
	if strings.Contains(rec.Body.String(), "v-other-provider") {
		t.Fatal("another provider's server leaked")
	}
	if !strings.Contains(rec.Body.String(), `"plugin":null`) {
		t.Fatalf("built in must have plugin null: %s", rec.Body.String())
	}
	hub := decodeHub(t, rec)
	if hub.Provider.Source != "builtin" || hub.Provider.Name != "Hetzner" || !hub.Credential.Stored {
		t.Fatalf("provider/credential block: %+v %+v", hub.Provider, hub.Credential)
	}
	states := map[string]string{}
	counted := map[string]bool{}
	for _, s := range hub.Servers.Items {
		states[s.ProvisionID], counted[s.ProvisionID] = s.State, s.CountedInBudget
	}
	want := map[string]string{"h-active": "active", "h-unknown": "unknown_outcome", "h-released": "released", "h-other": "active"}
	for id, st := range want {
		if states[id] != st {
			t.Errorf("%s state %q, want %q (%v)", id, states[id], st, states)
		}
	}
	if !counted["h-unknown"] || counted["h-released"] {
		t.Fatalf("unknown_outcome must count and released must not: %v", counted)
	}
	if hub.Servers.ActiveCount != 3 || hub.Spend.CountedServers != 3 || hub.Spend.UnknownOutcomeServers != 1 {
		t.Fatalf("counts active=%d %+v", hub.Servers.ActiveCount, hub.Spend)
	}
	// 730 + 365 + 50 held monthly, unknown outcome included.
	if hub.Spend.CommittedMicros != 1145*spendMicros || hub.Spend.HourlyBurnMicros != 1145*spendMicros/730 {
		t.Fatalf("spend %+v", hub.Spend)
	}
	if !hub.Actions.CanAddServer || !hub.Actions.CanDisconnect || hub.Actions.CanUninstall {
		t.Fatalf("root actions %+v", hub.Actions)
	}
	if len(hub.Activity) == 0 {
		t.Fatal("activity must list provisioning events")
	}
}

func TestHubSpendMatchesSummaryEndpoint(t *testing.T) {
	rt, db, cookie := guardFixture(t, &fakeNodeProvisioner{})
	seedHubRows(t, db)
	b := putBudget(t, db, store.SpendBudget{ScopeType: "instance", Provider: "hetzner", AmountMicros: 1200 * spendMicros})
	hub := decodeHub(t, provReq(rt, cookie, t, http.MethodGet, "/api/v1/node-providers/hetzner/hub", ""))
	var sum spendSummaryResponse
	if err := json.Unmarshal(provReq(rt, cookie, t, http.MethodGet, "/api/v1/spend-budgets/summary", "").Body.Bytes(), &sum); err != nil {
		t.Fatal(err)
	}
	var row *spendSummaryRow
	for i := range sum.Scopes {
		if sum.Scopes[i].BudgetID == b.ID {
			row = &sum.Scopes[i]
		}
	}
	if row == nil || len(hub.Spend.Budgets) != 1 {
		t.Fatalf("budget missing: %+v %+v", sum, hub.Spend)
	}
	got := hub.Spend.Budgets[0]
	if formatMicros(got.UsedMicros) != row.Committed || got.State != "warning" || row.State != "warning" {
		t.Fatalf("hub %+v vs summary %+v", got, row)
	}
	if got.UsedMicros != hub.Spend.CommittedMicros {
		t.Fatalf("budget used %d != committed %d", got.UsedMicros, hub.Spend.CommittedMicros)
	}
}

func TestHubViewerSeesDataNotActionsAndNotOtherTeams(t *testing.T) {
	rt, db, _ := guardFixture(t, &fakeNodeProvisioner{})
	seedHubRows(t, db)
	seedBoundTestToken(t, db, "tok-hub-ro", "hub-ro-token", AbilityRead)
	rec := bearerGet(rt, "/api/v1/node-providers/hetzner/hub", "hub-ro-token")
	hub := decodeHub(t, rec)
	if hub.Actions != (hubActions{}) {
		t.Fatalf("viewer actions must be false: %+v", hub.Actions)
	}
	if hub.Provider.ID != "hetzner" || !hub.Credential.Stored {
		t.Fatalf("viewer still sees provider data: %+v", hub)
	}
	for _, id := range []string{"h-other", "other-team", "u9"} {
		if strings.Contains(rec.Body.String(), id) {
			t.Fatalf("viewer sees another team's data %q: %s", id, rec.Body.String())
		}
	}
}

func TestHubUnknownProviderIs404(t *testing.T) {
	rt, _, cookie := guardFixture(t, &fakeNodeProvisioner{})
	if rec := provReq(rt, cookie, t, http.MethodGet, "/api/v1/node-providers/nope/hub", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestHubServersLimitAndCursor(t *testing.T) {
	rt, db, cookie := guardFixture(t, &fakeNodeProvisioner{})
	for i, id := range []string{"p1", "p2", "p3"} {
		p := heldRow(id, "hetzner", "t1", "u1", spendMicros)
		p.CreatedAt = time.Now().Add(-time.Duration(i+1) * time.Hour)
		saveProv(t, db, p)
	}
	first := decodeHub(t, provReq(rt, cookie, t, http.MethodGet, "/api/v1/node-providers/hetzner/hub?limit=2", ""))
	if len(first.Servers.Items) != 2 || first.Servers.NextCursor != "p2" {
		t.Fatalf("first page %+v", first.Servers)
	}
	if first.Servers.ActiveCount != 3 || first.Spend.CountedServers != 3 {
		t.Fatalf("counts must cover every page: %+v %+v", first.Servers, first.Spend)
	}
	next := decodeHub(t, provReq(rt, cookie, t, http.MethodGet, "/api/v1/node-providers/hetzner/hub?limit=2&cursor=p2", ""))
	if len(next.Servers.Items) != 1 || next.Servers.Items[0].ProvisionID != "p3" || next.Servers.NextCursor != "" {
		t.Fatalf("second page %+v", next.Servers)
	}
}

func TestHubPluginBlockAndDisabledStillServes(t *testing.T) {
	rt, _, _, _, secrets, cookie := registryFixture(t, pluginRecordFor("scaleway", plugin.StateEnabled, 1))
	storePluginCredential(t, secrets, "scaleway", `{"access_key":"SCWTOPSECRETVALUE"}`)
	rec := provReq(rt, cookie, t, http.MethodGet, "/api/v1/node-providers/scaleway/hub", "")
	if strings.Contains(rec.Body.String(), "SCWTOPSECRETVALUE") {
		t.Fatal("stored credential leaked into the hub")
	}
	hub := decodeHub(t, rec)
	p := hub.Plugin
	if p == nil || !p.Installed || !p.Enabled || p.Version != "1.2.3" || !p.Signed || p.Publisher != "Example Org" || len(p.DigestShort) != 12 {
		t.Fatalf("plugin block %+v", p)
	}
	if hub.Provider.Source != "plugin" || !hub.Actions.CanAddServer || !hub.Actions.CanUninstall {
		t.Fatalf("plugin hub %+v", hub)
	}
	rt2, _, _, _, secrets2, cookie2 := registryFixture(t, pluginRecordFor("scaleway", plugin.StateDisabled, 1))
	storePluginCredential(t, secrets2, "scaleway", "{}")
	off := decodeHub(t, provReq(rt2, cookie2, t, http.MethodGet, "/api/v1/node-providers/scaleway/hub", ""))
	if off.Plugin == nil || off.Plugin.Enabled || off.Actions.CanAddServer || off.Actions.CanRotateCredential {
		t.Fatalf("disabled plugin must serve 200 with actions off: %+v", off)
	}
}
