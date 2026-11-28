package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/buildrunners"
	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/store"
)

func ghostRow(now time.Time) store.NodeProvision {
	return store.NodeProvision{ID: "ghost", Provider: "hetzner", Region: "fsn1", Size: "cx22", Name: "ghost-1", Role: "build", Elastic: true,
		Arch: "linux/amd64", Status: store.NodeProvisionStatusReady, ProviderServerID: "srv-ghost", NodeID: "gone", AccountID: "acct-build", CreatedAt: now, UpdatedAt: now}
}

func TestElasticDestroyUsesTheRunnersAccount(t *testing.T) {
	h := newElasticHarness(t, nil)
	var tokens []string
	h.rt.nodeProvisionerFactory = func(_, token string) (NodeProvisioner, error) {
		tokens = append(tokens, token)
		return h.fake, nil
	}
	secrets := h.rt.nodeProviderSecrets.(*fakeNodeProviderSecrets)
	_ = secrets.SetValue(context.Background(), "other-cred", store.NodeProviderTokenEnvKey, "tok-other")
	if err := h.db.CreateCloudAccount(context.Background(), store.CloudAccount{ID: "acct-other", Provider: "hetzner", CredentialRef: "other-cred"}); err != nil {
		t.Fatal(err)
	}
	row := ghostRow(time.Now())
	row.AccountID = "acct-other"
	if err := h.db.SaveElasticNodeProvision(context.Background(), row); err != nil {
		t.Fatal(err)
	}
	if _, fail := h.rt.destroyProvision(context.Background(), row, true); fail != nil {
		t.Fatal(fail.Error())
	}
	if len(tokens) != 1 || tokens[0] != "tok-other" {
		t.Fatalf("tokens %v, want only the runner's own account credential", tokens)
	}
}

func TestElasticDestroyRefusesRowWithoutAccount(t *testing.T) {
	h := newElasticHarness(t, nil)
	row := ghostRow(time.Now())
	row.AccountID = ""
	_, fail := h.rt.destroyProvision(context.Background(), row, true)
	if fail == nil || fail.Status != http.StatusConflict || len(h.fake.deletedIDs) != 0 {
		t.Fatalf("fail %v deleted %v, want a refusal that never reaches a provider", fail, h.fake.deletedIDs)
	}
	h.rt.retryLeakedDelete(context.Background(), row)
	if len(h.fake.deletedIDs) != 0 {
		t.Fatalf("leaked delete reached a provider without an account: %v", h.fake.deletedIDs)
	}
}

func orphanFacts(now time.Time, nodesKnown bool) elasticFacts {
	f := emptyElasticFacts()
	g := ghostRow(now)
	f.rows[g.ID] = g
	f.nodesKnown, f.labelsKnown = nodesKnown, true
	return f
}

func TestElasticSweepSkipsWhenNodesUnreadable(t *testing.T) {
	h := newElasticHarness(t, nil)
	now := time.Now()
	if err := h.db.SaveElasticNodeProvision(context.Background(), ghostRow(now)); err != nil {
		t.Fatal(err)
	}
	later := now.Add(3 * time.Hour)
	for range 3 {
		h.w.sweep(context.Background(), false, orphanFacts(now, false), later, map[string]bool{})
	}
	if len(h.fake.deletedIDs) != 0 || h.kinds()[elasticEvOrphan] != 0 {
		t.Fatalf("deleted %v events %v, an unread node list proves nothing", h.fake.deletedIDs, h.kinds())
	}
}

func TestElasticSweepNeedsTwoConsecutiveMisses(t *testing.T) {
	h := newElasticHarness(t, nil)
	now := time.Now()
	if err := h.db.SaveElasticNodeProvision(context.Background(), ghostRow(now)); err != nil {
		t.Fatal(err)
	}
	later := now.Add(3 * time.Hour)
	h.w.sweep(context.Background(), false, orphanFacts(now, true), later, map[string]bool{})
	if len(h.fake.deletedIDs) != 0 {
		t.Fatalf("deleted after one miss: %v", h.fake.deletedIDs)
	}
	// A read that cannot tell breaks the streak.
	h.w.sweep(context.Background(), false, orphanFacts(now, false), later, map[string]bool{})
	h.w.sweep(context.Background(), false, orphanFacts(now, true), later, map[string]bool{})
	if len(h.fake.deletedIDs) != 0 {
		t.Fatalf("deleted although the streak was broken: %v", h.fake.deletedIDs)
	}
	h.w.sweep(context.Background(), false, orphanFacts(now, true), later, map[string]bool{})
	if len(h.fake.deletedIDs) != 1 {
		t.Fatalf("deleted %v, want one after two consecutive misses", h.fake.deletedIDs)
	}
}

func TestElasticEnsureLabelsAddsOneLabelAndNeverReplaces(t *testing.T) {
	h := newElasticHarness(t, nil)
	ctx := context.Background()
	if err := h.db.SaveNode(ctx, store.Node{ID: "n1", Name: "n1", Status: store.NodeStatusOnline, CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := h.db.SetNodeLabels(ctx, "n1", map[string]string{"zone": "a"}); err != nil {
		t.Fatal(err)
	}
	row := ghostRow(time.Now())
	row.NodeID = "n1"
	facts := emptyElasticFacts()
	facts.rows[row.ID] = row
	facts.labelsKnown = false
	h.w.ensureLabels(ctx, facts)
	if got, _ := h.db.GetNodeLabels(ctx, "n1"); len(got) != 1 || got["zone"] != "a" {
		t.Fatalf("labels %v changed although the read had failed", got)
	}
	facts.labelsKnown = true
	h.w.ensureLabels(ctx, facts)
	got, _ := h.db.GetNodeLabels(ctx, "n1")
	if got["zone"] != "a" || got[elasticLabelKey] != elasticLabelValue {
		t.Fatalf("labels %v, want the old label kept and the elastic one added", got)
	}
}

type clearingDemand struct {
	fakeElasticDemand
	cleared *[]string
}

func (c clearingDemand) ClearElasticDemand(arch string) { *c.cleared = append(*c.cleared, arch) }

func TestElasticWorkerClearsDemandOnceRunnerCreated(t *testing.T) {
	h := newElasticHarness(t, nil)
	var cleared []string
	h.rt.elasticDemand = clearingDemand{fakeElasticDemand{{App: "web", Arch: "linux/arm64", Kind: buildrunners.KindPlatform}}, &cleared}
	h.w.tick(context.Background(), time.Now())
	if len(cleared) != 1 || cleared[0] != "linux/arm64" {
		t.Fatalf("cleared %v, want the placed arch dropped", cleared)
	}
}

func TestElasticBudgetCountsRemainingCostOfLiveRunners(t *testing.T) {
	h := newElasticHarness(t, map[string]string{
		"APP_BUILD_RUNNERS_ELASTIC_ALLOWED_SIZES":   `["linux/arm64=cx22","linux/amd64=cx22"]`,
		"APP_BUILD_RUNNERS_ELASTIC_MAX_MONTHLY_USD": "30",
	})
	h.fake.sizes = []provision.Size{{ID: "cx22", PriceMonthly: "20.00", Currency: "USD"}}
	h.rt.elasticDemand = fakeElasticDemand{{App: "a", Arch: "linux/arm64", Kind: buildrunners.KindPlatform}}
	now := time.Now()
	h.w.tick(context.Background(), now)
	h.rt.elasticDemand = fakeElasticDemand{{App: "b", Arch: "linux/amd64", Kind: buildrunners.KindPlatform}}
	h.w.tick(context.Background(), now.Add(time.Second))
	if h.fake.createCalls != 1 {
		t.Fatalf("creates %d, a second 20 USD runner must not fit a 30 USD month beside a live one", h.fake.createCalls)
	}
}
