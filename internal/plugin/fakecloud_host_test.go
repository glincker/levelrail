package plugin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/plugin/cloudcontract"
	"github.com/glincker/levelrail/internal/plugin/egress"
	"github.com/glincker/levelrail/internal/plugin/fakecloud"
	"github.com/glincker/levelrail/internal/plugin/pluginpb"
	"github.com/glincker/levelrail/internal/provision"
)

// cloudRPC lets the reference plugin's real service answer the host's cloud calls.
type cloudRPC struct {
	*fakeRPC
	pluginpb.CloudProviderServiceClient
}

func (c cloudRPC) cloudAPI() cloudAPI { return c.CloudProviderServiceClient }

type fakecloudRig struct {
	f    *marketFixture
	svc  *fakecloud.Service
	prov *CloudProvisioner
	cred string
	ctx  context.Context
}

// newFakecloudRig installs the reference plugin's own manifest through the install job path.
func newFakecloudRig(t *testing.T) *fakecloudRig {
	t.Helper()
	return newFakecloudRigWith(t, true, nil)
}

// newFakecloudRigWith lets a test drop the prepare_account declaration or serve another plugin service.
func newFakecloudRigWith(t *testing.T, declare bool, other pluginpb.CloudProviderServiceServer) *fakecloudRig {
	t.Helper()
	experimental.Set(experimental.Plugins)
	t.Cleanup(func() { experimental.Set(experimental.All()...) })
	f := newMarketFixture(t)
	h := f.h
	h.m.cfg.EgressMode, h.m.cfg.EgressImage = EgressProxy, "registry.example.com/levelrail:v1"
	h.m.pushFn = func(context.Context, string, egress.Policy) error { return nil }
	h.m.cfg.BreakerFailures = 100
	h.m.cfg.ProvisionTimeout = 5 * time.Second
	svc := fakecloud.New(fakecloud.Config{})
	var served pluginpb.CloudProviderServiceServer = svc
	if other != nil {
		served = other
	}
	client := cloudcontract.Dial(t, served)
	rpc := cloudRPC{fakeRPC: h.rpc, CloudProviderServiceClient: client}
	h.m.dial = func(context.Context, string, int, int) (rpcClient, io.Closer, error) {
		return rpc, closeFn(func() error { return nil }), nil
	}
	d, err := fakecloud.Plugin{}.Describe(context.Background(), &pluginpb.DescribeRequest{HostContractVersions: ContractVersions})
	if err != nil {
		t.Fatal(err)
	}
	h.rpc.describe = d

	raw, err := os.ReadFile("../../test/fixtures/plugin-fakecloud/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(raw), "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "image:") {
			lines[i] = "image: registry.example.com/example/plugin-fakecloud@" + testDigest
		}
		if strings.HasPrefix(l, "contract_version:") {
			lines[i] = "contract_version: 2"
		}
	}
	if declare {
		lines = append(lines, "readiness:", "  prepare_account: true")
	}
	e := f.entryFor(t, []byte(strings.Join(lines, "\n")), testDigest)
	f.publish(t, 1, e)
	job := runJob(t, f, InstallJobRequest{SourceID: BuiltinSourceID, PluginID: e.ID, Version: e.Version, Abilities: []string{AbilityRead}, TrustKeyID: e.PublisherKeyID})
	if job.State != JobReady {
		t.Fatalf("install job = %s: %s", job.State, job.Error)
	}
	r := &fakecloudRig{f: f, svc: svc, cred: "tok-host-GOOD-5530", ctx: context.Background()} //nolint:gosec // fake value
	r.prov = h.m.CloudProvisioner(fakecloud.Name, func(context.Context, string) ([]byte, error) { return []byte(r.cred), nil })
	return r
}

func (r *fakecloudRig) create(tag string) (string, string, error) {
	return r.prov.CreateServer(r.ctx, provision.CreateOpts{Region: "fc-east-1", Size: "fc-small", Name: "n-" + tag, UserData: "#cloud-config", ProvisionID: tag})
}

func TestFakecloudInstallsAndRunsTheFullLifecycle(t *testing.T) {
	r := newFakecloudRig(t)
	if rec, err := r.f.h.m.Get(r.ctx, fakecloud.Name); err != nil || rec.State != StateEnabled || rec.Kind != KindCloudProvider {
		t.Fatalf("record = %+v, %v", rec, err)
	}
	if ok, _, err := r.prov.ValidateCredential(r.ctx); err != nil || !ok {
		t.Fatalf("validate = %v, %v", ok, err)
	}
	sizes, err := r.prov.ListSizes(r.ctx, "fc-east-1")
	if err != nil || len(sizes) != 3 || sizes[0].PriceMonthly != "4.38" || sizes[0].Currency != "USD" {
		t.Fatalf("sizes = %+v, %v", sizes, err)
	}
	id, ip, err := r.create("prov-life")
	if err != nil || id == "" || ip == "" {
		t.Fatalf("create = %q %q %v", id, ip, err)
	}
	if st, _, err := r.prov.GetServer(r.ctx, id); err != nil || st != provision.ServerStatusRunning {
		t.Fatalf("get = %v, %v", st, err)
	}
	if err := r.prov.DeleteServer(r.ctx, id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, _, err := r.prov.GetServer(r.ctx, id); !errors.Is(err, provision.ErrInstanceNotFound) {
		t.Fatalf("a deleted server must read as gone: %v", err)
	}
	if err := r.prov.DeleteServer(r.ctx, id); err != nil {
		t.Fatalf("a second delete is success: %v", err)
	}
	for _, e := range r.f.h.audit.events {
		if strings.Contains(fmt.Sprintf("%+v", e), r.cred) {
			t.Fatalf("credential reached audit: %+v", e)
		}
	}
}

func TestFakecloudFaultModesThroughTheAdapter(t *testing.T) {
	r := newFakecloudRig(t)
	r.f.h.m.cfg.ProvisionTimeout = 50 * time.Millisecond
	t.Run("timeout is an unknown outcome and the plugin is called once", func(t *testing.T) {
		r.cred = fakecloud.FaultTimeout
		_, _, err := r.create("prov-timeout")
		if !errors.Is(err, ErrCreateOutcomeUnknown) {
			t.Fatalf("err = %v", err)
		}
		if n := r.svc.CreateCalls(); n != 1 {
			t.Fatalf("create reached the plugin %d times, want 1", n)
		}
	})
	t.Run("a server error is an unknown outcome with nothing to find", func(t *testing.T) {
		r.cred = fakecloud.Fault500
		_, _, err := r.create("prov-500")
		var ce *CloudCallError
		if !errors.Is(err, ErrCreateOutcomeUnknown) || errors.As(err, &ce) && ce.Code == codes.OK {
			t.Fatalf("err = %v", err)
		}
		r.cred = "tok-host-GOOD-5530"
		if refs, err := r.prov.ListServersByTag(r.ctx, "prov-500"); err != nil || len(refs) != 0 {
			t.Fatalf("refs = %+v, %v", refs, err)
		}
	})
	t.Run("created then error is reconcilable by tag", func(t *testing.T) {
		r.cred = fakecloud.FaultCreatedThenError
		if _, _, err := r.create("prov-cte"); !errors.Is(err, ErrCreateOutcomeUnknown) {
			t.Fatalf("err = %v", err)
		}
		r.cred = "tok-host-GOOD-5530"
		refs, err := r.prov.ListServersByTag(r.ctx, "prov-cte")
		if err != nil || len(refs) != 1 {
			t.Fatalf("the server must be findable by its tag: %+v, %v", refs, err)
		}
		if err := r.prov.DeleteServer(r.ctx, refs[0].ID); err != nil || r.svc.LiveServers() != 0 {
			t.Fatalf("orphan delete: %v, live %d", err, r.svc.LiveServers())
		}
	})
	t.Run("a bad credential is refused before any server exists", func(t *testing.T) {
		r.cred = fakecloud.FaultBadCredential
		if ok, _, err := r.prov.ValidateCredential(r.ctx); err != nil || ok {
			t.Fatalf("validate = %v, %v", ok, err)
		}
		_, _, err := r.create("prov-bad")
		if err == nil || errors.Is(err, ErrCreateOutcomeUnknown) || r.svc.LiveServers() != 0 {
			t.Fatalf("a refused credential is a definite failure: %v", err)
		}
	})
}

func TestFakecloudPassesTheContractKit(t *testing.T) {
	r := newFakecloudRig(t)
	r.f.h.m.cfg.ProvisionTimeout = 50 * time.Millisecond
	hang := r.f.h.m.CloudProvisioner(fakecloud.Name, func(context.Context, string) ([]byte, error) { return []byte(fakecloud.FaultTimeout), nil })
	cloudcontract.Run(t, cloudcontract.Target{
		Client:        cloudcontract.Dial(t, r.svc),
		Credential:    []byte("tok-kit-GOOD-7421"),
		BadCredential: []byte(fakecloud.FaultBadCredential),
		CreateCalls:   r.svc.CreateCalls,
		HostCreateTimeout: func(ctx context.Context, tag string) error {
			_, _, err := hang.CreateServer(ctx, provision.CreateOpts{Region: "fc-east-1", Size: "fc-small", ProvisionID: tag})
			if !errors.Is(err, ErrCreateOutcomeUnknown) {
				return fmt.Errorf("want unknown outcome, got %w", err)
			}
			return err
		},
	})
}
