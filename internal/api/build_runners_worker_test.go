package api

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/buildrunners"
	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type elasticHarness struct {
	t    *testing.T
	rt   *Router
	db   *store.DB
	fake *fakeNodeProvisioner
	w    *elasticWorker
	mu   sync.Mutex
	busy map[string]int
	// busyWhenCordoned simulates a build landing on a node while it is being cordoned.
	busyWhenCordoned bool
}

type elasticDemandFunc func(context.Context) []buildrunners.Demand

func (f elasticDemandFunc) ElasticDemands(ctx context.Context) []buildrunners.Demand { return f(ctx) }

func newElasticHarness(t *testing.T, env map[string]string) *elasticHarness {
	t.Helper()
	secrets := newFakeNodeProviderSecrets()
	_ = secrets.SetValue(context.Background(), store.NodeProviderSecretsKey("hetzner"), store.NodeProviderTokenEnvKey, "tok")
	fake := &fakeNodeProvisioner{createServerID: "srv-1", createIPAddr: "10.0.0.1", getIPAddr: "10.0.0.1", getStatus: provision.ServerStatusRunning}
	db := openTestDB(t)
	factory := func(string, string) (NodeProvisioner, error) { return fake, nil }
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db,
		WithNodeProviderSecrets(secrets), WithNodeProvisionerFactory(factory), WithAgentCAFingerprint("test-ca"))
	base := map[string]string{
		"APP_BUILD_RUNNERS_ELASTIC_ENABLED":            "true",
		"APP_BUILD_RUNNERS_ELASTIC_DRY_RUN":            "false",
		"APP_BUILD_RUNNERS_ELASTIC_MAX_RUNNERS":        "2",
		"APP_BUILD_RUNNERS_ELASTIC_MAX_MONTHLY_USD":    "100",
		"APP_BUILD_RUNNERS_ELASTIC_ACCOUNT_ID":         "acct-build",
		"APP_BUILD_RUNNERS_ELASTIC_ALLOWED_REGIONS":    "fsn1",
		"APP_BUILD_RUNNERS_ELASTIC_ALLOWED_SIZES":      "linux/arm64=cx22",
		"APP_BUILD_RUNNERS_ELASTIC_CONTROL_PLANE_ADDR": "cp.example.com:9443",
	}
	for k, v := range env {
		base[k] = v
	}
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) { v, ok := base[k]; return v, ok })
	rt.multiNode = &multiNodeState{store: db}
	if err := db.CreateCloudAccount(context.Background(), store.CloudAccount{ID: "acct-build", Provider: "hetzner",
		CredentialRef: store.NodeProviderSecretsKey("hetzner")}); err != nil {
		t.Fatal(err)
	}
	h := &elasticHarness{t: t, rt: rt, db: db, fake: fake, busy: map[string]int{}}
	rt.buildRunnerNodes = func(ctx context.Context) ([]build.NodeInfo, error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		nodes, _ := db.ListNodes(ctx)
		out := make([]build.NodeInfo, 0, len(nodes))
		for _, n := range nodes {
			used := h.busy[n.ID]
			if h.busyWhenCordoned && !n.Schedulable {
				used++
			}
			out = append(out, build.NodeInfo{ID: n.ID, Name: n.Name, SlotsUsed: used, Draining: !n.Schedulable})
		}
		return out, nil
	}
	rt.elasticDemand = fakeElasticDemand{{App: "web", Arch: "linux/arm64", Kind: buildrunners.KindPlatform}}
	h.w = rt.elasticBuildWorker()
	return h
}

func (h *elasticHarness) kinds() map[string]int {
	out := map[string]int{}
	for _, e := range h.w.recent() {
		out[e.Kind]++
	}
	return out
}

func (h *elasticHarness) rows() []store.NodeProvision {
	h.t.Helper()
	rows, err := h.db.ListNodeProvisions(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	return rows
}

// enroll plays the agent joining: it saves a node named like the row.
func (h *elasticHarness) enroll(row store.NodeProvision) {
	h.t.Helper()
	n := store.Node{ID: "node-" + row.ID, Name: row.Name, Status: store.NodeStatusOnline, CreatedAt: time.Now().Add(time.Minute), UpdatedAt: time.Now()}
	if err := h.db.SaveNode(context.Background(), n); err != nil {
		h.t.Fatal(err)
	}
}

// readyRunner creates a runner and walks it to ready and labelled.
func (h *elasticHarness) readyRunner(now time.Time) store.NodeProvision {
	h.t.Helper()
	ctx := context.Background()
	h.w.tick(ctx, now)
	rows := h.rows()
	if len(rows) != 1 {
		h.t.Fatalf("rows = %d, want 1", len(rows))
	}
	h.enroll(rows[0])
	h.w.tick(ctx, now)
	h.w.tick(ctx, now)
	row, err := h.db.GetNodeProvision(ctx, rows[0].ID)
	if err != nil || row.Status != store.NodeProvisionStatusReady {
		h.t.Fatalf("row = %+v, %v, want ready", row, err)
	}
	labels, _ := h.db.GetNodeLabels(ctx, row.NodeID)
	if labels[elasticLabelKey] != elasticLabelValue {
		h.t.Fatalf("labels = %v, want the elastic tag", labels)
	}
	return row
}

func TestElasticWorkerDryRunRecordsAndDoesNothing(t *testing.T) {
	h := newElasticHarness(t, map[string]string{"APP_BUILD_RUNNERS_ELASTIC_DRY_RUN": "true"})
	now := time.Now()
	h.w.tick(context.Background(), now)
	h.w.tick(context.Background(), now.Add(time.Minute))
	if h.fake.createCalls != 0 || len(h.rows()) != 0 {
		t.Fatalf("dry run touched the provider: creates %d rows %d", h.fake.createCalls, len(h.rows()))
	}
	if got := h.kinds()[elasticEvWouldProvision]; got != 1 {
		t.Fatalf("would_provision events = %d, want 1 (a standing plan is announced once)", got)
	}
}

func TestElasticWorkerRealCreateHonorsCapsAndSingleFlight(t *testing.T) {
	h := newElasticHarness(t, nil)
	now := time.Now()
	h.w.tick(context.Background(), now)
	h.w.tick(context.Background(), now.Add(time.Minute))
	rows := h.rows()
	if h.fake.createCalls != 1 || len(rows) != 1 || !rows[0].Elastic || rows[0].Arch != "linux/arm64" || rows[0].Role != "build" {
		t.Fatalf("creates %d rows %+v, want one pending elastic build row", h.fake.createCalls, rows)
	}
	if h.kinds()[elasticEvProvision] != 1 {
		t.Fatalf("events %v", h.kinds())
	}
}

func TestElasticWorkerCapsRefuse(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"max runners zero": {"APP_BUILD_RUNNERS_ELASTIC_MAX_RUNNERS": "0"},
		"budget zero":      {"APP_BUILD_RUNNERS_ELASTIC_MAX_MONTHLY_USD": "0"},
		"no regions":       {"APP_BUILD_RUNNERS_ELASTIC_ALLOWED_REGIONS": ""},
		"no sizes":         {"APP_BUILD_RUNNERS_ELASTIC_ALLOWED_SIZES": ""},
		"no account":       {"APP_BUILD_RUNNERS_ELASTIC_ACCOUNT_ID": ""},
	} {
		t.Run(name, func(t *testing.T) {
			h := newElasticHarness(t, env)
			h.w.tick(context.Background(), time.Now())
			if h.fake.createCalls != 0 || len(h.rows()) != 0 {
				t.Fatalf("created despite the cap: %d", h.fake.createCalls)
			}
		})
	}
}

func TestElasticWorkerUnknownPriceFailsClosed(t *testing.T) {
	h := newElasticHarness(t, nil)
	h.fake.sizes = []provision.Size{{ID: "other", PriceMonthly: "4.00", Currency: "USD"}}
	h.w.tick(context.Background(), time.Now())
	if h.fake.createCalls != 0 {
		t.Fatal("created a runner with no listed price")
	}
	found := false
	for _, e := range h.w.recent() {
		found = found || (e.Kind == elasticEvRefused && e.Reason[:len(buildrunners.CodePriceUnknown)] == buildrunners.CodePriceUnknown)
	}
	if !found {
		t.Fatalf("no price_unknown refusal in %v", h.w.recent())
	}
}

func TestElasticWorkerConcurrentDoubleCreateRefused(t *testing.T) {
	h := newElasticHarness(t, nil)
	var wg sync.WaitGroup
	results := make([]*provisionFailure, 2)
	for i, name := range []string{"build-runner-a", "build-runner-b"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := createNodeProvisionRequest{Provider: "hetzner", Region: "fsn1", Size: "cx22", Name: name, Role: "build",
				ControlPlaneAddr: "cp.example.com:9443", AccountID: "acct-build"}
			_, results[i] = h.rt.provisionNode(context.Background(), provisionInput{Req: req, Role: "build", Actor: "t", Elastic: true, Arch: "linux/arm64"})
		}()
	}
	wg.Wait()
	ok := 0
	for _, r := range results {
		if r == nil {
			ok++
		}
	}
	if ok != 1 || h.fake.createCalls != 1 {
		t.Fatalf("successes %d creates %d, want exactly one", ok, h.fake.createCalls)
	}
}

func TestElasticWorkerIdleDestroyAfterTTL(t *testing.T) {
	h := newElasticHarness(t, nil)
	row := h.readyRunner(time.Now())
	h.w.tick(context.Background(), time.Now().Add(time.Minute))
	if len(h.fake.deletedIDs) != 0 {
		t.Fatal("destroyed before the idle limit")
	}
	h.w.tick(context.Background(), time.Now().Add(2*time.Hour))
	got, _ := h.db.GetNodeProvision(context.Background(), row.ID)
	if got.Status != store.NodeProvisionStatusDestroyed || len(h.fake.deletedIDs) != 1 || h.fake.deletedIDs[0] != "srv-1" {
		t.Fatalf("row %s deleted %v", got.Status, h.fake.deletedIDs)
	}
	if got.LeaseGen != 1 || h.kinds()[elasticEvDestroy] != 1 {
		t.Fatalf("lease %d events %v", got.LeaseGen, h.kinds())
	}
}

func TestElasticWorkerBuildAfterCordonCancelsDestroy(t *testing.T) {
	h := newElasticHarness(t, nil)
	row := h.readyRunner(time.Now())
	h.busyWhenCordoned = true
	h.w.tick(context.Background(), time.Now().Add(2*time.Hour))
	got, _ := h.db.GetNodeProvision(context.Background(), row.ID)
	n, _ := h.db.GetNode(context.Background(), row.NodeID)
	if got.Status != store.NodeProvisionStatusReady || len(h.fake.deletedIDs) != 0 || !n.Schedulable {
		t.Fatalf("status %s deleted %v schedulable %v, want a cancelled destroy and an uncordoned node", got.Status, h.fake.deletedIDs, n.Schedulable)
	}
	if h.kinds()[elasticEvCancelled] != 1 {
		t.Fatalf("events %v", h.kinds())
	}
}

func TestElasticWorkerRunningBuildBlocksDestroy(t *testing.T) {
	h := newElasticHarness(t, nil)
	row := h.readyRunner(time.Now())
	h.busy[row.NodeID] = 1
	h.w.tick(context.Background(), time.Now().Add(2*time.Hour))
	if len(h.fake.deletedIDs) != 0 {
		t.Fatal("destroyed a runner with a running build")
	}
}

func TestElasticWorkerRestartRebuildsStateFromRows(t *testing.T) {
	h := newElasticHarness(t, nil)
	row := h.readyRunner(time.Now())
	restarted := &elasticWorker{rt: h.rt, announced: map[string]bool{}}
	restarted.tick(context.Background(), time.Now().Add(time.Minute))
	if h.fake.createCalls != 1 {
		t.Fatalf("a restart created a second runner: %d", h.fake.createCalls)
	}
	restarted.tick(context.Background(), time.Now().Add(2*time.Hour))
	got, _ := h.db.GetNodeProvision(context.Background(), row.ID)
	if got.Status != store.NodeProvisionStatusDestroyed {
		t.Fatalf("status %s, want the restarted worker to destroy the idle runner", got.Status)
	}
}

func TestElasticWorkerResumesCordonedIdleRunner(t *testing.T) {
	h := newElasticHarness(t, nil)
	row := h.readyRunner(time.Now())
	if err := h.db.SetNodeSchedulable(context.Background(), row.NodeID, false); err != nil {
		t.Fatal(err)
	}
	h.w.tick(context.Background(), time.Now().Add(2*time.Hour))
	got, _ := h.db.GetNodeProvision(context.Background(), row.ID)
	if got.Status != store.NodeProvisionStatusDestroyed {
		t.Fatalf("status %s, want the interrupted destroy resumed", got.Status)
	}
}

func TestElasticWorkerNeverDestroysNonElastic(t *testing.T) {
	h := newElasticHarness(t, nil)
	now := time.Now()
	manual := store.NodeProvision{ID: "manual", Provider: "hetzner", Region: "fsn1", Size: "cx22", Name: "manual-1", Role: "build",
		Status: store.NodeProvisionStatusReady, ProviderServerID: "srv-manual", CreatedAt: now, UpdatedAt: now}
	if err := h.db.SaveNodeProvision(context.Background(), manual); err != nil {
		t.Fatal(err)
	}
	h.w.destroy(context.Background(), buildrunners.Destroy{RunnerID: "manual"}, now)
	h.w.tick(context.Background(), now.Add(48*time.Hour))
	if len(h.fake.deletedIDs) != 0 {
		t.Fatalf("deleted %v, a non elastic server must never be destroyed", h.fake.deletedIDs)
	}
}

func TestElasticWorkerOrphanSweep(t *testing.T) {
	now := time.Now()
	ghost := store.NodeProvision{ID: "ghost", Provider: "hetzner", Region: "fsn1", Size: "cx22", Name: "ghost-1", Role: "build", Elastic: true,
		Arch: "linux/amd64", Status: store.NodeProvisionStatusReady, ProviderServerID: "srv-ghost", NodeID: "gone", AccountID: "acct-build", CreatedAt: now, UpdatedAt: now}
	for name, tc := range map[string]struct {
		env  map[string]string
		wait time.Duration
		want int
	}{
		"dry run reports only": {map[string]string{"APP_BUILD_RUNNERS_ELASTIC_DRY_RUN": "true"}, 2 * time.Hour, 0},
		"live but too young":   {nil, time.Minute, 0},
		"live and old enough":  {nil, 2 * time.Hour, 1},
	} {
		t.Run(name, func(t *testing.T) {
			h := newElasticHarness(t, tc.env)
			h.rt.elasticDemand = fakeElasticDemand{}
			if err := h.db.SaveElasticNodeProvision(context.Background(), ghost); err != nil {
				t.Fatal(err)
			}
			h.w.tick(context.Background(), now.Add(tc.wait))
			h.w.tick(context.Background(), now.Add(tc.wait+time.Minute))
			if len(h.fake.deletedIDs) != tc.want {
				t.Fatalf("deleted %v, want %d", h.fake.deletedIDs, tc.want)
			}
			if h.kinds()[elasticEvOrphan] != 1 {
				t.Fatalf("events %v, want the orphan reported", h.kinds())
			}
		})
	}
}

func TestElasticWorkerTaggedNodeWithoutRowIsReportedNotDestroyed(t *testing.T) {
	h := newElasticHarness(t, nil)
	h.rt.elasticDemand = fakeElasticDemand{}
	n := store.Node{ID: "stray", Name: "stray-1", Status: store.NodeStatusOnline, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := h.db.SaveNode(context.Background(), n); err != nil {
		t.Fatal(err)
	}
	if err := h.db.SetNodeLabels(context.Background(), "stray", map[string]string{elasticLabelKey: elasticLabelValue}); err != nil {
		t.Fatal(err)
	}
	h.w.tick(context.Background(), time.Now().Add(48*time.Hour))
	if len(h.fake.deletedIDs) != 0 || h.kinds()[elasticEvOrphan] != 1 {
		t.Fatalf("deleted %v events %v", h.fake.deletedIDs, h.kinds())
	}
}

func TestElasticWorkerProviderErrorBacksOffAndNeverLoopsHot(t *testing.T) {
	h := newElasticHarness(t, nil)
	h.fake.createErr = errors.New("boom")
	t0 := time.Now()
	h.w.tick(context.Background(), t0)
	if h.fake.createCalls != 1 || h.w.failures != 1 {
		t.Fatalf("creates %d failures %d", h.fake.createCalls, h.w.failures)
	}
	first := h.w.nextAt.Sub(t0)
	h.w.tick(context.Background(), t0.Add(time.Second))
	if h.fake.createCalls != 1 {
		t.Fatal("retried inside the backoff window")
	}
	t1 := h.w.nextAt.Add(time.Second)
	h.w.tick(context.Background(), t1)
	if h.fake.createCalls != 2 || h.w.nextAt.Sub(t1) <= first {
		t.Fatalf("creates %d, second wait %s, first %s, want a longer wait", h.fake.createCalls, h.w.nextAt.Sub(t1), first)
	}
}

func TestElasticWorkerPanicIsContained(t *testing.T) {
	h := newElasticHarness(t, nil)
	h.rt.elasticDemand = elasticDemandFunc(func(context.Context) []buildrunners.Demand { panic("demand source exploded") })
	h.w.tick(context.Background(), time.Now())
	if h.w.failures != 1 || h.kinds()[elasticEvError] != 1 {
		t.Fatalf("failures %d events %v", h.w.failures, h.kinds())
	}
}

type countingProvisionStore struct {
	NodeProvisionStore
	lists int
}

func (c *countingProvisionStore) ListNodeProvisions(ctx context.Context) ([]store.NodeProvision, error) {
	c.lists++
	return c.NodeProvisionStore.ListNodeProvisions(ctx)
}

func TestElasticWorkerModuleOffQueriesNothing(t *testing.T) {
	h := newElasticHarness(t, map[string]string{"APP_BUILD_RUNNERS_ELASTIC_ENABLED": "false"})
	c := &countingProvisionStore{NodeProvisionStore: h.rt.nodeProvisions}
	h.rt.nodeProvisions = c
	h.w.tick(context.Background(), time.Now())
	if c.lists > 1 || h.fake.createCalls != 0 || len(h.w.recent()) != 0 {
		t.Fatalf("module off still ran: lists %d creates %d", c.lists, h.fake.createCalls)
	}
}

// offWithIdleRunner builds a ready idle runner while the module is on, then switches it off.
func offWithIdleRunner(t *testing.T, dry bool) (*elasticHarness, store.NodeProvision) {
	h := newElasticHarness(t, nil)
	row := h.readyRunner(time.Now())
	env := map[string]string{"APP_BUILD_RUNNERS_ELASTIC_ENABLED": "false", "APP_BUILD_RUNNERS_ELASTIC_DRY_RUN": "false"}
	if dry {
		env["APP_BUILD_RUNNERS_ELASTIC_DRY_RUN"] = "true"
	}
	h.rt.runtimeSettings = runtimesettings.New(h.db, func(k string) (string, bool) {
		if v, ok := env[k]; ok {
			return v, true
		}
		return "", false
	})
	return h, row
}

func TestElasticWorkerModuleOffDestroysIdleRunner(t *testing.T) {
	h, row := offWithIdleRunner(t, false)
	h.w.tick(context.Background(), time.Now().Add(2*time.Hour))
	got, _ := h.db.GetNodeProvision(context.Background(), row.ID)
	if got.Status != store.NodeProvisionStatusDestroyed || len(h.fake.deletedIDs) != 1 {
		t.Fatalf("row %s deleted %v, want the idle runner destroyed with the module off", got.Status, h.fake.deletedIDs)
	}
}

// Dry run withholds creates only, so a switched off module still stops billing.
func TestElasticWorkerModuleOffDryRunStillTearsDown(t *testing.T) {
	h, row := offWithIdleRunner(t, true)
	h.w.tick(context.Background(), time.Now().Add(2*time.Hour))
	got, _ := h.db.GetNodeProvision(context.Background(), row.ID)
	if got.Status != store.NodeProvisionStatusDestroyed || len(h.fake.deletedIDs) != 1 || h.kinds()[elasticEvWouldDestroy] != 0 {
		t.Fatalf("row %s deleted %v events %v", got.Status, h.fake.deletedIDs, h.kinds())
	}
}

func TestElasticWorkerModuleOffNeverCreatesWithDemand(t *testing.T) {
	h := newElasticHarness(t, map[string]string{"APP_BUILD_RUNNERS_ELASTIC_ENABLED": "false"})
	h.w.tick(context.Background(), time.Now())
	h.w.tick(context.Background(), time.Now().Add(time.Hour))
	if h.fake.createCalls != 0 || len(h.rows()) != 0 {
		t.Fatalf("creates %d rows %d, the module off must never create", h.fake.createCalls, len(h.rows()))
	}
}

func TestElasticWorkerModuleOffKeepsBusyRunnerAndSkipsNonElastic(t *testing.T) {
	h, row := offWithIdleRunner(t, false)
	h.mu.Lock()
	h.busy[row.NodeID] = 1
	h.mu.Unlock()
	now := time.Now()
	manual := store.NodeProvision{ID: "manual", Provider: "hetzner", Region: "fsn1", Size: "cx22", Name: "manual-1", Role: "build",
		Status: store.NodeProvisionStatusReady, ProviderServerID: "srv-manual", CreatedAt: now, UpdatedAt: now}
	if err := h.db.SaveNodeProvision(context.Background(), manual); err != nil {
		t.Fatal(err)
	}
	h.w.tick(context.Background(), now.Add(48*time.Hour))
	if len(h.fake.deletedIDs) != 0 {
		t.Fatalf("deleted %v, a busy runner and a manual node must stay", h.fake.deletedIDs)
	}
}

func TestElasticWorkerDryRunResumesUnlabelledDestroyingRow(t *testing.T) {
	ctx := context.Background()
	h := newElasticHarness(t, map[string]string{"APP_BUILD_RUNNERS_ELASTIC_DRY_RUN": "true"})
	h.rt.elasticDemand = fakeElasticDemand{}
	now := time.Now()
	row := store.NodeProvision{ID: "half", Provider: "hetzner", Region: "fsn1", Size: "cx22", Name: "half-1", Role: "build", Elastic: true,
		Arch: "linux/arm64", Status: store.NodeProvisionStatusDestroying, ProviderServerID: "srv-half", NodeID: "node-half", AccountID: "acct-build", CreatedAt: now, UpdatedAt: now}
	if err := h.db.SaveElasticNodeProvision(ctx, row); err != nil {
		t.Fatal(err)
	}
	h.enroll(row)
	h.w.tick(ctx, now.Add(2*time.Hour))
	got, err := h.db.GetNodeProvision(ctx, "half")
	if err != nil || got.Status != store.NodeProvisionStatusDestroyed || len(h.fake.deletedIDs) != 1 {
		t.Fatalf("row %s deleted %v err %v, want the unfinished destroy completed", got.Status, h.fake.deletedIDs, err)
	}
}

func TestElasticPreviewShowsRowRunnersAndPrices(t *testing.T) {
	h := newElasticHarness(t, nil)
	h.readyRunner(time.Now())
	src := h.rt.elasticRunnerSource()
	runners := src.ElasticRunners(context.Background())
	if len(runners) != 1 || !runners[0].Elastic || runners[0].MonthlyUSD <= 0 {
		t.Fatalf("runners %+v", runners)
	}
	if src.ElasticPrices(context.Background())["cx22"] <= 0 {
		t.Fatal("no price for the allowed size")
	}
}

func TestElasticWorkerOrphanKeepsLiveOrLoadedServer(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	for name, setup := range map[string]func(h *elasticHarness){
		"node enrolled again": func(h *elasticHarness) {
			seen := time.Now()
			n := store.Node{ID: "again", Name: "ghost-1", Status: store.NodeStatusOnline, LastSeenAt: &seen, CreatedAt: now.Add(time.Minute), UpdatedAt: now}
			if err := h.db.SaveNode(ctx, n); err != nil {
				t.Fatal(err)
			}
		},
		"replica on the node": func(h *elasticHarness) {
			if err := h.db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx"}); err != nil {
				t.Fatal(err)
			}
			if err := h.db.UpdateServiceReplicaNodes(ctx, "web", []string{"gone"}); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newElasticHarness(t, nil)
			h.rt.elasticDemand = fakeElasticDemand{}
			ghost := store.NodeProvision{ID: "ghost", Provider: "hetzner", Region: "fsn1", Size: "cx22", Name: "ghost-1", Role: "build", Elastic: true,
				Arch: "linux/amd64", Status: store.NodeProvisionStatusDestroying, ProviderServerID: "srv-ghost", NodeID: "gone", AccountID: "acct-build", CreatedAt: now, UpdatedAt: now}
			if err := h.db.SaveElasticNodeProvision(ctx, ghost); err != nil {
				t.Fatal(err)
			}
			setup(h)
			h.w.tick(ctx, now.Add(2*time.Hour))
			h.w.tick(ctx, now.Add(3*time.Hour))
			got, err := h.db.GetNodeProvision(ctx, "ghost")
			if err != nil {
				t.Fatal(err)
			}
			if len(h.fake.deletedIDs) != 0 || !strings.Contains(got.FailureReason, serverKeptMarker) {
				t.Fatalf("deleted %v reason %q, want the server kept with a reason", h.fake.deletedIDs, got.FailureReason)
			}
		})
	}
}
