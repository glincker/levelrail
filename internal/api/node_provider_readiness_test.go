package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/plugin/fakecloud"
	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

func (p *fcProv) DescribeReadiness(ctx context.Context, region string) ([]plugin.ReadinessCheck, error) {
	r, err := p.svc.DescribeReadiness(ctx, &pluginpb.DescribeReadinessRequest{Credential: p.cred(ctx), Region: region})
	var out []plugin.ReadinessCheck
	for _, x := range r.GetChecks() {
		out = append(out, plugin.ReadinessCheck{ID: x.GetId(), Label: x.GetLabel(), State: strings.ToLower(strings.TrimPrefix(x.GetState().String(), "READINESS_STATE_")), Detail: x.GetDetail(), Fix: strings.ToLower(strings.TrimPrefix(x.GetFix().String(), "READINESS_FIX_"))})
	}
	return out, err
}

func (p *fcProv) PrepareAccount(ctx context.Context, region string, ids []string) ([]plugin.PrepareResult, error) {
	r, err := p.svc.PrepareAccount(ctx, &pluginpb.PrepareAccountRequest{Credential: p.cred(ctx), Region: region, CheckIds: ids})
	var out []plugin.PrepareResult
	for _, x := range r.GetResults() {
		out = append(out, plugin.PrepareResult{CheckID: x.GetCheckId(), State: strings.ToLower(strings.TrimPrefix(x.GetState().String(), "READINESS_STATE_")), Detail: x.GetDetail(), CreatedIDs: append([]string{}, x.GetCreatedIds()...)})
	}
	return out, err
}

func readinessReq(rt *Router, t *testing.T, method, path, body string, withCookie bool) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	var req *http.Request
	if withCookie {
		req = authedRequest(t, readinessCookie, method, path, body)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
	}
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

// readinessCookie is set per test, these tests do not run in parallel.
var readinessCookie *http.Cookie

func TestNodeProviderReadinessGetPrepareAndAudit(t *testing.T) {
	const cred = "tok-api-READY-4417" //nolint:gosec // fake value
	rt, _, _, cookie := fakecloudRouter(t, cred, 20)
	readinessCookie = cookie
	base := "/api/v1/node-providers/" + fakecloud.Name + "/readiness"

	rec := readinessReq(rt, t, http.MethodGet, base+"?region=fc-east-1", "", true)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), cred) {
		t.Fatalf("get = %d %s", rec.Code, rec.Body.String())
	}
	var got nodeProviderReadinessResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Checks) != 3 {
		t.Fatalf("body = %s, %v", rec.Body.String(), err)
	}

	body := `{"region":"fc-east-1","check_ids":["network"]}`
	for i := 0; i < 2; i++ {
		rec = readinessReq(rt, t, http.MethodPost, base+"/prepare", body, true)
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), cred) {
			t.Fatalf("prepare %d = %d %s", i, rec.Code, rec.Body.String())
		}
	}
	if svc := rt.cloudPlugins.(*fcHost).prov.svc; svc.ResourcesMade() != 1 || svc.PrepareCalls() != 2 {
		t.Fatalf("made %d resources in %d calls, want 1 in 2", svc.ResourcesMade(), svc.PrepareCalls())
	}

	rec = readinessReq(rt, t, http.MethodPost, base+"/prepare", `{"region":"fc-east-1","check_ids":["no_such_check"]}`, true)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown check id = %d %s", rec.Code, rec.Body.String())
	}
	if rec = readinessReq(rt, t, http.MethodPost, base+"/prepare", `{"region":"fc-east-1","check_ids":[]}`, true); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty ids = %d", rec.Code)
	}
	if rec = readinessReq(rt, t, http.MethodGet, base+"?region=fc-east-1", "", false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d", rec.Code)
	}
}

func TestNodeProviderReadinessIsPluginOnlyAndInTheHub(t *testing.T) {
	rt, _, _, cookie := fakecloudRouter(t, "tok-api-HUB-3301", 20) //nolint:gosec // fake value
	readinessCookie = cookie
	if rec := readinessReq(rt, t, http.MethodGet, "/api/v1/node-providers/hetzner/readiness?region=x", "", true); rec.Code != http.StatusConflict {
		t.Fatalf("built in provider = %d %s", rec.Code, rec.Body.String())
	}
	readinessReq(rt, t, http.MethodGet, "/api/v1/node-providers/fakecloud/readiness?region=fc-east-1", "", true)
	rec := readinessReq(rt, t, http.MethodGet, "/api/v1/node-providers/fakecloud/hub", "", true)
	var hub struct {
		Readiness *hubReadinessBlock `json:"readiness"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &hub); err != nil || hub.Readiness == nil {
		t.Fatalf("hub = %d %s", rec.Code, rec.Body.String())
	}
	if hub.Readiness.OK != 1 || hub.Readiness.Missing != 1 || hub.Readiness.CheckedAt == nil {
		t.Fatalf("summary = %+v", hub.Readiness)
	}
}

func TestNodeProviderReadinessReturnsTheCapabilityMatrix(t *testing.T) {
	rt, _, _, cookie := fakecloudRouter(t, "tok-api-CAPS-5521", 20) //nolint:gosec // fake value
	readinessCookie = cookie
	host := rt.cloudPlugins.(*fcHost)
	host.rec.Manifest = strings.Replace(host.rec.Manifest, "contract_version: 1", "contract_version: 2", 1) + "readiness:\n  capabilities:\n" +
		"    - { id: servers_create_delete, needs: [ecs:RunInstances], unlocked_by: [AliyunECSFullAccess], checks: [credential_valid] }\n" +
		"    - { id: account_network_prepare, needs: [vpc:CreateVpc], unlocked_by: [AliyunVPCFullAccess], checks: [credential_valid, network] }\n" +
		"    - { id: sizes_prices, needs: [ecs:DescribePrice], checks: [network] }\n" +
		"    - { id: billing_read, needs: [bss:QueryAccountBalance], checks: [quota] }\n"
	rec := readinessReq(rt, t, http.MethodGet, "/api/v1/node-providers/fakecloud/readiness?region=fc-east-1", "", true)
	var got nodeProviderReadinessResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("get = %d %s", rec.Code, rec.Body.String())
	}
	want := []string{plugin.CapEnabled, plugin.CapPartial, plugin.CapOff, plugin.CapUnknown, plugin.CapUnknown, plugin.CapUnknown}
	if len(got.Capabilities) != len(want) {
		t.Fatalf("capabilities = %+v", got.Capabilities)
	}
	for i, c := range got.Capabilities {
		if c.ID != plugin.CapabilityIDs[i] || c.State != want[i] || c.Needs == nil || c.UnlockedBy == nil {
			t.Fatalf("row %d = %+v, want state %s", i, c, want[i])
		}
	}
	if strings.Contains(rec.Body.String(), "tok-api-CAPS-5521") {
		t.Fatal("matrix leaked the credential")
	}
}

func TestNodeProviderConnectTestAndHubCarryDisplayName(t *testing.T) {
	rt, _, _, cookie := fakecloudRouter(t, "tok-api-NAME-9902", 20) //nolint:gosec // fake value
	readinessCookie = cookie
	host := rt.cloudPlugins.(*fcHost)
	host.rec.Manifest += "display_name: Fake cloud\n"
	rec := readinessReq(rt, t, http.MethodGet, "/api/v1/node-providers/fakecloud/hub", "", true)
	if !strings.Contains(rec.Body.String(), `"display_name":"Fake cloud"`) {
		t.Fatalf("hub lacks display_name: %s", rec.Body.String())
	}
	rec = readinessReq(rt, t, http.MethodGet, "/api/v1/node-providers", "", true)
	if !strings.Contains(rec.Body.String(), `"display_name":"Fake cloud"`) {
		t.Fatalf("list lacks display_name: %s", rec.Body.String())
	}
}
