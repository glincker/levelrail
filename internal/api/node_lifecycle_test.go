package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/nodemaint"
	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/store"
)

const lifecycleTestIP = "203.0.113.7"

// openServerRow is a server that never enrolled and is past every timeout.
func openServerRow(status string) store.NodeProvision {
	return store.NodeProvision{ID: "npv_z", Name: "z", Status: status, ProviderServerID: "srv-z", IPAddress: lifecycleTestIP, CreatedAt: time.Now().Add(-48 * time.Hour)}
}

func sweepProvisions(t *testing.T, rt *Router, db *store.DB) store.NodeProvision {
	t.Helper()
	rows, err := db.ListNodeProvisions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rt.reconcileStaleNodeProvisions(context.Background(), rows)
	return getProv(t, db, "npv_z")
}

// automaticDeletes are the three ways a server is deleted without anyone asking for it.
var automaticDeletes = map[string]struct {
	row  store.NodeProvision
	stat provision.ServerStatus
}{
	"enroll timeout": {row: openServerRow(store.NodeProvisionStatusBooting), stat: provision.ServerStatusRunning},
	"errored server": {row: func() store.NodeProvision {
		p := openServerRow(store.NodeProvisionStatusBooting)
		p.CreatedAt = time.Now()
		return p
	}(), stat: provision.ServerStatusError},
	"leaked server": {row: openServerRow(store.NodeProvisionStatusFailed), stat: provision.ServerStatusRunning},
}

func TestAutomaticDeletesWaitForTheProvider(t *testing.T) {
	ctx := context.Background()
	for name, tc := range automaticDeletes {
		t.Run(name, func(t *testing.T) {
			fake := &fakeNodeProvisioner{getStatus: tc.stat, getIPAddr: lifecycleTestIP, slowDelete: true}
			rt, db, _ := tagFixture(t, fake)
			saveProv(t, db, tc.row)
			if tc.row.Status == store.NodeProvisionStatusFailed {
				rt.retryLeakedDelete(ctx, getProv(t, db, "npv_z"))
			} else {
				rt.refreshNodeProvision(ctx, getProv(t, db, "npv_z"))
			}
			got := getProv(t, db, "npv_z")
			l := provisionLifecycle(got)
			if got.Status != store.NodeProvisionStatusFailed || !spendHeld(got) || got.DeleteAcceptedAt.IsZero() || got.ProviderServerID != "srv-z" || len(fake.deletedIDs) != 1 {
				t.Fatalf("row = %+v, deleted %v, want one accepted delete that still counts", got, fake.deletedIDs)
			}
			if l.State != lifecycleDeleting || l.Since == nil || l.ProviderAnswer == "" {
				t.Fatalf("lifecycle = %+v, want deleting with the provider's answer", l)
			}

			// A tried delete is spaced out, so the next sweep leaves it alone.
			calls := fake.getCalls
			if sweepProvisions(t, rt, db); fake.getCalls != calls {
				t.Fatal("the provider was asked again before the retry interval")
			}

			// The control plane restarts, and meanwhile the server goes away.
			t.Setenv(nodeProvisionCreateTimeoutEnv, "1ns")
			restarted := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithNodeProviderSecrets(rt.nodeProviderSecrets),
				WithNodeProvisionerFactory(func(string, string) (NodeProvisioner, error) { return fake, nil }))
			fake.slowDelete = false
			if got = sweepProvisions(t, restarted, db); spendHeld(got) || len(fake.deletedIDs) != 1 {
				t.Fatalf("row = %+v, deleted %v, want it confirmed by the first delete", got, fake.deletedIDs)
			}
			if l := provisionLifecycle(got); l.State != lifecycleFailed {
				t.Fatalf("lifecycle = %+v, want the plain failure once the server is gone", l)
			}
		})
	}
}

func TestAutomaticDeletesNeverReadAnErrorAsGone(t *testing.T) {
	status := func(code int) error { return &provision.ProviderError{Status: code, Body: "private detail"} }
	for name, tc := range map[string]struct {
		fake    *fakeNodeProvisioner
		deletes bool
	}{
		"lookup fails":        {fake: &fakeNodeProvisioner{getErr: status(http.StatusInternalServerError)}},
		"lookup unauthorized": {fake: &fakeNodeProvisioner{getErr: status(http.StatusUnauthorized)}},
		"lookup forbidden":    {fake: &fakeNodeProvisioner{getErr: status(http.StatusForbidden)}},
		"delete unauthorized": {fake: &fakeNodeProvisioner{getIPAddr: lifecycleTestIP, deleteErr: status(http.StatusUnauthorized)}, deletes: true},
		"delete fails":        {fake: &fakeNodeProvisioner{getIPAddr: lifecycleTestIP, deleteErr: status(http.StatusInternalServerError)}, deletes: true},
		// The id answers with another address, so it is not the server that was created here.
		"another server": {fake: &fakeNodeProvisioner{getIPAddr: "198.51.100.9"}},
	} {
		for _, from := range []string{store.NodeProvisionStatusBooting, store.NodeProvisionStatusFailed} {
			t.Run(name+", "+from, func(t *testing.T) {
				tc.fake.deletedIDs = nil
				rt, db, _ := tagFixture(t, tc.fake)
				saveProv(t, db, openServerRow(from))
				got := sweepProvisions(t, rt, db)
				if got.Status != from || !spendHeld(got) || got.ProviderServerID != "srv-z" || !got.DeleteAcceptedAt.IsZero() || (len(tc.fake.deletedIDs) > 0) != tc.deletes {
					t.Fatalf("row = %+v, deleted %v, want the server kept", got, tc.fake.deletedIDs)
				}
				l := provisionLifecycle(got)
				if l.State != lifecycleDeleteFailed || l.Reason == "" || l.NextStep != "nodes provisions destroy npv_z" || strings.Contains(l.Reason, "private detail") {
					t.Fatalf("lifecycle = %+v, want delete_failed with a reason and a next step", l)
				}
			})
		}
	}
}

// A gcp id is a name another server can take, so without an address only the provision tag proves whose server it is.
func TestNamedServerWithoutAddressIsDeletedOnlyByItsTag(t *testing.T) {
	const booting, failed = store.NodeProvisionStatusBooting, store.NodeProvisionStatusFailed
	for name, tc := range map[string]struct {
		status  string
		refs    []plugin.ServerRef
		tagErr  error
		noTags  bool
		deletes int
	}{
		"tag names the server":        {status: booting, refs: []plugin.ServerRef{{ID: "srv-z"}}, deletes: 1},
		"tag names another server":    {status: booting, refs: []plugin.ServerRef{{ID: "srv-other"}}},
		"server made again, no tag":   {status: booting},
		"tag search fails":            {status: booting, tagErr: errors.New("boom")},
		"driver cannot search by tag": {status: booting, noTags: true},
		"closed row, name not in use": {status: failed, refs: []plugin.ServerRef{{ID: "srv-z"}}},
	} {
		t.Run(name, func(t *testing.T) {
			tagged := &tagFake{fakeNodeProvisioner: fakeNodeProvisioner{getIPAddr: lifecycleTestIP}, refs: tc.refs, tagErr: tc.tagErr}
			var fake NodeProvisioner = tagged
			if tc.noTags {
				fake = &tagged.fakeNodeProvisioner
			}
			rt, db, _ := tagFixture(t, fake)
			if err := rt.nodeProviderSecrets.SetValue(context.Background(), store.NodeProviderSecretsKey("gcp"), store.NodeProviderTokenEnvKey, "tok"); err != nil {
				t.Fatal(err)
			}
			row := openServerRow(tc.status)
			row.Provider, row.IPAddress = "gcp", ""
			// Newer than the stored credential, which then counts as unchanged.
			row.CreatedAt = time.Now().Add(-2 * time.Hour)
			saveProv(t, db, row)
			got := sweepProvisions(t, rt, db)
			if len(tagged.deletedIDs) != tc.deletes || spendHeld(got) != (tc.deletes == 0) {
				t.Fatalf("row = %+v, deleted %v, want %d", got, tagged.deletedIDs, tc.deletes)
			}
			if l := provisionLifecycle(got); tc.deletes == 0 && (l.State != lifecycleDeleteFailed || !strings.Contains(l.Reason, "provider console")) {
				t.Fatalf("lifecycle = %+v, want delete_failed that names the provider console", l)
			}
		})
	}
}

// panickyProvisioner panics for every server except srv-z.
type panickyProvisioner struct{ *fakeNodeProvisioner }

func (f panickyProvisioner) GetServer(ctx context.Context, id string) (provision.ServerStatus, string, error) {
	if id != "srv-z" {
		panic("driver bug")
	}
	return f.fakeNodeProvisioner.GetServer(ctx, id)
}

type panickyProvisions struct{ NodeProvisionStore }

func (panickyProvisions) ListNodeProvisions(context.Context) ([]store.NodeProvision, error) {
	panic("store bug")
}

func TestServerDeleteFollowUpSurvivesPanics(t *testing.T) {
	ctx := context.Background()
	fake := &fakeNodeProvisioner{getIPAddr: lifecycleTestIP}
	rt, db, _ := tagFixture(t, panickyProvisioner{fake})
	saveProv(t, db, openServerRow(store.NodeProvisionStatusFailed))
	// More bad rows than one batch on either side of the good one.
	for i := range 2 * (reconcileBatch + 1) {
		bad := openServerRow(store.NodeProvisionStatusFailed)
		bad.ID, bad.Name, bad.ProviderServerID = fmt.Sprintf("npv_bad%d", i), fmt.Sprintf("bad%d", i), fmt.Sprintf("srv-bad%d", i)
		bad.CreatedAt = bad.CreatedAt.Add(time.Duration(i-reconcileBatch) * time.Hour)
		saveProv(t, db, bad)
	}
	rt.followUpServerDeletes(ctx)
	if got := getProv(t, db, "npv_z"); spendHeld(got) || len(fake.deletedIDs) != 1 {
		t.Fatalf("row = %+v, deleted %v, want the good row finished", got, fake.deletedIDs)
	}
	if got := getProv(t, db, "npv_bad0"); !spendHeld(got) {
		t.Fatalf("row = %+v, want the server of a panicking row kept", got)
	}
	rt.nodeProvisions = panickyProvisions{rt.nodeProvisions}
	rt.followUpServerDeletes(ctx)
}

// The agent still reports in while the provider removes the server. That is a delete on its way, not a failed one.
func TestAcceptedDeleteOfALiveNodeIsStillRemoving(t *testing.T) {
	for _, status := range []string{store.NodeProvisionStatusFailed, store.NodeProvisionStatusDestroying} {
		t.Run(status, func(t *testing.T) {
			t.Setenv(nodeProvisionCreateTimeoutEnv, "1ns")
			fake := &fakeNodeProvisioner{getIPAddr: lifecycleTestIP}
			rt, db, _ := tagFixture(t, fake)
			row := openServerRow(status)
			row.DeleteAcceptedAt = time.Now().Add(-time.Hour)
			saveProv(t, db, row)
			seenNode(t, db, "z")
			got := sweepProvisions(t, rt, db)
			if l := provisionLifecycle(got); got.Status != status || !spendHeld(got) || len(fake.deletedIDs) != 0 || l.State != lifecycleDeleting || l.ProviderAnswer != serverKeptRemoving {
				t.Fatalf("row = %+v, lifecycle %+v, deleted %v, want deleting", got, l, fake.deletedIDs)
			}
			fake.gone = map[string]bool{"srv-z": true}
			if got = sweepProvisions(t, rt, db); spendHeld(got) || len(fake.deletedIDs) != 0 {
				t.Fatalf("row = %+v, deleted %v, want it finished by the provider's answer", got, fake.deletedIDs)
			}
		})
	}
}

func TestElasticSweepOfAnAcceptedDeleteIsStillRemoving(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	h := newElasticHarness(t, nil)
	h.rt.elasticDemand = fakeElasticDemand{}
	ghost := store.NodeProvision{ID: "ghost", Provider: "hetzner", Region: "fsn1", Size: "cx22", Name: "ghost-1", Role: "build", Elastic: true,
		Arch: "linux/amd64", Status: store.NodeProvisionStatusDestroying, ProviderServerID: "srv-ghost", NodeID: "gone", AccountID: "acct-build", CreatedAt: now, UpdatedAt: now}
	for _, err := range []error{
		h.db.SaveElasticNodeProvision(ctx, ghost),
		h.db.SetNodeProvisionDeleteAccepted(ctx, "ghost", now),
		h.db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx"}),
		h.db.UpdateServiceReplicaNodes(ctx, "web", []string{"gone"}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	h.w.tick(ctx, now.Add(2*time.Hour))
	h.w.tick(ctx, now.Add(3*time.Hour))
	if got := getProv(t, h.db, "ghost"); keptNote(got.FailureReason) != serverKeptRemoving || provisionLifecycle(got).State != lifecycleDeleting || len(h.fake.deletedIDs) != 0 {
		t.Fatalf("row = %+v, deleted %v, want deleting", got, h.fake.deletedIDs)
	}
}

type quietAlerts struct{}

func (quietAlerts) Mute(context.Context, string, string, time.Time, time.Time) error { return nil }
func (quietAlerts) Unmute(context.Context, string) error                             { return nil }

func TestMaintenanceWindowKeepsADyingServerClosed(t *testing.T) {
	ctx := context.Background()
	for status, opens := range map[string]bool{store.NodeProvisionStatusReady: true, store.NodeProvisionStatusDestroying: false} {
		t.Run(status, func(t *testing.T) {
			rt, db, _ := newMultiNodeRouter(t)
			seedMNNode(t, db, "n1", nil)
			start := time.Now().UTC()
			now := start.Add(time.Minute)
			m := &nodemaint.Manager{Store: db, Nodes: db, Alerts: quietAlerts{}, Now: func() time.Time { return now }}
			rt.SetNodeMaintenance(m)
			if _, err := db.InsertNodeMaintenance(ctx, store.NodeMaintenance{ID: "w1", NodeID: "n1", StartsAt: start, EndsAt: start.Add(time.Hour), State: store.NodeMaintenancePending}); err != nil {
				t.Fatal(err)
			}
			if err := m.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			saveProv(t, db, store.NodeProvision{ID: "npv_n", Name: "n1", NodeID: "n1", Status: status, ProviderServerID: "srv-n"})
			now = start.Add(2 * time.Hour)
			if err := m.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			n, err := db.GetNode(ctx, "n1")
			left, lerr := db.ListNodeMaintenance(ctx, "n1")
			if err != nil || lerr != nil || n.Schedulable != opens || len(left) != 0 {
				t.Fatalf("schedulable = %v, windows left %d (%v, %v), want %v and the window over", n.Schedulable, len(left), err, lerr, opens)
			}
		})
	}
}

func TestOrphanOfAFailedCreateWaitsForTheProvider(t *testing.T) {
	t.Setenv(nodeProvisionDestroyWaitEnv, "1ms")
	t.Setenv(nodeProvisionDestroyPollEnv, "1ms")
	fake := &fakeNodeProvisioner{createServerID: "srv-half", createErr: &provision.ProviderError{Status: http.StatusInternalServerError}, slowDelete: true}
	rt, db, cookie := tagFixture(t, fake)
	provReq(rt, cookie, t, http.MethodPost, "/api/v1/nodes/provision", createBody("web-half"))
	rows, err := db.ListNodeProvisions(context.Background())
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	if p := rows[0]; !spendHeld(p) || p.ProviderServerID != "srv-half" || provisionLifecycle(p).State != lifecycleDeleting || len(fake.deletedIDs) != 1 {
		t.Fatalf("row = %+v, deleted %v, want an accepted delete that still counts", p, fake.deletedIDs)
	}
}

func TestElasticScaleInWaitsForTheProvider(t *testing.T) {
	ctx := context.Background()
	t.Setenv(nodeProvisionDestroyWaitEnv, "1ms")
	t.Setenv(nodeProvisionDestroyPollEnv, "1ms")
	h := newElasticHarness(t, nil)
	row := h.readyRunner(time.Now())
	h.rt.elasticDemand = fakeElasticDemand{}
	h.fake.slowDelete = true
	h.w.tick(ctx, time.Now().Add(2*time.Hour))
	got := getProv(t, h.db, row.ID)
	if got.Status != store.NodeProvisionStatusDestroying || !spendHeld(got) || got.DeleteAcceptedAt.IsZero() || h.kinds()[elasticEvDestroy] != 0 {
		t.Fatalf("row = %+v, events %v, want the runner kept until it is gone", got, h.kinds())
	}
	// A new worker finishes it, as after a restart.
	h.rt.nodeProviderSecrets = &datedSecrets{fakeNodeProviderSecrets: h.rt.nodeProviderSecrets.(*fakeNodeProviderSecrets), updatedAt: time.Now().Add(-24 * time.Hour)}
	h.fake.slowDelete = false
	h.w = &elasticWorker{rt: h.rt, announced: map[string]bool{}}
	h.w.tick(ctx, time.Now().Add(3*time.Hour))
	if got = getProv(t, h.db, row.ID); got.Status != store.NodeProvisionStatusDestroyed || h.kinds()[elasticEvDestroy] != 1 {
		t.Fatalf("row = %+v, events %v, want it destroyed once", got, h.kinds())
	}
}

func TestUncordonPutsADrainedNodeBackUnlessItsServerIsDeleted(t *testing.T) {
	ctx := context.Background()
	accepted := time.Now()
	for name, tc := range map[string]struct {
		row  store.NodeProvision
		code int
	}{
		"ready server":                  {row: store.NodeProvision{Status: store.NodeProvisionStatusReady, NodeID: "n1"}, code: http.StatusOK},
		"delete failed, server is kept": {row: store.NodeProvision{Status: store.NodeProvisionStatusReady, NodeID: "n1", FailureReason: serverKeptMarker + "x"}, code: http.StatusOK},
		"being destroyed":               {row: store.NodeProvision{Status: store.NodeProvisionStatusDestroying, NodeID: "n1"}, code: http.StatusConflict},
		"accepted after a timeout": {row: store.NodeProvision{Status: store.NodeProvisionStatusFailed, DeleteAcceptedAt: accepted, CreatedAt: accepted.Add(-time.Hour),
			FailureReason: withKeptNote("timed out", serverKeptRemoving)}, code: http.StatusConflict},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, cookie := newMultiNodeRouter(t)
			seedMNNode(t, db, "n1", nil)
			tc.row.ID, tc.row.Name, tc.row.ProviderServerID = "npv_n", "n1", "srv-n"
			saveProv(t, db, tc.row)
			if err := db.SetNodeSchedulable(ctx, "n1", false); err != nil {
				t.Fatal(err)
			}
			rec := mnDo(t, rt, cookie, http.MethodPost, "/api/v1/nodes/n1/uncordon", "")
			n, err := db.GetNode(ctx, "n1")
			if err != nil || rec.Code != tc.code || n.Schedulable != (tc.code == http.StatusOK) {
				t.Fatalf("uncordon = %d %s, schedulable %v, want %d", rec.Code, rec.Body.String(), n.Schedulable, tc.code)
			}
			if tc.code != http.StatusOK {
				if !strings.Contains(rec.Body.String(), "being deleted") {
					t.Fatalf("body = %s, want the reason", rec.Body.String())
				}
				return
			}
			if got := lifecycleOf(t, rec.Body.Bytes()); got.State != lifecycleReady {
				t.Fatalf("lifecycle = %+v, want ready", got)
			}
		})
	}
}

func lifecycleOf(t *testing.T, body []byte) serverLifecycle {
	t.Helper()
	var out struct {
		Lifecycle serverLifecycle `json:"lifecycle"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	return out.Lifecycle
}

func TestNodeLifecycleFollowsTheDrain(t *testing.T) {
	ctx := context.Background()
	rt, db, cookie := newMultiNodeRouter(t)
	seedNode(t, db, "n1", "n1")
	want := func(state string) {
		t.Helper()
		if got := lifecycleOf(t, mnDo(t, rt, cookie, http.MethodGet, "/api/v1/nodes/n1", "").Body.Bytes()); got.State != state {
			t.Fatalf("get lifecycle = %+v, want %s", got, state)
		}
		var list []nodeResource
		if err := json.Unmarshal(mnDo(t, rt, cookie, http.MethodGet, "/api/v1/nodes", "").Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		if len(list) != 1 || list[0].Lifecycle == nil || list[0].Lifecycle.State != state {
			t.Fatalf("list = %+v, want %s", list, state)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	want(lifecycleEnrolling)
	must(db.UpdateNodeStatus(ctx, "n1", store.NodeStatusOnline))
	want(lifecycleReady)
	must(db.SetNodeSchedulable(ctx, "n1", false))
	want(lifecycleCordoned)
	at := time.Now().UTC().Format(time.RFC3339Nano)
	drain := store.NodeDrain{ID: "d1", NodeID: "n1", Status: store.NodeMoveStatusRunning, StartedAt: at, UpdatedAt: at}
	must(db.CreateNodeDrain(ctx, drain))
	want(lifecycleDraining)
	drain.Status, drain.FinishedAt = store.NodeMoveStatusSucceeded, at
	must(db.SaveNodeDrain(ctx, drain))
	want(lifecycleDrained)
	// Something is placed there again, so it is closed but not empty.
	must(db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 3000}))
	must(db.UpdateServiceNode(ctx, "web", "n1"))
	want(lifecycleCordoned)
}

func TestProvisionLifecycleOfOpenRows(t *testing.T) {
	for status, state := range map[string]string{
		store.NodeProvisionStatusCreating:   lifecycleCreating,
		store.NodeProvisionStatusBooting:    lifecycleCreating,
		store.NodeProvisionStatusInstalling: lifecycleEnrolling,
		store.NodeProvisionStatusEnrolling:  lifecycleEnrolling,
		store.NodeProvisionStatusReady:      lifecycleReady,
		store.NodeProvisionStatusDestroying: lifecycleDeleting,
		store.NodeProvisionStatusDestroyed:  lifecycleDeleted,
	} {
		if got := provisionLifecycle(store.NodeProvision{ID: "p", Status: status, ProviderServerID: "s"}); got.State != state {
			t.Errorf("%s = %s, want %s", status, got.State, state)
		}
	}
	// A runner that is kept for its workloads had no delete, so none failed.
	busy := store.NodeProvision{ID: "p", Status: store.NodeProvisionStatusReady, ProviderServerID: "s", FailureReason: serverKeptMarker + serverKeptWorkloads}
	if got := provisionLifecycle(busy); got.State != lifecycleReady {
		t.Errorf("busy runner = %s, want ready", got.State)
	}
}
