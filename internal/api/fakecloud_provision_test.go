package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/plugin/fakecloud"
	"github.com/glincker/levelrail/internal/plugin/pluginpb"
	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/store"
)

// fcProv puts the reference plugin's service behind the host adapter's error
// contract: a timeout is an unknown outcome, any other failure keeps its code.
// The adapter itself is covered in internal/plugin.
type fcProv struct {
	svc     *fakecloud.Service
	src     plugin.CredentialSource
	timeout time.Duration
}

func (p *fcProv) cred(ctx context.Context) []byte {
	b, _ := p.src(ctx, fakecloud.Name)
	return b
}

func (p *fcProv) ValidateCredential(ctx context.Context) (bool, string, error) {
	r, err := p.svc.ValidateCredential(ctx, &pluginpb.ValidateCredentialRequest{Credential: p.cred(ctx)})
	return r.GetOk(), r.GetDetail(), err
}

func (p *fcProv) ListRegions(ctx context.Context) ([]provision.Region, error) {
	r, err := p.svc.ListRegions(ctx, &pluginpb.ListCloudRegionsRequest{Credential: p.cred(ctx)})
	var out []provision.Region
	for _, x := range r.GetRegions() {
		out = append(out, provision.Region{ID: x.GetId(), Name: x.GetName()})
	}
	return out, err
}

func (p *fcProv) ListSizes(ctx context.Context, region string) ([]provision.Size, error) {
	r, err := p.svc.ListSizes(ctx, &pluginpb.ListCloudSizesRequest{Credential: p.cred(ctx), Region: region})
	var out []provision.Size
	for _, x := range r.GetSizes() {
		out = append(out, provision.Size{ID: x.GetId(), Name: x.GetName(), PriceMonthly: strconv.FormatFloat(x.GetMonthlyPrice(), 'f', 2, 64), Currency: x.GetCurrency()})
	}
	return out, err
}

func (p *fcProv) CreateServer(ctx context.Context, o provision.CreateOpts) (string, string, error) {
	cctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	r, err := p.svc.CreateServer(cctx, &pluginpb.CreateCloudServerRequest{
		Credential: p.cred(ctx), Region: o.Region, Size: o.Size, Name: o.Name, UserData: o.UserData, ProvisionId: o.ProvisionID, Tags: []string{o.ProvisionID},
	})
	if err != nil {
		if code := status.Code(err); code == codes.DeadlineExceeded {
			return "", "", fmt.Errorf("%w: timed out", plugin.ErrCreateOutcomeUnknown)
		}
		return "", "", &plugin.CloudCallError{Op: "create_server", Plugin: fakecloud.Name, Code: status.Code(err), Message: "failed"}
	}
	return r.GetServerId(), r.GetIpv4(), nil
}

func (p *fcProv) GetServer(ctx context.Context, id string) (provision.ServerStatus, string, error) {
	r, err := p.svc.GetServer(ctx, &pluginpb.GetCloudServerRequest{Credential: p.cred(ctx), ServerId: id})
	if err != nil {
		return "", "", err
	}
	if r.GetState() == pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE {
		return "", "", provision.ErrInstanceNotFound
	}
	return provision.ServerStatusRunning, r.GetIpv4(), nil
}

func (p *fcProv) DeleteServer(ctx context.Context, id string) error {
	_, err := p.svc.DeleteServer(ctx, &pluginpb.DeleteCloudServerRequest{Credential: p.cred(ctx), ServerId: id})
	return err
}

func (p *fcProv) ListServersByTag(ctx context.Context, tag string) ([]plugin.ServerRef, error) {
	r, err := p.svc.ListServersByTag(ctx, &pluginpb.ListCloudServersByTagRequest{Credential: p.cred(ctx), Tag: tag})
	var out []plugin.ServerRef
	for _, x := range r.GetServers() {
		out = append(out, plugin.ServerRef{ID: x.GetServerId(), Name: x.GetName(), IPv4: x.GetIpv4(), Status: provision.ServerStatusRunning})
	}
	return out, err
}

type fcHost struct {
	rec  plugin.Record
	prov *fcProv
}

func (h *fcHost) List(context.Context) ([]plugin.Record, error) { return []plugin.Record{h.rec}, nil }
func (h *fcHost) Get(context.Context, string) (plugin.Record, error) {
	return h.rec, nil
}

func (h *fcHost) CloudProvisioner(_ string, src plugin.CredentialSource) cloudPluginProvisioner {
	h.prov.src = src
	return h.prov
}

func fakecloudRouter(t *testing.T, credential string, budgetUSD int64) (*Router, *store.DB, *fakecloud.Service, *http.Cookie) {
	t.Helper()
	rt, db, _, _, secrets, cookie := registryFixture(t)
	svc := fakecloud.New(fakecloud.Config{})
	rt.cloudPlugins = &fcHost{rec: pluginRecordFor(fakecloud.Name, plugin.StateEnabled, 1), prov: &fcProv{svc: svc, timeout: 50 * time.Millisecond}}
	storePluginCredential(t, secrets, fakecloud.Name, credential)
	putBudget(t, db, store.SpendBudget{ScopeType: "instance", AmountMicros: budgetUSD * spendMicros})
	experimental.Set(experimental.Plugins)
	setSetting(t, rt, "provision.max_servers", `50`)
	return rt, db, svc, cookie
}

func fcProvision(rt *Router, cookie *http.Cookie, t *testing.T, name string) *httptest.ResponseRecorder {
	t.Helper()
	body := `{"provider":"fakecloud","region":"fc-east-1","size":"fc-medium","name":"` + name + `","control_plane_addr":"cp.example.com:9443"}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/provision", body))
	return rec
}

func TestFakecloudBudgetBlocksTheSecondCreate(t *testing.T) {
	rt, _, svc, cookie := fakecloudRouter(t, "tok-api-GOOD-1188", 20)
	if rec := fcProvision(rt, cookie, t, "edge-1"); rec.Code != http.StatusCreated {
		t.Fatalf("first create = %d %s", rec.Code, rec.Body.String())
	}
	rec := fcProvision(rt, cookie, t, "edge-2")
	if rec.Code == http.StatusCreated || !strings.Contains(rec.Body.String(), spendCodeExceeded) {
		t.Fatalf("a second 14.60 server must break a 20.00 budget: %d %s", rec.Code, rec.Body.String())
	}
	if svc.CreateCalls() != 1 || svc.LiveServers() != 1 {
		t.Fatalf("the plugin saw %d creates and holds %d servers, want 1 and 1", svc.CreateCalls(), svc.LiveServers())
	}
	if strings.Contains(rec.Body.String(), "tok-api-GOOD-1188") {
		t.Fatal("refusal leaked the credential")
	}
}

func TestFakecloudTimeoutKeepsCountingAndBlocksMore(t *testing.T) {
	rt, db, svc, cookie := fakecloudRouter(t, fakecloud.FaultTimeout, 20)
	if rec := fcProvision(rt, cookie, t, "edge-1"); rec.Code != http.StatusBadGateway {
		t.Fatalf("a hung create must fail: %d %s", rec.Code, rec.Body.String())
	}
	rows, err := db.ListNodeProvisions(context.Background())
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	if rows[0].Status != store.NodeProvisionStatusFailed || !spendHeld(rows[0]) {
		t.Fatalf("an unknown outcome must keep counting as spend: %+v", rows[0])
	}
	if rec := fcProvision(rt, cookie, t, "edge-2"); rec.Code == http.StatusCreated || !strings.Contains(rec.Body.String(), spendCodeExceeded) {
		t.Fatalf("the unsettled row must block a second create: %d %s", rec.Code, rec.Body.String())
	}
	if svc.CreateCalls() != 1 {
		t.Fatalf("create reached the plugin %d times, want 1 (never retried)", svc.CreateCalls())
	}
}

func TestFakecloudCreatedThenErrorIsReconciledByTag(t *testing.T) {
	rt, db, svc, cookie := fakecloudRouter(t, fakecloud.FaultCreatedThenError, 20)
	if rec := fcProvision(rt, cookie, t, "edge-1"); rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	rows, _ := db.ListNodeProvisions(context.Background())
	if len(rows) != 1 || rows[0].ProviderServerID == "" {
		t.Fatalf("the server found by tag must be recorded on the row: %+v", rows)
	}
	if svc.LiveServers() != 0 {
		t.Fatalf("the orphan must be deleted, %d servers are left", svc.LiveServers())
	}
	if spendHeld(rows[0]) {
		t.Fatalf("a deleted orphan must stop counting: %+v", rows[0])
	}
}
