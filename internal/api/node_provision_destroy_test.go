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

func TestDestroyNeedsTheProvidersConfirmation(t *testing.T) {
	ctx := context.Background()
	const path = "/api/v1/node-provisions/npv_c"
	notFound := &provision.ProviderError{Status: http.StatusNotFound}
	rotated := func(_ *testing.T, rt *Router, _ *store.DB) {
		rt.nodeProviderSecrets.(*datedSecrets).updatedAt = time.Now()
	}
	online := func(t *testing.T, _ *Router, db *store.DB) {
		t.Helper()
		seenNode(t, db, "c")
	}
	const ready, destroying, destroyed = store.NodeProvisionStatusReady, store.NodeProvisionStatusDestroying, store.NodeProvisionStatusDestroyed
	tests := []struct {
		name    string
		fake    *fakeNodeProvisioner
		status  string
		age     time.Duration
		setup   func(*testing.T, *Router, *store.DB)
		query   string
		code    int
		want    string
		body    string
		deletes int
	}{
		{name: "same address", fake: &fakeNodeProvisioner{getIPAddr: "203.0.113.7"}, code: 200, want: destroyed, deletes: 1},
		{name: "provider error", fake: &fakeNodeProvisioner{getErr: &provision.ProviderError{Status: 500, Body: "secret detail"}}, query: "?force=true", code: 502, want: ready, body: "did not confirm server srv-c"},
		{name: "timeout", fake: &fakeNodeProvisioner{getErr: context.DeadlineExceeded}, code: 502, want: ready, body: "did not confirm server srv-c"},
		{name: "another address", fake: &fakeNodeProvisioner{getIPAddr: "198.51.100.9"}, query: "?force=true", code: 424, want: ready, body: "may be another server"},
		{name: "no address", fake: &fakeNodeProvisioner{}, code: 424, want: ready, body: "may be another server"},
		{name: "not found", fake: &fakeNodeProvisioner{getErr: notFound}, code: 200, want: destroyed},
		{name: "not found by a plugin", fake: &fakeNodeProvisioner{getErr: provision.ErrInstanceNotFound}, code: 200, want: destroyed},
		{name: "not found with a changed credential", fake: &fakeNodeProvisioner{getErr: notFound}, setup: rotated, code: 424, want: ready, body: "console of the original account"},
		{name: "not found with a changed credential, checked by hand", fake: &fakeNodeProvisioner{getErr: notFound}, setup: rotated, query: "?force=true", code: 200, want: destroyed},
		{name: "not found while the node reports in", fake: &fakeNodeProvisioner{getErr: notFound}, setup: online, query: "?force=true", code: 424, want: ready, body: "is online"},
		{name: "not found right after the create", fake: &fakeNodeProvisioner{getErr: notFound}, age: time.Second, code: 424, want: ready, body: "may still finish"},
		{name: "slow delete", fake: &fakeNodeProvisioner{getIPAddr: "203.0.113.7", slowDelete: true}, code: 202, want: destroying, body: "still lists the server", deletes: 1},
		{name: "slow plugin delete", fake: &fakeNodeProvisioner{getIPAddr: "203.0.113.7", deleteErr: plugin.ErrDeleteNotConfirmed}, code: 202, want: destroying, deletes: 1},
		{name: "asked again while the address is released", fake: &fakeNodeProvisioner{}, status: destroying, code: 202, want: destroying},
		{name: "asked again once it is gone", fake: &fakeNodeProvisioner{getErr: notFound}, status: destroying, setup: online, code: 200, want: destroyed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(nodeProvisionDestroyWaitEnv, "1ms")
			t.Setenv(nodeProvisionDestroyPollEnv, "1ms")
			rt, db, cookie := tagFixture(t, tc.fake)
			row := store.NodeProvision{ID: "npv_c", Name: "c", Status: ready, ProviderServerID: "srv-c", IPAddress: "203.0.113.7", CreatedAt: time.Now().Add(-time.Hour)}
			if tc.status != "" {
				row.Status = tc.status
			}
			if tc.age != 0 {
				row.CreatedAt = time.Now().Add(-tc.age)
			}
			saveProv(t, db, row)
			if tc.setup != nil {
				tc.setup(t, rt, db)
			}
			rec := provReq(rt, cookie, t, http.MethodDelete, path+tc.query, "")
			if rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.body) || strings.Contains(rec.Body.String(), "secret detail") {
				t.Fatalf("destroy = %d %s, want %d with %q", rec.Code, rec.Body.String(), tc.code, tc.body)
			}
			got, err := db.GetNodeProvision(ctx, "npv_c")
			if err != nil || got.Status != tc.want || spendHeld(got) != (tc.want != destroyed) {
				t.Fatalf("row = %+v, %v, want %s", got, err, tc.want)
			}
			if len(tc.fake.deletedIDs) != tc.deletes {
				t.Fatalf("deleted %v, want %d deletes", tc.fake.deletedIDs, tc.deletes)
			}
		})
	}
}

// slowDestroy leaves a row destroying after an accepted delete that the provider has not finished.
func slowDestroy(t *testing.T, query string, setup func(*Router, *store.DB)) (*Router, *store.DB, *http.Cookie, *fakeNodeProvisioner) {
	t.Helper()
	t.Setenv(nodeProvisionDestroyWaitEnv, "1ms")
	t.Setenv(nodeProvisionDestroyPollEnv, "1ms")
	fake := &fakeNodeProvisioner{getIPAddr: "203.0.113.7", slowDelete: true}
	rt, db, cookie := tagFixture(t, fake)
	saveProv(t, db, store.NodeProvision{ID: "npv_w", Name: "w", NodeID: "node-w", Status: store.NodeProvisionStatusReady, ProviderServerID: "srv-w", IPAddress: "203.0.113.7", CreatedAt: time.Now().Add(-time.Hour)})
	if err := db.SaveNode(context.Background(), store.Node{ID: "node-w", Name: "w", Status: store.NodeStatusOffline, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	setup(rt, db)
	if rec := provReq(rt, cookie, t, http.MethodDelete, "/api/v1/node-provisions/npv_w"+query, ""); rec.Code != http.StatusAccepted {
		t.Fatalf("first destroy = %d %s, want 202", rec.Code, rec.Body.String())
	}
	return rt, db, cookie, fake
}

// finishDestroy ends a slow destroy by a plain repeat or by the sweep on list.
var finishDestroy = map[string]func(*testing.T, *Router, *http.Cookie){
	"plain repeat": func(t *testing.T, rt *Router, cookie *http.Cookie) {
		t.Helper()
		provReq(rt, cookie, t, http.MethodDelete, "/api/v1/node-provisions/npv_w", "")
	},
	"sweep": func(t *testing.T, rt *Router, cookie *http.Cookie) {
		t.Helper()
		t.Setenv(nodeProvisionCreateTimeoutEnv, "1ns")
		provReq(rt, cookie, t, http.MethodGet, "/api/v1/node-provisions", "")
	},
}

func TestForcedSlowDestroyFinishesWithoutForce(t *testing.T) {
	ctx := context.Background()
	for name, finish := range finishDestroy {
		t.Run(name, func(t *testing.T) {
			rt, db, cookie, fake := slowDestroy(t, "?force=true", func(_ *Router, db *store.DB) {
				if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "svc", Image: "img:1", Port: 3000}); err != nil {
					t.Fatal(err)
				}
				if err := db.UpdateServiceNode(ctx, "svc", "node-w"); err != nil {
					t.Fatal(err)
				}
			})
			// While the server is still there, its workloads keep protecting it from a delete without force.
			rec := provReq(rt, cookie, t, http.MethodDelete, "/api/v1/node-provisions/npv_w", "")
			if rec.Code != http.StatusConflict || len(fake.deletedIDs) != 1 {
				t.Fatalf("repeat on a listed server = %d %s, deleted %v", rec.Code, rec.Body.String(), fake.deletedIDs)
			}
			fake.slowDelete = false
			finish(t, rt, cookie)
			if got := getProv(t, db, "npv_w"); got.Status != store.NodeProvisionStatusDestroyed || len(fake.deletedIDs) != 1 {
				t.Fatalf("row = %+v, deleted %v, want it destroyed by the first delete", got, fake.deletedIDs)
			}
		})
	}
}

func TestAcceptedDeleteOutlivesAnEarlierCredentialChange(t *testing.T) {
	for name, finish := range finishDestroy {
		for _, tc := range []struct {
			name         string
			rotatedAgain bool
			want         string
		}{
			{name: "changed before the delete", want: store.NodeProvisionStatusDestroyed},
			{name: "changed after the delete too", rotatedAgain: true, want: store.NodeProvisionStatusDestroying},
		} {
			t.Run(name+", "+tc.name, func(t *testing.T) {
				rt, db, cookie, fake := slowDestroy(t, "", func(rt *Router, _ *store.DB) {
					rt.nodeProviderSecrets.(*datedSecrets).updatedAt = time.Now().Add(-time.Minute)
				})
				if tc.rotatedAgain {
					rt.nodeProviderSecrets.(*datedSecrets).updatedAt = time.Now()
				}
				fake.slowDelete = false
				finish(t, rt, cookie)
				if got := getProv(t, db, "npv_w"); got.Status != tc.want {
					t.Fatalf("row = %+v, want %s", got, tc.want)
				}
			})
		}
	}
}

func TestDestroyWithoutARecordedAddress(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, provider, agentIP, reported string
		unlinked                          bool
		code, deletes                     int
	}{
		{name: "reused gcp name", provider: "gcp", agentIP: "203.0.113.7", reported: "198.51.100.9", code: http.StatusFailedDependency},
		{name: "gcp agent never connected", provider: "gcp", reported: "203.0.113.7", code: http.StatusFailedDependency},
		{name: "gcp node not linked", provider: "gcp", agentIP: "203.0.113.7", reported: "203.0.113.7", unlinked: true, code: http.StatusFailedDependency},
		{name: "gcp reports no address", provider: "gcp", agentIP: "203.0.113.7", code: http.StatusFailedDependency},
		{name: "azure agent never connected", provider: "azure", reported: "203.0.113.7", code: http.StatusFailedDependency},
		{name: "gcp agent on the reported address", provider: "gcp", agentIP: "203.0.113.7", reported: "203.0.113.7", code: http.StatusOK, deletes: 1},
		{name: "unique id", provider: "hetzner", reported: "203.0.113.7", code: http.StatusOK, deletes: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeNodeProvisioner{getIPAddr: tc.reported}
			rt, db, cookie := guardFixture(t, fake)
			if err := rt.nodeProviderSecrets.SetValue(ctx, store.NodeProviderSecretsKey(tc.provider), store.NodeProviderTokenEnvKey, "tok"); err != nil {
				t.Fatal(err)
			}
			row := store.NodeProvision{ID: "npv_a", Provider: tc.provider, Name: "a", NodeID: "node-a", Status: store.NodeProvisionStatusReady, ProviderServerID: "zone-1/a", CreatedAt: time.Now().Add(-time.Hour)}
			if tc.unlinked {
				row.NodeID = ""
			}
			saveProv(t, db, row)
			seenNode(t, db, "a")
			if tc.agentIP != "" {
				ev := store.NodeSecurityEvent{NodeID: "node-a", Kind: store.SecurityKindConnect, Outcome: store.SecurityOutcomeAccepted, SourceIP: tc.agentIP}
				if err := db.AddNodeSecurityEvent(ctx, ev, store.SecurityEventPolicy{PerNodeCap: 100}, time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			rec := provReq(rt, cookie, t, http.MethodDelete, "/api/v1/node-provisions/npv_a?force=true", "")
			if rec.Code != tc.code || len(fake.deletedIDs) != tc.deletes {
				t.Fatalf("destroy = %d %s, deleted %v, want %d and %d deletes", rec.Code, rec.Body.String(), fake.deletedIDs, tc.code, tc.deletes)
			}
			if tc.deletes == 0 && getProv(t, db, "npv_a").Status != row.Status {
				t.Fatal("a refused destroy must keep the status")
			}
		})
	}
}

func TestDestroyClosesTheNodeForNewApps(t *testing.T) {
	ctx := context.Background()
	open := func(t *testing.T, db *store.DB) bool {
		t.Helper()
		n, err := db.GetNode(ctx, "node-w")
		if err != nil {
			t.Fatal(err)
		}
		return n.Schedulable
	}
	t.Run("while the server is being removed", func(t *testing.T) {
		_, db, _, _ := slowDestroy(t, "", func(*Router, *store.DB) {})
		if open(t, db) {
			t.Fatal("a node whose server is being removed still takes new apps")
		}
	})
	t.Run("not when refused before the delete", func(t *testing.T) {
		fake := &fakeNodeProvisioner{getIPAddr: "203.0.113.7"}
		rt, db, _ := tagFixture(t, fake)
		row := store.NodeProvision{ID: "npv_w", Name: "w", NodeID: "node-w", Status: store.NodeProvisionStatusReady, ProviderServerID: "srv-w", IPAddress: "203.0.113.7"}
		saveProv(t, db, row)
		seenNode(t, db, "w")
		// Another request settled the row after this one read it.
		if err := db.UpdateNodeProvisionStatus(ctx, "npv_w", store.NodeProvisionStatusDestroyed, "", row.IPAddress, row.NodeID, "", time.Now()); err != nil {
			t.Fatal(err)
		}
		_, fail := rt.destroyProvisionWith(ctx, row, false, &confirmedServer{provisioner: fake, askedAt: time.Now()})
		if fail == nil || fail.Status != http.StatusConflict || len(fake.deletedIDs) != 0 || !open(t, db) {
			t.Fatalf("fail = %v, deleted %v, open = %v", fail, fake.deletedIDs, open(t, db))
		}
	})
	t.Run("says so when the provider fails", func(t *testing.T) {
		fake := &fakeNodeProvisioner{getIPAddr: "203.0.113.7", deleteErr: &provision.ProviderError{Status: http.StatusInternalServerError}}
		rt, db, cookie := tagFixture(t, fake)
		saveProv(t, db, store.NodeProvision{ID: "npv_w", Name: "w", NodeID: "node-w", Status: store.NodeProvisionStatusReady, ProviderServerID: "srv-w", IPAddress: "203.0.113.7"})
		seenNode(t, db, "w")
		rec := provReq(rt, cookie, t, http.MethodDelete, "/api/v1/node-provisions/npv_w", "")
		if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "nodes uncordon node-w") || open(t, db) {
			t.Fatalf("destroy = %d %s, open = %v", rec.Code, rec.Body.String(), open(t, db))
		}
	})
}

func TestStuckDestroySweepKeepsAServerItCannotIdentify(t *testing.T) {
	t.Setenv(nodeProvisionCreateTimeoutEnv, "1ns")
	fake := &fakeNodeProvisioner{getIPAddr: "198.51.100.9"}
	rt, db, cookie := guardFixture(t, fake)
	saveProv(t, db, store.NodeProvision{ID: "npv_o", Name: "o", Status: store.NodeProvisionStatusDestroying, ProviderServerID: "srv-o", IPAddress: "203.0.113.7", CreatedAt: time.Now().Add(-time.Hour)})
	provReq(rt, cookie, t, http.MethodGet, "/api/v1/node-provisions", "")
	got := getProv(t, db, "npv_o")
	if got.Status != store.NodeProvisionStatusDestroying || !strings.Contains(got.FailureReason, "may be another server") || len(fake.deletedIDs) != 0 {
		t.Fatalf("row = %+v, deleted = %v", got, fake.deletedIDs)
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
