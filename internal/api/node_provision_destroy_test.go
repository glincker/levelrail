package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestHandleDestroyNodeProvision(t *testing.T) {
	secrets := newFakeNodeProviderSecrets()
	_ = secrets.SetValue(context.Background(), store.NodeProviderSecretsKey("hetzner"), store.NodeProviderTokenEnvKey, "tok")
	fake := &fakeNodeProvisioner{}
	rt, db := newTestRouterWithNodeProvisioning(t, secrets, fake)
	cookie := loginTestSession(t, rt, db)

	now := time.Now()
	if err := db.SaveNodeProvision(context.Background(), store.NodeProvision{
		ID: "npv_d1", Provider: "hetzner", Region: "fsn1", Size: "cx22", Name: "web-d1", Role: "general",
		Status: store.NodeProvisionStatusBooting, ProviderServerID: "srv-777", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	do := func(id string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/node-provisions/"+id, ""))
		return rec
	}

	if rec := do("npv_missing"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown id status = %d", rec.Code)
	}
	if len(fake.deletedIDs) != 0 {
		t.Fatalf("provider called for an unknown id: %v", fake.deletedIDs)
	}

	if rec := do("npv_d1"); rec.Code != http.StatusOK {
		t.Fatalf("destroy status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(fake.deletedIDs) != 1 || fake.deletedIDs[0] != "srv-777" {
		t.Fatalf("deletedIDs = %v, want only the stored server id", fake.deletedIDs)
	}
	got, _ := db.GetNodeProvision(context.Background(), "npv_d1")
	if got.Status != store.NodeProvisionStatusDestroyed {
		t.Fatalf("status = %q, want destroyed", got.Status)
	}

	if rec := do("npv_d1"); rec.Code != http.StatusOK {
		t.Fatalf("second destroy status = %d", rec.Code)
	}
	if len(fake.deletedIDs) != 1 {
		t.Fatalf("idempotent destroy called the provider again: %v", fake.deletedIDs)
	}

	fake.deleteErr = &provision.ProviderError{Status: http.StatusInternalServerError, Body: "boom tok"}
	_ = db.SaveNodeProvision(context.Background(), store.NodeProvision{
		ID: "npv_d2", Provider: "hetzner", Name: "web-d2", Role: "general",
		Status: store.NodeProvisionStatusBooting, ProviderServerID: "srv-888", CreatedAt: now, UpdatedAt: now,
	})
	rec := do("npv_d2")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("provider failure status = %d", rec.Code)
	}
	if body := rec.Body.String(); strings.Contains(body, "boom") {
		t.Fatalf("body leaks provider detail: %s", body)
	}
}

func TestHandleCreateNodeProvision_SpendGuard(t *testing.T) {
	secrets := newFakeNodeProviderSecrets()
	_ = secrets.SetValue(context.Background(), store.NodeProviderSecretsKey("hetzner"), store.NodeProviderTokenEnvKey, "tok")
	fake := &fakeNodeProvisioner{createServerID: "s1", sizes: []provision.Size{{ID: "cx22", PriceMonthly: "50.00", Currency: "USD"}}}
	rt, db := newTestRouterWithNodeProvisioning(t, secrets, fake)
	cookie := loginTestSession(t, rt, db)
	body := `{"provider":"hetzner","region":"fsn1","size":"cx22","name":"web-g1","control_plane_addr":"cp.example.com:9443"}`
	setCap := func(raw string) {
		if _, err := rt.runtimeSettings.Set(context.Background(), runtimesettings.KeyProvisionMaxMonthlyPrice, json.RawMessage(raw), "test"); err != nil {
			t.Fatal(err)
		}
	}
	post := func(b string) int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/provision", b))
		return rec.Code
	}

	setCap(`"10"`)
	if code := post(body); code != http.StatusConflict {
		t.Fatalf("over price cap status = %d, want 409", code)
	}
	setCap(`""`)
	if code := post(body); code != http.StatusCreated {
		t.Fatalf("first create status = %d, want 201", code)
	}
	if code := post(`{"provider":"hetzner","region":"fsn1","size":"cx22","name":"web-g2","control_plane_addr":"cp.example.com:9443"}`); code != http.StatusConflict {
		t.Fatalf("second create status = %d, want 409", code)
	}
	if fake.createCalls != 1 {
		t.Fatalf("createCalls = %d, want 1: refused creates must not reach the provider", fake.createCalls)
	}
}

// An unknown create outcome has no server id to delete, so destroy must not release its budget unasked.
func TestDestroyRefusesUnknownOutcomeWithoutServer(t *testing.T) {
	fake := &fakeNodeProvisioner{}
	rt, db, cookie := guardFixture(t, fake)
	saveProv(t, db, store.NodeProvision{
		ID: "npv_u1", Name: "web-u1", Status: store.NodeProvisionStatusFailed,
		FailureReason: "could not create the server" + store.NodeProvisionOutcomeUnknownNote,
	})

	for _, path := range []string{"/api/v1/node-provisions/npv_u1", "/api/v1/node-provisions/npv_u1?force=true"} {
		rec := provReq(rt, cookie, t, http.MethodDelete, path, "")
		body := rec.Body.String()
		if rec.Code != http.StatusConflict || !strings.Contains(body, "confirm-gone") || !strings.Contains(body, "--force-console-checked") {
			t.Fatalf("%s: status = %d, body = %s", path, rec.Code, body)
		}
	}
	got, _ := db.GetNodeProvision(context.Background(), "npv_u1")
	if got.Status != store.NodeProvisionStatusFailed || !spendHeld(got) {
		t.Fatalf("row = %+v, want it still failed and held", got)
	}
}

func TestFailedDestroyKeepsLeakSweepRetrying(t *testing.T) {
	fake := &fakeNodeProvisioner{deleteErr: &provision.ProviderError{Status: http.StatusInternalServerError}}
	rt, db, cookie := guardFixture(t, fake)
	const reason = "the provider reports this server errored"
	saveProv(t, db, store.NodeProvision{ID: "npv_l", Name: "web-l", Status: store.NodeProvisionStatusFailed, ProviderServerID: "srv-l", FailureReason: reason})

	if rec := provReq(rt, cookie, t, http.MethodDelete, "/api/v1/node-provisions/npv_l", ""); rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := getProv(t, db, "npv_l"); got.Status != store.NodeProvisionStatusFailed || got.FailureReason != reason || !spendHeld(got) {
		t.Fatalf("row = %+v, want the failed status and reason back", got)
	}
	fake.deleteErr = nil
	provReq(rt, cookie, t, http.MethodGet, "/api/v1/node-provisions", "")
	if got := getProv(t, db, "npv_l"); spendHeld(got) {
		t.Fatalf("row = %+v, want the sweep to delete the server", got)
	}
	audit, _ := db.ListAuditEntries(context.Background(), 20, nil, store.AuditEntryFilter{})
	for _, e := range audit {
		if e.Action == AuditActionNodeProvisionDestroy && e.ActorType == auditActorSystem && strings.Contains(e.Detail, "srv-l") {
			return
		}
	}
	t.Fatal("a sweep delete must be audited")
}

func TestDestroyChecksWorkloadsOfUnrecordedNode(t *testing.T) {
	fake := &fakeNodeProvisioner{}
	rt, db, cookie := guardFixture(t, fake)
	saveProv(t, db, store.NodeProvision{ID: "npv_n", Name: "n", Status: store.NodeProvisionStatusFailed, ProviderServerID: "srv-n", FailureReason: "timeout"})
	seenNode(t, db, "n")
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "svc", Image: "img:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceNode(ctx, "svc", "node-n"); err != nil {
		t.Fatal(err)
	}
	if rec := provReq(rt, cookie, t, http.MethodDelete, "/api/v1/node-provisions/npv_n", ""); rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(fake.deletedIDs) != 0 {
		t.Fatalf("deleted a server with workloads: %v", fake.deletedIDs)
	}
}

func TestLeakSweepSparesServersInUse(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		online, workload, claimed bool
		deletes                   int
	}{
		"live node":                       {online: true},
		"offline node with workloads":     {workload: true},
		"offline idle node":               {deletes: 1},
		"live node of a retried creation": {online: true, claimed: true, deletes: 1},
	} {
		t.Run(name, func(t *testing.T) {
			fake := &fakeNodeProvisioner{}
			rt, db, _ := guardFixture(t, fake)
			row := store.NodeProvision{ID: "npv_s", Name: "s", Status: store.NodeProvisionStatusFailed, ProviderServerID: "srv-s", FailureReason: "timeout"}
			saveProv(t, db, row)
			if tc.online {
				seenNode(t, db, "s")
			} else if err := db.SaveNode(ctx, store.Node{ID: "node-s", Name: "s", Status: store.NodeStatusOffline, CreatedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
			if tc.workload {
				if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "svc", Image: "img:1", Port: 3000}); err != nil {
					t.Fatal(err)
				}
				if err := db.UpdateServiceNode(ctx, "svc", "node-s"); err != nil {
					t.Fatal(err)
				}
			}
			if tc.claimed {
				saveProv(t, db, store.NodeProvision{ID: "npv_s2", Name: "s", Status: store.NodeProvisionStatusReady, ProviderServerID: "srv-s2", NodeID: "node-s"})
			}
			rt.retryLeakedDelete(ctx, getProv(t, db, "npv_s"))
			if len(fake.deletedIDs) != tc.deletes || spendHeld(getProv(t, db, "npv_s")) != (tc.deletes == 0) {
				t.Fatalf("deleted = %v, want %d deletes", fake.deletedIDs, tc.deletes)
			}
		})
	}
}

func TestListFinishesStuckDestroyUnlessNodeIsLive(t *testing.T) {
	for name, tc := range map[string]struct {
		online bool
		want   string
	}{
		"idle server is deleted": {want: store.NodeProvisionStatusDestroyed},
		"live node keeps it":     {online: true, want: store.NodeProvisionStatusDestroying},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(nodeProvisionCreateTimeoutEnv, "1ns")
			fake := &fakeNodeProvisioner{}
			rt, db, cookie := guardFixture(t, fake)
			saveProv(t, db, store.NodeProvision{ID: "npv_x", Name: "x", Status: store.NodeProvisionStatusDestroying, ProviderServerID: "srv-x", CreatedAt: time.Now().Add(-time.Hour)})
			if tc.online {
				seenNode(t, db, "x")
			}
			provReq(rt, cookie, t, http.MethodGet, "/api/v1/node-provisions", "")
			got := getProv(t, db, "npv_x")
			if got.Status != tc.want || (len(fake.deletedIDs) == 0) != tc.online {
				t.Fatalf("row = %+v, deleted = %v", got, fake.deletedIDs)
			}
			if tc.online && !strings.Contains(got.FailureReason, "force=true") {
				t.Fatalf("reason = %q, want it to say how to retry", got.FailureReason)
			}
		})
	}
}

func TestDestroyShowsPluginPrecondition(t *testing.T) {
	const left = "disk d-1 is still attached"
	fake := &fakeNodeProvisioner{deleteErr: &plugin.CloudCallError{Op: "delete", Plugin: "x", Code: codes.FailedPrecondition, Message: left}}
	rt, db, cookie := guardFixture(t, fake)
	saveProv(t, db, store.NodeProvision{ID: "npv_p", Name: "web-p", Status: store.NodeProvisionStatusReady, ProviderServerID: "srv-p"})

	rec := provReq(rt, cookie, t, http.MethodDelete, "/api/v1/node-provisions/npv_p", "")
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), left) {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := getProv(t, db, "npv_p"); got.Status != store.NodeProvisionStatusReady || got.FailureReason != serverKeptMarker+left {
		t.Fatalf("row = %+v, want it ready with the leftover reason", got)
	}
}

func TestProvisionedNodeHasWorkloadsCountsCopiesAndModels(t *testing.T) {
	ctx := context.Background()
	h := newElasticHarness(t, nil)
	for _, id := range []string{"primary", "copy", "gpu", "idle"} {
		if err := h.db.SaveNode(ctx, store.Node{ID: id, Name: id, CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg", Engine: "postgres", Version: "16", NodeID: "primary"}); err != nil {
		t.Fatal(err)
	}
	if err := h.db.AddDatabaseCopy(ctx, "pg", "zone-a", "copy", "zone-b"); err != nil {
		t.Fatal(err)
	}
	if err := h.db.SaveModel(ctx, store.Model{Name: "llm", Engine: "ollama", ModelRef: "llama3", NodeID: "gpu"}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"copy": true, "gpu": true, "idle": false} {
		busy, err := h.rt.provisionedNodeHasWorkloads(ctx, id)
		if err != nil || busy != want {
			t.Errorf("node %s busy = %v, %v, want %v", id, busy, err, want)
		}
	}
}
