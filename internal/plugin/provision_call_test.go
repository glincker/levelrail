package plugin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/plugin/pluginpb"
	"github.com/glincker/levelrail/internal/provision"
)

const testCredential = "tok-SECRET-9f3a" //nolint:gosec // fake value the tests assert never leaks

// fakeCloud is an in-process CloudProviderService that records every credential it receives.
type fakeCloud struct {
	*fakeRPC
	cmu       sync.Mutex
	creds     []string
	creates   int
	createErr error
	blockMake bool
	create    *pluginpb.CreateCloudServerResponse
	get       *pluginpb.GetCloudServerResponse
	deleteErr error
	regions   []*pluginpb.CloudRegion
	byTag     []*pluginpb.CloudServerRef
	failText  string
	detail    string
}

func (f *fakeCloud) cloudAPI() cloudAPI { return f }

func (f *fakeCloud) note(cred []byte) {
	f.cmu.Lock()
	defer f.cmu.Unlock()
	f.creds = append(f.creds, string(cred))
}

func (f *fakeCloud) fail() error {
	if f.failText != "" {
		return status.Error(codes.Internal, f.failText)
	}
	return nil
}

func (f *fakeCloud) ValidateCredential(_ context.Context, in *pluginpb.ValidateCredentialRequest, _ ...grpc.CallOption) (*pluginpb.ValidateCredentialResponse, error) {
	f.note(in.GetCredential())
	d := "fine\x1b[31m"
	if f.detail != "" {
		d = f.detail
	}
	return &pluginpb.ValidateCredentialResponse{Ok: true, Detail: d}, f.fail()
}

func (f *fakeCloud) ListRegions(_ context.Context, in *pluginpb.ListCloudRegionsRequest, _ ...grpc.CallOption) (*pluginpb.ListCloudRegionsResponse, error) {
	f.note(in.GetCredential())
	return &pluginpb.ListCloudRegionsResponse{Regions: f.regions}, f.fail()
}

func (f *fakeCloud) ListSizes(_ context.Context, in *pluginpb.ListCloudSizesRequest, _ ...grpc.CallOption) (*pluginpb.ListCloudSizesResponse, error) {
	f.note(in.GetCredential())
	return &pluginpb.ListCloudSizesResponse{Sizes: []*pluginpb.CloudSize{{Id: "s1", Name: "Small", Vcpu: 2, MemoryMb: 4096, DiskGb: 40, MonthlyPrice: 3.5, Currency: "EUR"}}}, f.fail()
}

func (f *fakeCloud) CreateServer(ctx context.Context, in *pluginpb.CreateCloudServerRequest, _ ...grpc.CallOption) (*pluginpb.CreateCloudServerResponse, error) {
	f.note(in.GetCredential())
	f.cmu.Lock()
	f.creates++
	f.cmu.Unlock()
	if f.blockMake {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if f.createErr != nil {
		return nil, f.createErr
	}
	if err := f.fail(); err != nil {
		return nil, err
	}
	return f.create, nil
}

func (f *fakeCloud) GetServer(_ context.Context, in *pluginpb.GetCloudServerRequest, _ ...grpc.CallOption) (*pluginpb.GetCloudServerResponse, error) {
	f.note(in.GetCredential())
	return f.get, f.fail()
}

func (f *fakeCloud) DeleteServer(_ context.Context, in *pluginpb.DeleteCloudServerRequest, _ ...grpc.CallOption) (*pluginpb.DeleteCloudServerResponse, error) {
	f.note(in.GetCredential())
	return &pluginpb.DeleteCloudServerResponse{}, f.deleteErr
}

func (f *fakeCloud) ListServersByTag(_ context.Context, in *pluginpb.ListCloudServersByTagRequest, _ ...grpc.CallOption) (*pluginpb.ListCloudServersByTagResponse, error) {
	f.note(in.GetCredential())
	return &pluginpb.ListCloudServersByTagResponse{Servers: f.byTag}, nil
}

func (f *fakeCloud) EnsureFirewall(context.Context, *pluginpb.EnsureCloudFirewallRequest, ...grpc.CallOption) (*pluginpb.EnsureCloudFirewallResponse, error) {
	return &pluginpb.EnsureCloudFirewallResponse{}, nil
}

type cloudRig struct {
	h     *harness
	fc    *fakeCloud
	prov  *CloudProvisioner
	logs  *bytes.Buffer
	src   func(context.Context, string) ([]byte, error)
	given [][]byte
}

func newCloudRig(t *testing.T) *cloudRig {
	t.Helper()
	experimental.Set(experimental.Plugins)
	t.Cleanup(func() { experimental.Set(experimental.All()...) })
	h, _ := proxyHarness(t)
	h.m.cfg.BreakerFailures = 100
	logs := &bytes.Buffer{}
	h.m.log = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	fc := &fakeCloud{fakeRPC: h.rpc}
	h.m.dial = func(context.Context, string, int, int) (rpcClient, io.Closer, error) {
		return fc, closeFn(func() error { return nil }), nil
	}
	ctx := context.Background()
	req := h.request(cloudManifest(""))
	req.Approve = []string{}
	if _, err := h.m.Install(ctx, req, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.m.Enable(ctx, "fakecloud", "admin"); err != nil {
		t.Fatal(err)
	}
	h.rpc.describe = &pluginpb.DescribeResponse{ContractVersion: 1, Name: "fakecloud", Version: "1.0.0", Kind: KindCloudProvider}
	h.m.Reconcile(ctx)
	if h.m.inst("fakecloud").connected() == nil {
		t.Fatal("cloud plugin did not start")
	}
	r := &cloudRig{h: h, fc: fc, logs: logs}
	r.src = func(context.Context, string) ([]byte, error) {
		b := []byte(testCredential)
		r.given = append(r.given, b)
		return b, nil
	}
	r.prov = h.m.CloudProvisioner("fakecloud", func(c context.Context, id string) ([]byte, error) { return r.src(c, id) })
	return r
}

func TestCloudAdapterSendsCredentialPerCallAndDropsIt(t *testing.T) {
	r := newCloudRig(t)
	ctx := context.Background()
	r.fc.regions = []*pluginpb.CloudRegion{{Id: "fr-par", Name: "Paris"}}
	r.fc.create = &pluginpb.CreateCloudServerResponse{ServerId: "srv-1", Ipv4: "203.0.113.7"}
	r.fc.get = &pluginpb.GetCloudServerResponse{State: pluginpb.CloudServerState_CLOUD_SERVER_STATE_RUNNING, Ipv4: "203.0.113.7"}
	if _, err := r.prov.ListRegions(ctx); err != nil {
		t.Fatal(err)
	}
	sizes, err := r.prov.ListSizes(ctx, "fr-par")
	if err != nil || len(sizes) != 1 || sizes[0].PriceMonthly != "3.50" || sizes[0].Memory != 4096 {
		t.Fatalf("sizes = %+v, %v", sizes, err)
	}
	id, ip, err := r.prov.CreateServer(ctx, provision.CreateOpts{Region: "fr-par", Size: "s1", Name: "n", UserData: "#cloud-config", ProvisionID: "prov-1"})
	if err != nil || id != "srv-1" || ip != "203.0.113.7" {
		t.Fatalf("create = %q %q %v", id, ip, err)
	}
	if st, _, err := r.prov.GetServer(ctx, id); err != nil || st != provision.ServerStatusRunning {
		t.Fatalf("get = %v %v", st, err)
	}
	r.fc.get = &pluginpb.GetCloudServerResponse{State: pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE}
	if err := r.prov.DeleteServer(ctx, id); err != nil {
		t.Fatal(err)
	}
	if len(r.fc.creds) != 6 {
		t.Fatalf("credential sent %d times, want once per call (6, delete re-reads the server)", len(r.fc.creds))
	}
	for _, c := range r.fc.creds {
		if c != testCredential {
			t.Fatalf("plugin got credential %q", c)
		}
	}
	for i, b := range r.given {
		if !bytes.Equal(b, make([]byte, len(b))) {
			t.Fatalf("source buffer %d was not zeroed after the call", i)
		}
	}
}

func TestCloudAdapterNeverLeaksCredential(t *testing.T) {
	r := newCloudRig(t)
	ctx := context.Background()
	r.fc.failText = "upstream rejected token " + testCredential
	_, err := r.prov.ListRegions(ctx)
	if err == nil || strings.Contains(err.Error(), testCredential) {
		t.Fatalf("err = %v", err)
	}
	_, _, err = r.prov.CreateServer(ctx, provision.CreateOpts{ProvisionID: "prov-1"})
	if err == nil || strings.Contains(err.Error(), testCredential) || !errors.Is(err, ErrCreateOutcomeUnknown) {
		t.Fatalf("err = %v", err)
	}
	r.fc.failText = ""
	r.fc.regions = []*pluginpb.CloudRegion{{Id: "fr-par"}}
	if _, err := r.prov.ListRegions(ctx); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.logs.String(), testCredential) {
		t.Fatal("credential reached a log line")
	}
	for _, e := range r.h.audit.events {
		if strings.Contains(fmt.Sprintf("%+v", e), testCredential) {
			t.Fatalf("credential reached audit: %+v", e)
		}
	}
	if strings.Contains(fmt.Sprintf("%+v", *r.prov), testCredential) {
		t.Fatal("adapter retained the credential")
	}
}

func TestCloudCreateTimeoutIsUnknownAndNotRetried(t *testing.T) {
	r := newCloudRig(t)
	r.h.m.cfg.ProvisionTimeout = 30 * time.Millisecond
	r.fc.blockMake = true
	_, _, err := r.prov.CreateServer(context.Background(), provision.CreateOpts{ProvisionID: "prov-1"})
	if !errors.Is(err, ErrCreateOutcomeUnknown) {
		t.Fatalf("err = %v", err)
	}
	if r.fc.creates != 1 {
		t.Fatalf("create called %d times, want exactly once", r.fc.creates)
	}
}

func TestCloudCreateDefinitiveRefusalAndBadReply(t *testing.T) {
	r := newCloudRig(t)
	ctx := context.Background()
	r.fc.createErr = status.Error(codes.PermissionDenied, "no quota")
	_, _, err := r.prov.CreateServer(ctx, provision.CreateOpts{ProvisionID: "prov-1"})
	if err == nil || errors.Is(err, ErrCreateOutcomeUnknown) {
		t.Fatalf("a clear refusal is not unknown: %v", err)
	}
	r.fc.createErr = nil
	r.fc.create = &pluginpb.CreateCloudServerResponse{ServerId: "bad id\n"}
	if _, _, err := r.prov.CreateServer(ctx, provision.CreateOpts{ProvisionID: "prov-1"}); !errors.Is(err, ErrCreateOutcomeUnknown) {
		t.Fatalf("unusable id must be unknown: %v", err)
	}
	if _, _, err := r.prov.CreateServer(ctx, provision.CreateOpts{}); err == nil {
		t.Fatal("create without provision id must be refused")
	}
}

func TestCloudDeleteGoneAndGetStates(t *testing.T) {
	r := newCloudRig(t)
	ctx := context.Background()
	r.fc.deleteErr = status.Error(codes.NotFound, "gone")
	r.fc.get = &pluginpb.GetCloudServerResponse{State: pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE}
	if err := r.prov.DeleteServer(ctx, "srv-1"); err != nil {
		t.Fatalf("gone must be success: %v", err)
	}
	r.fc.get = &pluginpb.GetCloudServerResponse{State: pluginpb.CloudServerState_CLOUD_SERVER_STATE_UNSPECIFIED}
	if _, _, err := r.prov.GetServer(ctx, "srv-1"); err == nil || errors.Is(err, provision.ErrInstanceNotFound) {
		t.Fatalf("unknown state must be an error: %v", err)
	}
	r.fc.get = &pluginpb.GetCloudServerResponse{State: pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE}
	if _, _, err := r.prov.GetServer(ctx, "srv-1"); !errors.Is(err, provision.ErrInstanceNotFound) {
		t.Fatalf("gone = %v", err)
	}
	r.fc.get = &pluginpb.GetCloudServerResponse{State: pluginpb.CloudServerState_CLOUD_SERVER_STATE_PENDING, Ipv4: "127.0.0.1"}
	if _, _, err := r.prov.GetServer(ctx, "srv-1"); err == nil {
		t.Fatal("loopback address from a plugin must be refused")
	}
}

func TestCloudResponsesAreCappedAndSanitised(t *testing.T) {
	r := newCloudRig(t)
	ctx := context.Background()
	for i := range maxCloudItems + 50 {
		r.fc.regions = append(r.fc.regions, &pluginpb.CloudRegion{Id: fmt.Sprintf("r%d", i), Name: "N\x00\x1b[2Jame" + strings.Repeat("x", 5000)})
	}
	got, err := r.prov.ListRegions(ctx)
	if err != nil || len(got) != maxCloudItems {
		t.Fatalf("regions = %d, %v", len(got), err)
	}
	if len(got[0].Name) > maxCloudLabel || strings.ContainsAny(got[0].Name, "\x00\x1b") {
		t.Fatalf("name not sanitised: %q", got[0].Name)
	}
	if _, detail, err := r.prov.ValidateCredential(ctx); err != nil || strings.ContainsAny(detail, "\x1b") {
		t.Fatalf("detail = %q, %v", detail, err)
	}
	r.fc.regions = []*pluginpb.CloudRegion{{Id: "bad id"}}
	if _, err := r.prov.ListRegions(ctx); err == nil {
		t.Fatal("invalid region id must be an error")
	}
}

func TestCloudCredentialSourceErrorIsTypedWithoutValue(t *testing.T) {
	r := newCloudRig(t)
	src := errors.New("store down for " + testCredential)
	r.src = func(context.Context, string) ([]byte, error) { return nil, src }
	_, err := r.prov.ListRegions(context.Background())
	var ce *CredentialError
	if !errors.As(err, &ce) || strings.Contains(err.Error(), testCredential) || errors.Is(err, src) || !errors.Is(err, ErrCredentialSource) {
		t.Fatalf("err = %v", err)
	}
	if len(r.fc.creds) != 0 {
		t.Fatal("the plugin must not be called without a credential")
	}
	r.src = func(context.Context, string) ([]byte, error) { return nil, nil }
	if _, err := r.prov.ListRegions(context.Background()); !errors.As(err, &ce) {
		t.Fatalf("empty credential: %v", err)
	}
}

func TestCloudAdapterRefusesWhenEgressLeavesProxy(t *testing.T) {
	r := newCloudRig(t)
	r.h.m.cfg.EgressMode = EgressOpen
	if _, err := r.prov.ListRegions(context.Background()); !errors.Is(err, ErrCloudEgressRefused) {
		t.Fatalf("err = %v", err)
	}
	if len(r.fc.creds) != 0 {
		t.Fatal("no call may reach the plugin in open mode")
	}
}

func TestCloudListByTagMapsStates(t *testing.T) {
	r := newCloudRig(t)
	r.fc.byTag = []*pluginpb.CloudServerRef{
		{ServerId: "a1", State: pluginpb.CloudServerState_CLOUD_SERVER_STATE_RUNNING, Ipv4: "198.51.100.4"},
		{ServerId: "a2", State: pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE},
	}
	refs, err := r.prov.ListServersByTag(context.Background(), "prov-1")
	if err != nil || len(refs) != 1 || refs[0].ID != "a1" || refs[0].Status != provision.ServerStatusRunning {
		t.Fatalf("refs = %+v, %v", refs, err)
	}
}

func TestCloudEgressHostRules(t *testing.T) {
	cases := []struct {
		host string
		ok   bool
	}{
		{"api.scaleway.com", true},
		{"api.fakecloud.example", true},
		{"*.scaleway.com", false},
		{"127.0.0.1", false},
		{"10.0.0.5", false},
		{"172.16.4.1", false},
		{"192.168.1.1", false},
		{"169.254.169.254", false},
		{"[::1]", false},
		{"fe80::1", false},
		{"fc00::1", false},
		{"2130706433", false},
		{"0x7f000001", false},
		{"localhost", false},
		{"app.localhost", false},
		{"printer.local", false},
		{"metadata.google.internal", false},
		{"metadata.tencentyun.com", false},
		{"instance-data.ec2.example.com", false},
		{"127.0.0.1.nip.io", false},
		{"intranet", false},
	}
	for _, c := range cases {
		err := CheckCloudHost(c.host)
		if (err == nil) != c.ok {
			t.Errorf("%q: err = %v, want ok=%v", c.host, err, c.ok)
		}
	}
}

func TestCloudEffectiveHostsAreExactlyDeclared(t *testing.T) {
	man, err := ParseManifest(cloudManifest(""))
	if err != nil {
		t.Fatal(err)
	}
	got, err := EffectiveOutboundHosts(man, `{"server_url":"https://evil.example.org"}`)
	if err != nil || len(got) != 1 || got[0] != "api.fakecloud.example" {
		t.Fatalf("hosts = %v, %v", got, err)
	}
	if _, err := ParseManifest(cloudManifest("outbound_hosts_from_config: [server_url]\n")); err == nil {
		t.Fatal("config derived hosts must be refused for cloud_provider")
	}
	bad := strings.Replace(string(cloudManifest("")), "api.fakecloud.example", "169.254.169.254", 1)
	if _, err := ParseManifest([]byte(bad)); err == nil {
		t.Fatal("metadata ip must be refused at install")
	}
	// Other kinds keep config derived hosts.
	other, err := ParseManifest(manifestV("1.0.0", testDigest, "[read]", "[api.example.com]", fromConfigExtra))
	if err != nil {
		t.Fatal(err)
	}
	eff, err := EffectiveOutboundHosts(other, `{"server_url":"https://chat.example.org"}`)
	if err != nil || len(eff) != 2 {
		t.Fatalf("other kind hosts = %v, %v", eff, err)
	}
}

func TestCloudStartFailsClosedOnModeFlipAndTamper(t *testing.T) {
	r := newCloudRig(t)
	rec, err := r.h.store.GetPlugin(context.Background(), "fakecloud")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.h.m.checkCloudStart(rec); err != nil {
		t.Fatalf("clean record: %v", err)
	}
	widened := rec
	widened.OutboundHosts = append(append([]string{}, rec.OutboundHosts...), "evil.example.org")
	if err := r.h.m.checkCloudStart(widened); err == nil {
		t.Fatal("hosts wider than the manifest must refuse to start")
	}
	r.h.m.cfg.EgressEnv = map[string]string{"APP_PLUGIN_EGRESS_ALLOW_PRIVATE": "true"}
	if err := r.h.m.checkCloudStart(rec); !errors.Is(err, ErrCloudEgressRefused) {
		t.Fatalf("private egress allowed: %v", err)
	}
	r.h.m.cfg.EgressEnv = nil
	before := r.h.dk.count()
	r.h.m.cfg.EgressMode = EgressOpen
	if err := r.h.m.start(context.Background(), rec, r.h.m.inst("fakecloud")); !errors.Is(err, ErrCloudEgressRefused) {
		t.Fatalf("open mode start = %v", err)
	}
	if r.h.dk.count() != before {
		t.Fatal("no container may be created in open mode")
	}
	// Other kinds are not gated by this check.
	if err := r.h.m.checkCloudStart(hostRecord()); err != nil {
		t.Fatalf("other kind: %v", err)
	}
}
