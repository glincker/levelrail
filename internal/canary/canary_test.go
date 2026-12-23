package canary

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/canarypolicy"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func sample(reqs, errs uint64, bucket int) Sample {
	s := Sample{Requests: reqs, Errors: errs}
	s.Latency[bucket] = reqs
	return s
}

func testPolicy() Policy {
	return Policy{Stages: []int{10, 50, 100}, Interval: time.Minute, MaxErrorRate: 0.02, MaxP95Ratio: 1.5}
}

func testLimits() Limits { return Limits{MinRequests: 30, P95FloorMS: 50, Tick: time.Second} }

func TestDecide(t *testing.T) {
	const fast, slow = 2, 7 // 25ms and 1000ms buckets
	tests := []struct {
		name string
		in   Input
		want Action
	}{
		{"early and healthy holds", Input{Elapsed: 10 * time.Second, Canary: sample(100, 0, fast), Baseline: sample(900, 0, fast)}, Hold},
		{"interval over but too little traffic holds", Input{Elapsed: 2 * time.Minute, Canary: sample(5, 0, fast), Baseline: sample(900, 0, fast)}, Hold},
		{"healthy advances", Input{Elapsed: time.Minute, Canary: sample(100, 1, fast), Baseline: sample(900, 9, fast)}, Advance},
		{"last stage before 100 promotes", Input{Stage: 1, Elapsed: time.Minute, Canary: sample(100, 0, fast), Baseline: sample(100, 0, fast)}, Promote},
		{"error rate breach rolls back before interval", Input{Elapsed: time.Second, Canary: sample(100, 10, fast), Baseline: sample(900, 0, fast)}, Rollback},
		{"error breach ignored under min requests", Input{Elapsed: time.Second, Canary: sample(10, 10, fast), Baseline: sample(900, 0, fast)}, Hold},
		{"p95 breach rolls back", Input{Elapsed: time.Second, Canary: sample(100, 0, slow), Baseline: sample(900, 0, fast)}, Rollback},
		{"p95 under floor is not a breach", Input{Elapsed: time.Second, Canary: sample(100, 0, 1), Baseline: sample(900, 0, 0)}, Hold},
		{"baseline errors raise the bar", Input{Elapsed: time.Minute, Canary: sample(100, 5, fast), Baseline: sample(100, 5, fast)}, Advance},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.in.Policy, tc.in.Limits = testPolicy(), testLimits()
			if got := Decide(tc.in); got.Action != tc.want {
				t.Fatalf("Decide = %s (%s), want %s", got.Action, got.Reason, tc.want)
			}
		})
	}
}

func TestStages(t *testing.T) {
	tests := []struct {
		in      string
		wantErr bool
	}{
		{"10,25,50,100", false}, {"5", false}, {"", false},
		{"25,10", true}, {"0,50", true}, {"100", true}, {"10,x", true}, {"10,10", true}, {"1,2,3,4,5,6,7,8,9,10,11", true},
	}
	for _, tc := range tests {
		if _, err := ParseStages(tc.in); (err != nil) != tc.wantErr {
			t.Errorf("ParseStages(%q) err = %v, wantErr %v", tc.in, err, tc.wantErr)
		}
	}
	if w := testPolicy().Weight(2); w != MaxWeight {
		t.Fatalf("stage 100 weight = %d, want %d", w, MaxWeight)
	}
}

func TestDefaultPolicyEnv(t *testing.T) {
	env := map[string]string{EnvStages: "5,20", EnvInterval: "30s", EnvMaxErrorRate: "0.1", EnvMaxP95Ratio: "3", EnvMinRequests: "7"}
	get := func(k string) string { return env[k] }
	p := DefaultPolicy(get)
	if len(p.Stages) != 2 || p.Interval != 30*time.Second || p.MaxErrorRate != 0.1 || p.MaxP95Ratio != 3 {
		t.Fatalf("env not applied: %+v", p)
	}
	if DefaultLimits(get).MinRequests != 7 {
		t.Fatal("min requests env not applied")
	}
	if d := DefaultPolicy(func(string) string { return "" }); d.Validate() != nil {
		t.Fatalf("defaults invalid: %v", d.Validate())
	}
}

type fakeStore struct {
	rels    map[string]store.CanaryRelease
	setErr  error
	setCall int
}

func (f *fakeStore) ListCanaryReleases(context.Context) ([]store.CanaryRelease, error) {
	var out []store.CanaryRelease
	for _, r := range f.rels {
		out = append(out, r)
	}
	return out, nil
}

func (f *fakeStore) SetCanaryRelease(_ context.Context, c store.CanaryRelease) error {
	f.setCall++
	if f.setErr != nil {
		return f.setErr
	}
	f.rels[c.ServiceName] = c
	return nil
}

func (f *fakeStore) SetCanaryStatusReason(_ context.Context, service, image string, stage int, reason string) (bool, error) {
	f.setCall++
	if f.setErr != nil {
		return false, f.setErr
	}
	c, ok := f.rels[service]
	if !ok || c.Weight <= 0 || c.Image != image || c.StageIndex != stage {
		return false, nil
	}
	c.StatusReason = reason
	f.rels[service] = c
	return true, nil
}

func (f *fakeStore) AdvanceCanaryStage(_ context.Context, service, image string, fromStage, fromWeight, toStage, toWeight int) (bool, error) {
	f.setCall++
	if f.setErr != nil {
		return false, f.setErr
	}
	c, ok := f.rels[service]
	if !ok || c.Image != image || c.StageIndex != fromStage || c.Weight != fromWeight {
		return false, nil
	}
	c.StageIndex, c.Weight, c.StatusReason = toStage, toWeight, ""
	f.rels[service] = c
	return true, nil
}

type fakeStats struct {
	m map[string]telemetry.UpstreamStat
}

func (f *fakeStats) UpstreamTotals() map[string]telemetry.UpstreamStat { return f.m }

func (f *fakeStats) add(up string, reqs, errs uint64, bucket int) {
	u := f.m[up]
	u.Requests += reqs
	u.Errors5xx += errs
	u.Latency[bucket] += reqs
	f.m[up] = u
}

type fakeActions struct {
	promoteErrs  []error
	rollbackErrs []error
	promoted     int
	rolledBack   []string
	store        *fakeStore
}

func (f *fakeActions) Promote(_ context.Context, rel store.CanaryRelease) error {
	f.promoted++
	if len(f.promoteErrs) > 0 {
		err := f.promoteErrs[0]
		f.promoteErrs = f.promoteErrs[1:]
		if err != nil {
			return err
		}
	}
	delete(f.store.rels, rel.ServiceName)
	return nil
}

func (f *fakeActions) Rollback(_ context.Context, rel store.CanaryRelease, reason string) error {
	f.rolledBack = append(f.rolledBack, reason)
	if len(f.rollbackErrs) > 0 {
		err := f.rollbackErrs[0]
		f.rollbackErrs = f.rollbackErrs[1:]
		if err != nil {
			return err
		}
	}
	delete(f.store.rels, rel.ServiceName)
	return nil
}

type harness struct {
	store *fakeStore
	stats *fakeStats
	acts  *fakeActions
	rec   *Reconciler
	clock time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{clock: time.Unix(1000, 0)}
	h.store = &fakeStore{rels: map[string]store.CanaryRelease{"web": {
		ServiceName: "web", CanaryService: "web--canary", Image: "web:2", Weight: 10,
		Stages: []int{10, 50, 100}, IntervalSecs: 60, MaxErrorRate: 0.02, MaxP95Ratio: 1.5,
	}}}
	h.stats = &fakeStats{m: map[string]telemetry.UpstreamStat{}}
	h.acts = &fakeActions{store: h.store}
	dials := NewDials()
	dials.Set("web", Pair{Stable: "s:1", Canary: "c:1"})
	h.rec = NewReconciler(h.store, h.stats, dials, h.acts, testLimits(), func() time.Time { return h.clock }, nil)
	return h
}

func (h *harness) tick(t *testing.T, advance time.Duration) error {
	t.Helper()
	h.clock = h.clock.Add(advance)
	return h.rec.Reconcile(context.Background())
}

func (h *harness) traffic(canaryErrs uint64) {
	h.stats.add("s:1", 270, 0, 2)
	h.stats.add("c:1", 30, canaryErrs, 2)
}

func TestReconcilerWalksStagesAndPromotes(t *testing.T) {
	h := newHarness(t)
	_ = h.tick(t, 0)
	h.traffic(0)
	_ = h.tick(t, time.Minute)
	if got := h.store.rels["web"]; got.StageIndex != 1 || got.Weight != 50 {
		t.Fatalf("after stage 1: stage %d weight %d", got.StageIndex, got.Weight)
	}
	_ = h.tick(t, time.Second)
	h.traffic(0)
	_ = h.tick(t, time.Minute)
	if h.acts.promoted != 1 {
		t.Fatalf("promoted %d times, want 1", h.acts.promoted)
	}
	if _, ok := h.store.rels["web"]; ok {
		t.Fatal("release should be gone after promote")
	}
}

func TestReconcilerRollsBackOnBreach(t *testing.T) {
	h := newHarness(t)
	_ = h.tick(t, 0)
	h.traffic(10)
	_ = h.tick(t, time.Second)
	if len(h.acts.rolledBack) != 1 || h.acts.promoted != 0 {
		t.Fatalf("rollbacks %v promoted %d", h.acts.rolledBack, h.acts.promoted)
	}
}

func TestReconcilerRollbackHalfSucceededRetries(t *testing.T) {
	h := newHarness(t)
	h.acts.rollbackErrs = []error{errors.New("remove clone failed")}
	_ = h.tick(t, 0)
	h.traffic(10)
	if err := h.tick(t, time.Second); err == nil {
		t.Fatal("first rollback should surface its error")
	}
	if _, ok := h.store.rels["web"]; !ok {
		t.Fatal("release must survive a failed rollback so the next tick retries")
	}
	if err := h.tick(t, time.Second); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if len(h.acts.rolledBack) != 2 {
		t.Fatalf("rollback attempts = %d, want 2", len(h.acts.rolledBack))
	}
	if _, ok := h.store.rels["web"]; ok {
		t.Fatal("release should be gone after the retry")
	}
}

func TestReconcilerPromoteFailureRecordsReasonAndRetriesLater(t *testing.T) {
	h := newHarness(t)
	h.store.rels["web"] = func() store.CanaryRelease {
		r := h.store.rels["web"]
		r.StageIndex, r.Weight = 1, 50
		return r
	}()
	h.acts.promoteErrs = []error{errors.New("deploy refused")}
	_ = h.tick(t, 0)
	h.traffic(0)
	if err := h.tick(t, time.Minute); err == nil {
		t.Fatal("promote error should surface")
	}
	if got := h.store.rels["web"].StatusReason; got != "promote failed: deploy refused" {
		t.Fatalf("status reason = %q", got)
	}
	_ = h.tick(t, time.Second)
	if h.acts.promoted != 1 {
		t.Fatal("must not retry before another interval")
	}
	h.traffic(0)
	_ = h.tick(t, time.Minute)
	if h.acts.promoted != 2 {
		t.Fatalf("promote attempts = %d, want 2", h.acts.promoted)
	}
}

func TestReconcilerAdvanceSaveFailureIsRepeated(t *testing.T) {
	h := newHarness(t)
	_ = h.tick(t, 0)
	h.traffic(0)
	h.store.setErr = errors.New("db busy")
	if err := h.tick(t, time.Minute); err == nil {
		t.Fatal("save failure should surface")
	}
	h.store.setErr = nil
	if err := h.tick(t, time.Second); err != nil {
		t.Fatal(err)
	}
	if got := h.store.rels["web"]; got.StageIndex != 1 {
		t.Fatalf("stage = %d, want 1 after the retry", got.StageIndex)
	}
}

func TestReconcilerIgnoresManualAndPausedAndUnroutedCanaries(t *testing.T) {
	h := newHarness(t)
	h.store.rels["manual"] = store.CanaryRelease{ServiceName: "manual", Weight: 10}
	paused := h.store.rels["web"]
	paused.Weight = 0
	h.store.rels["web"] = paused
	_ = h.tick(t, 0)
	h.traffic(10)
	_ = h.tick(t, time.Hour)
	if len(h.acts.rolledBack) != 0 || h.acts.promoted != 0 {
		t.Fatal("paused or manual canaries must not be acted on")
	}
}

func TestBreachHealthAndAlertSignals(t *testing.T) {
	lim := testLimits()
	lim.MaxHealthFailures, lim.AlertRuleID = 2, "rule-1"
	base := Input{Policy: testPolicy(), Limits: lim}

	if b, _ := Breach(Input{Policy: base.Policy, Limits: lim, HealthFailures: 1}); b {
		t.Fatal("one failure under a limit of two must not breach")
	}
	in := base
	in.HealthFailures = 2
	if b, why := Breach(in); !b || why == "" {
		t.Fatalf("health failures at the limit must breach with a reason, got %v %q", b, why)
	}
	in = base
	in.AlertFiring = true
	if b, _ := Breach(in); !b {
		t.Fatal("a firing alert rule must breach even with no traffic")
	}
	off := base
	off.Limits.AlertRuleID, off.AlertFiring = "", true
	if b, _ := Breach(off); b {
		t.Fatal("no configured rule means the alert signal is ignored")
	}
}

func TestDecideStepPauses(t *testing.T) {
	pol := testPolicy()
	pol.Pauses = []time.Duration{5 * time.Minute, canarypolicy.ManualPause, 0}
	healthy := Input{Policy: pol, Limits: testLimits(), Canary: sample(100, 0, 2), Baseline: sample(900, 0, 2)}

	in := healthy
	in.Elapsed = 2 * time.Minute
	if got := Decide(in); got.Action != Hold {
		t.Fatalf("inside a 5m step pause = %s, want hold", got.Action)
	}
	in.Elapsed = 5 * time.Minute
	if got := Decide(in); got.Action != Advance {
		t.Fatalf("after a 5m step pause = %s, want advance", got.Action)
	}
	in.Stage, in.Elapsed = 1, 24*time.Hour
	if got := Decide(in); got.Action != Hold {
		t.Fatalf("manual pause = %s, want hold however long it waits", got.Action)
	}
	in.Canary = sample(100, 20, 2)
	if got := Decide(in); got.Action != Rollback {
		t.Fatalf("error breach during a manual pause = %s, want rollback", got.Action)
	}
}

func TestParseSteps(t *testing.T) {
	stages, pauses, err := canarypolicy.ParseSteps("10:5m,50:manual,100")
	if err != nil || len(stages) != 3 || stages[1] != 50 || pauses[0] != 5*time.Minute || pauses[1] != canarypolicy.ManualPause || pauses[2] != 0 {
		t.Fatalf("ParseSteps = %v %v %v", stages, pauses, err)
	}
	for _, bad := range []string{"x:5m", "10:soon", "10:500ms"} {
		if _, _, err := canarypolicy.ParseSteps(bad); err == nil {
			t.Errorf("ParseSteps(%q) accepted", bad)
		}
	}
	p := Policy{Stages: []int{10, 50}, Interval: time.Minute, MaxErrorRate: 0.02, MaxP95Ratio: 1.5, Pauses: []time.Duration{0}}
	if p.Validate() == nil {
		t.Fatal("pauses shorter than stages must not validate")
	}
	if got := canarypolicy.PausesFromSecs(canarypolicy.Policy{Pauses: pauses}.PauseSecs()); got[1] != canarypolicy.ManualPause || got[0] != 5*time.Minute {
		t.Fatalf("pause seconds round trip = %v", got)
	}
}

type gatedActions struct {
	*fakeActions
	reason string
}

func (g gatedActions) AdvanceBlocked(context.Context, store.CanaryRelease) string { return g.reason }

func TestReconcilerHoldsWeightWhileAdvanceIsBlocked(t *testing.T) {
	h := newHarness(t)
	h.rec.actions = gatedActions{h.acts, "held: deploy freeze active"}
	_ = h.tick(t, 0)
	h.traffic(0)
	_ = h.tick(t, time.Minute)
	got := h.store.rels["web"]
	if got.Weight != 10 || got.StageIndex != 0 || got.StatusReason != "held: deploy freeze active" {
		t.Fatalf("blocked tick: weight %d stage %d reason %q", got.Weight, got.StageIndex, got.StatusReason)
	}
}

func TestReconcilerHoldKeepsOperatorPauseReason(t *testing.T) {
	h := newHarness(t)
	rel := h.store.rels["web"]
	rel.PauseSecs, rel.StatusReason = []int{store.CanaryManualPause}, "paused by operator"
	h.store.rels["web"] = rel
	h.rec.actions = gatedActions{h.acts, "held: deploy freeze active"}
	h.rec.SetJudge(func(context.Context, Input) Decision { return Decision{Action: Advance} })
	_ = h.tick(t, 0)
	_ = h.tick(t, time.Minute)
	if got := h.store.rels["web"].StatusReason; got != "paused by operator" {
		t.Fatalf("reason %q, want the operator pause kept", got)
	}
}

func TestReconcilerAdvanceKeepsOperatorPause(t *testing.T) {
	h := newHarness(t)
	h.rec.SetJudge(func(context.Context, Input) Decision {
		rel := h.store.rels["web"]
		rel.Weight = 0
		h.store.rels["web"] = rel
		return Decision{Action: Advance}
	})
	_ = h.tick(t, 0)
	_ = h.tick(t, time.Minute)
	if got := h.store.rels["web"]; got.Weight != 0 || got.StageIndex != 0 {
		t.Fatalf("operator pause lost: weight %d stage %d", got.Weight, got.StageIndex)
	}
}

type blockingActions struct {
	*fakeActions
	started, release chan struct{}
}

func (b blockingActions) Promote(context.Context, store.CanaryRelease) error {
	b.started <- struct{}{}
	<-b.release
	return errors.New("snapshot failed")
}

// A promotion that backs up data first must not stall the loop, start twice, or bring back an aborted canary.
func TestReconcilerPromotesOffTheLoop(t *testing.T) {
	h := newHarness(t)
	rel := h.store.rels["web"]
	rel.StageIndex, rel.Weight = 1, 50
	h.store.rels["web"] = rel
	acts := blockingActions{h.acts, make(chan struct{}, 2), make(chan struct{})}
	h.rec.actions = acts
	done := make(chan struct{})
	h.rec.background = func(f func()) { go func() { f(); close(done) }() }
	_ = h.tick(t, 0)
	h.traffic(0)
	for range 2 {
		if err := h.tick(t, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	<-acts.started
	delete(h.store.rels, "web")
	close(acts.release)
	<-done
	if len(acts.started) != 0 {
		t.Fatal("a second promotion started while one was running")
	}
	if _, ok := h.store.rels["web"]; ok {
		t.Fatal("a failed promotion brought back an aborted canary")
	}
}
