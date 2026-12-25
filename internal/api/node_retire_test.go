package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/plugin/fakecloud"
	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/store"
)

type retireRuntime struct {
	docker.Runtime
	containers []string
	volumes    []string
	err        error
}

func (r *retireRuntime) ListByPrefix(context.Context, string) ([]docker.ContainerState, error) {
	out := make([]docker.ContainerState, 0, len(r.containers))
	for _, n := range r.containers {
		out = append(out, docker.ContainerState{Name: n})
	}
	return out, r.err
}

func (r *retireRuntime) ListNodeVolumes(context.Context) ([]docker.NamedVolume, error) {
	out := make([]docker.NamedVolume, 0, len(r.volumes))
	for _, n := range r.volumes {
		out = append(out, docker.NamedVolume{Name: n, SizeBytes: -1})
	}
	return out, nil
}

type retireFixture struct {
	rt      *Router
	db      *store.DB
	cookie  *http.Cookie
	fake    *fakeNodeProvisioner
	runtime *retireRuntime
}

func newRetireFixture(t *testing.T) *retireFixture {
	t.Helper()
	ctx := context.Background()
	secrets := newFakeNodeProviderSecrets()
	_ = secrets.SetValue(ctx, store.NodeProviderSecretsKey("hetzner"), store.NodeProviderTokenEnvKey, "tok")
	f := &retireFixture{fake: &fakeNodeProvisioner{getIPAddr: "203.0.113.7"}}
	f.rt, f.db = newTestRouterWithNodeProvisioning(t, secrets, f.fake)
	f.runtime = &retireRuntime{containers: []string{f.rt.brand.AgentName()}}
	f.rt.execRuntime = func(string) (docker.Runtime, error) { return f.runtime, nil }
	f.cookie = loginTestSession(t, f.rt, f.db)
	created := time.Now().Add(-time.Hour)
	if err := f.db.SaveNodeProvision(ctx, store.NodeProvision{
		ID: "npv_1", Provider: "hetzner", Region: "fsn1", Size: "cx22", Name: "web-1", Role: "general", NodeID: "node_1",
		Status: store.NodeProvisionStatusReady, ProviderServerID: "srv-1", IPAddress: "203.0.113.7", CreatedAt: created, UpdatedAt: created,
	}); err != nil {
		t.Fatal(err)
	}
	seedNode(t, f.db, "node_1", "web-1")
	if err := f.db.SetNodeSchedulable(ctx, "node_1", false); err != nil {
		t.Fatal(err)
	}
	f.connectFrom(t, "::ffff:203.0.113.7", time.Now().Add(-time.Minute))
	return f
}

func (f *retireFixture) connectFrom(t *testing.T, ip string, at time.Time) {
	t.Helper()
	ev := store.NodeSecurityEvent{NodeID: "node_1", Kind: store.SecurityKindConnect, Outcome: store.SecurityOutcomeAccepted, SourceIP: ip}
	if err := f.db.AddNodeSecurityEvent(context.Background(), ev, store.SecurityEventPolicy{PerNodeCap: 100}, at); err != nil {
		t.Fatal(err)
	}
}

func (f *retireFixture) plan(t *testing.T) nodeRetireCheck {
	t.Helper()
	rec := mnDo(t, f.rt, f.cookie, http.MethodGet, "/api/v1/nodes/node_1/drain-plan?retire=true", "")
	var got drainPlanResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK || got.Retire == nil {
		t.Fatalf("plan = %d %s (%v)", rec.Code, rec.Body.String(), err)
	}
	return *got.Retire
}

const retirePath = "/api/v1/node-provisions/npv_1?retire_node=node_1&server_id=srv-1"

func TestNodeRetireDestroysOnlyTheMatchedEmptyServer(t *testing.T) {
	f := newRetireFixture(t)
	got := f.plan(t)
	if got.CloudServer == nil || got.CloudServer.ServerID != "srv-1" || got.blocker() != "" {
		t.Fatalf("plan = %+v", got)
	}
	if len(f.fake.deletedIDs) != 0 {
		t.Fatalf("the plan deleted %v", f.fake.deletedIDs)
	}
	if rec := mnDo(t, f.rt, f.cookie, http.MethodDelete, retirePath, ""); rec.Code != http.StatusOK {
		t.Fatalf("retire = %d %s", rec.Code, rec.Body.String())
	}
	if len(f.fake.deletedIDs) != 1 || f.fake.deletedIDs[0] != "srv-1" {
		t.Fatalf("deleted = %v", f.fake.deletedIDs)
	}
	if _, err := f.db.GetNode(context.Background(), "node_1"); !errors.Is(err, store.ErrNodeNotFound) {
		t.Fatalf("node record still there: %v", err)
	}
}

func TestNodeRetireRefusals(t *testing.T) {
	ctx := context.Background()
	addProvision := func(t *testing.T, f *retireFixture, change func(*store.NodeProvision)) {
		t.Helper()
		p, err := f.db.GetNodeProvision(ctx, "npv_1")
		if err != nil {
			t.Fatal(err)
		}
		p.ID = "npv_2"
		change(&p)
		if err := f.db.SaveNodeProvision(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name  string
		setup func(t *testing.T, f *retireFixture)
		path  string
		want  string
	}{
		{"container left", func(_ *testing.T, f *retireFixture) { f.runtime.containers = append(f.runtime.containers, "mine") }, "", "containers (mine)"},
		{"volume left", func(_ *testing.T, f *retireFixture) { f.runtime.volumes = []string{"db-main-data"} }, "", "volumes (db-main-data)"},
		{"agent does not answer", func(_ *testing.T, f *retireFixture) { f.runtime.err = errors.New("dial 10.0.0.9: secret detail") }, "", "could not be checked"},
		{"no runtime", func(_ *testing.T, f *retireFixture) { f.rt.execRuntime = nil }, "", "could not be checked"},
		{"app placed since", func(t *testing.T, f *retireFixture) {
			if err := f.db.SaveDesiredService(ctx, store.DesiredService{Name: "late", Image: "img:1", Port: 3000}); err != nil {
				t.Fatal(err)
			}
			if err := f.db.UpdateServiceNode(ctx, "late", "node_1"); err != nil {
				t.Fatal(err)
			}
		}, "", "still runs workloads"},
		{"open for new apps", func(t *testing.T, f *retireFixture) {
			if err := f.db.SetNodeSchedulable(ctx, "node_1", true); err != nil {
				t.Fatal(err)
			}
		}, "", "drain it first"},
		{"agent on another address", func(t *testing.T, f *retireFixture) { f.connectFrom(t, "198.51.100.9", time.Now()) }, "", "connects from 198.51.100.9"},
		{"two servers for one node", func(t *testing.T, f *retireFixture) {
			addProvision(t, f, func(p *store.NodeProvision) { p.ProviderServerID = "srv-2" })
		}, "", "more than one cloud server"},
		{"same name, not linked", func(t *testing.T, f *retireFixture) {
			addProvision(t, f, func(p *store.NodeProvision) { p.NodeID = "" })
		}, "", "not linked to this node"},
		{"provider does not know the server while the agent is online", func(t *testing.T, f *retireFixture) {
			if err := f.db.UpdateNodeStatus(ctx, "node_1", store.NodeStatusOnline); err != nil {
				t.Fatal(err)
			}
			f.fake.getErr = &provision.ProviderError{Status: http.StatusNotFound, Body: "secret detail"}
		}, "", "did not confirm server srv-1"},
		{"provider error", func(_ *testing.T, f *retireFixture) {
			f.fake.getErr = &provision.ProviderError{Status: http.StatusInternalServerError, Body: "secret detail"}
		}, "", "did not confirm server srv-1"},
		{"provider reports another address", func(_ *testing.T, f *retireFixture) { f.fake.getIPAddr = "198.51.100.9" }, "", "may be another server"},
		{"provider reports no address", func(_ *testing.T, f *retireFixture) { f.fake.getIPAddr = "" }, "", "may be another server"},
		{"still being removed", func(t *testing.T, f *retireFixture) {
			if err := f.db.UpdateNodeProvisionStatus(ctx, "npv_1", store.NodeProvisionStatusDestroying, "srv-1", "203.0.113.7", "node_1", "", time.Now()); err != nil {
				t.Fatal(err)
			}
			f.fake.getIPAddr = ""
		}, "", "still being removed"},
		{"another server id", nil, "/api/v1/node-provisions/npv_1?retire_node=node_1&server_id=srv-9", "not the one that was shown"},
		{"no server id", nil, "/api/v1/node-provisions/npv_1?retire_node=node_1", "not the one that was shown"},
		{"empty node", nil, "/api/v1/node-provisions/npv_1?retire_node=&server_id=srv-1", "own server"},
		{"force", nil, retirePath + "&force=true", "force cannot be used"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newRetireFixture(t)
			if tc.setup != nil {
				tc.setup(t, f)
			}
			before, err := f.db.GetNodeProvision(ctx, "npv_1")
			if err != nil {
				t.Fatal(err)
			}
			path := tc.path
			if path == "" {
				path = retirePath
			}
			rec := mnDo(t, f.rt, f.cookie, http.MethodDelete, path, "")
			if rec.Code < 400 || rec.Code >= 500 || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("retire = %d %s, want a refusal with %q", rec.Code, rec.Body.String(), tc.want)
			}
			if strings.Contains(rec.Body.String(), "secret detail") {
				t.Fatalf("the refusal leaks the transport error: %s", rec.Body.String())
			}
			if len(f.fake.deletedIDs) != 0 {
				t.Fatalf("provider was asked to delete %v", f.fake.deletedIDs)
			}
			if _, err := f.db.GetNode(ctx, "node_1"); err != nil {
				t.Fatalf("node record is gone: %v", err)
			}
			if p, err := f.db.GetNodeProvision(ctx, "npv_1"); err != nil || p.Status != before.Status {
				t.Fatalf("provision = %+v, %v, want it still %s", p, err, before.Status)
			}
		})
	}
}

func TestNodeRetireDeletesWithTheCredentialThatFoundTheServer(t *testing.T) {
	f := newRetireFixture(t)
	resolved := 0
	f.rt.nodeProvisionerFactory = func(string, string) (NodeProvisioner, error) {
		resolved++
		return f.fake, nil
	}
	if rec := mnDo(t, f.rt, f.cookie, http.MethodDelete, retirePath, ""); rec.Code != http.StatusOK {
		t.Fatalf("retire = %d %s", rec.Code, rec.Body.String())
	}
	if resolved != 1 || f.fake.getCalls != 2 || len(f.fake.deletedIDs) != 1 {
		t.Fatalf("resolved %d times, %d lookups, deleted %v, want one resolve, a lookup before and after, one delete", resolved, f.fake.getCalls, f.fake.deletedIDs)
	}
}

// A plugin provisioner reads its credential per call, so a swap after the lookup must not reach the delete.
func TestNodeRetirePinsThePluginCredential(t *testing.T) {
	ctx := context.Background()
	const before, after = "tok-api-GOOD-1188", "tok-api-GOOD-2299"
	rt, _, _, _ := fakecloudRouter(t, before)
	if _, problem := rt.retireProvisioner(ctx, store.NodeProvision{Provider: fakecloud.Name}); problem != "" {
		t.Fatal(problem)
	}
	if err := rt.nodeProviderSecrets.SetValue(ctx, store.NodeProviderSecretsKey(fakecloud.Name), store.NodeProviderTokenEnvKey, after); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, err := rt.cloudPlugins.(*fcHost).prov.src(ctx, fakecloud.Name)
		if err != nil || string(got) != before {
			t.Fatalf("credential changed under the provisioner: same = %v, err = %v", string(got) == before, err)
		}
	}
}
