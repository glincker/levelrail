package api

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

// deleteFailingApps makes every service delete fail, so a teardown leaves its service behind.
type deleteFailingApps struct{ AppStore }

func (deleteFailingApps) DeleteDesiredService(context.Context, string) error {
	return errors.New("delete refused")
}

// domainProbeBuilder records, at the moment a deploy attaches a domain, whether its gate row exists
// and whether the route guard already lists the preview app.
type domainProbeBuilder struct {
	Builder
	f      *lifecycleFixture
	gated  []bool
	guards []bool
}

func (g *domainProbeBuilder) Deploy(ctx context.Context, req deploy.Request, p func(build.ProgressEvent)) (string, error) {
	if len(req.Service.Domains) > 0 {
		_, found, _ := g.f.db.GetDomainBasicAuth(ctx, req.Service.Domains[0])
		g.gated = append(g.gated, found)
		names, _ := g.f.rt.PreviewGateRequiredServices(ctx)
		listed := false
		for _, n := range names {
			listed = listed || n == req.ServiceName
		}
		g.guards = append(g.guards, listed)
	}
	return g.Builder.Deploy(ctx, req, p)
}

func probeBuilder(f *lifecycleFixture) *domainProbeBuilder {
	p := &domainProbeBuilder{Builder: f.rt.builder, f: f}
	f.rt.builder = p
	return p
}

func TestPreviewGate_RowExistsBeforeARedeployAttachesTheDomain(t *testing.T) {
	t.Run("pull request", func(t *testing.T) {
		f, _ := unconfiguredGateFixture(t)
		probe := probeBuilder(f)
		f.send("opened", 9, "sha1")
		dropGateRows(t, f)
		f.send("synchronize", 9, "sha2")
		assertProbe(t, probe)
	})
	t.Run("branch deploy", func(t *testing.T) {
		f, _ := unconfiguredGateFixture(t)
		setBranchDeployPolicy(t, f.rt, f.db, `{"mode":"patterns","patterns":["dev"]}`)
		probe := probeBuilder(f)
		sendBranchPush(f.rt, f.secret, "refs/heads/dev", "sha-a")
		dropGateRows(t, f)
		sendBranchPush(f.rt, f.secret, "refs/heads/dev", "sha-b")
		assertProbe(t, probe)
	})
	t.Run("image preview", func(t *testing.T) {
		f, _ := unconfiguredGateFixture(t)
		cookie := loginTestSession(t, f.rt, f.db)
		probe := probeBuilder(f)
		postImagePreview(t, f.rt, cookie, "7")
		dropGateRows(t, f)
		postImagePreview(t, f.rt, cookie, "7")
		assertProbe(t, probe)
	})
}

// dropGateRows simulates a domain that is owned by the preview but has no gate row yet.
func dropGateRows(t *testing.T, f *lifecycleFixture) {
	t.Helper()
	rows, err := f.db.ListDomainBasicAuth(context.Background())
	if err != nil || len(rows) == 0 {
		t.Fatalf("gate rows = %v err %v, want the first deploy to have written one", rows, err)
	}
	for _, r := range rows {
		if err := f.db.DeleteDomainBasicAuth(context.Background(), r.Domain); err != nil {
			t.Fatal(err)
		}
	}
}

func assertProbe(t *testing.T, p *domainProbeBuilder) {
	t.Helper()
	if len(p.gated) != 2 {
		t.Fatalf("deploys with a domain = %d, want 2", len(p.gated))
	}
	if p.gated[1] != true {
		t.Error("the redeploy attached the domain before its gate row existed")
	}
	if !p.guards[0] || !p.guards[1] {
		t.Errorf("route guard did not list the preview at deploy time: %v, a first deploy would be routed open", p.guards)
	}
}

func TestPreviewGateRequiredServices_FollowsThePolicy(t *testing.T) {
	f, _ := unconfiguredGateFixture(t)
	ctx := context.Background()
	f.send("opened", 9, "sha1")
	names, err := f.rt.PreviewGateRequiredServices(ctx)
	if err != nil || len(names) != 1 || names[0] != "web-pr-9" {
		t.Fatalf("names = %v err %v, want the default gate to list web-pr-9", names, err)
	}
	if err := f.db.SavePreviewAppSettings(ctx, store.PreviewAppSettings{AppName: "web", OnLimit: store.PreviewOnLimitEvictOldest, GateBasicAuth: false}); err != nil {
		t.Fatal(err)
	}
	if names, _ = f.rt.PreviewGateRequiredServices(ctx); len(names) != 0 {
		t.Fatalf("names = %v, want none once the gate is saved off", names)
	}
}

func TestPreviewGate_TeardownFailureKeepsThePreviewForRetry(t *testing.T) {
	failedGate := func(t *testing.T) (*lifecycleFixture, *bytes.Buffer) {
		f, logs := unconfiguredGateFixture(t)
		f.rt.secrets = nil
		f.rt.apps = deleteFailingApps{AppStore: f.rt.apps}
		return f, logs
	}
	t.Run("pull request", func(t *testing.T) {
		f, logs := failedGate(t)
		ctx := context.Background()
		f.send("opened", 9, "sha1")
		p, err := f.db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 9)
		if err != nil || p.Status != store.PreviewStatusFailed || p.Domain == "" || !strings.Contains(p.StatusReason, "cleanup pending") {
			t.Fatalf("preview = %+v err %v, want failed, domain kept, cleanup pending", p, err)
		}
		if _, err := f.db.GetDesiredService(ctx, p.PreviewAppID); err != nil {
			t.Fatalf("the left over service is not recorded: %v", err)
		}
		if strings.Contains(logs.String(), "password") && strings.Contains(logs.String(), "=") && strings.Contains(logs.String(), "Basic ") {
			t.Error("log carries credential material")
		}
		// A later sweep with a healthy store finishes the job.
		f.rt.apps = f.db
		if status, msg := f.rt.teardownPreviewRecord(ctx, *p); status != http.StatusOK {
			t.Fatalf("retry = %d %s, want a clean teardown", status, msg)
		}
		if _, err := f.db.GetDesiredService(ctx, p.PreviewAppID); err == nil {
			t.Error("the retry left the service desired")
		}
		if _, err := f.db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 9); err == nil {
			t.Error("the retry left the preview row")
		}
	})
	t.Run("image preview", func(t *testing.T) {
		f, _ := failedGate(t)
		cookie := loginTestSession(t, f.rt, f.db)
		postImagePreview(t, f.rt, cookie, "7")
		p, err := f.db.GetPreviewEnvironmentByAppAndPR(context.Background(), "web", 7)
		if err != nil || p.Status != store.PreviewStatusFailed || p.Domain == "" || !strings.Contains(p.StatusReason, "cleanup pending") {
			t.Fatalf("preview = %+v err %v, want failed with the domain kept for the retry", p, err)
		}
	})
	t.Run("branch deploy", func(t *testing.T) {
		f, _ := failedGate(t)
		setBranchDeployPolicy(t, f.rt, f.db, `{"mode":"patterns","patterns":["dev"]}`)
		sendBranchPush(f.rt, f.secret, "refs/heads/dev", "sha-a")
		rows, err := f.db.ListBranchDeploysByApp(context.Background(), "web")
		if err != nil || len(rows) != 1 || rows[0].Domain == "" || !strings.Contains(rows[0].StatusReason, "cleanup pending") {
			t.Fatalf("rows = %+v err %v, want the domain kept with cleanup pending", rows, err)
		}
	})
}

func TestRemoveImagePreviewService_ReportsALookupFailure(t *testing.T) {
	f, _ := unconfiguredGateFixture(t)
	f.rt.apps = lookupFailingApps{AppStore: f.rt.apps}
	if left := f.rt.removeImagePreviewService(context.Background(), "web-pr-7", true); len(left) != 1 {
		t.Fatalf("left = %v, want the service reported", left)
	}
}

type lookupFailingApps struct{ AppStore }

func (lookupFailingApps) GetDesiredService(context.Context, string) (*store.DesiredService, error) {
	return nil, errors.New("db down")
}
