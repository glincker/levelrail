package alerting

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRuleStatsSince(t *testing.T) {
	db := newTestDB(t)
	ctx, start := context.Background(), time.Now().UTC().Add(-24*time.Hour)
	add := func(rule, event, outcome string, after time.Duration) {
		t.Helper()
		if err := db.RecordHistory(ctx, HistoryEntry{RuleID: rule, RuleName: rule, RuleKind: string(KindThreshold), ResourceID: "service:web", App: "web", Event: event, Outcome: outcome, At: start.Add(after)}); err != nil {
			t.Fatal(err)
		}
	}
	add("noisy", EventFired, OutcomeSent, -time.Hour)
	add("noisy", EventResolved, OutcomeSent, time.Minute)
	add("noisy", EventFired, OutcomeSilenced, 10*time.Minute)
	add("noisy", EventFired, OutcomeSent, 12*time.Minute)
	add("noisy", EventResolved, OutcomeSent, 14*time.Minute)
	add("noisy", EventFlapping, OutcomeSent, 20*time.Minute)
	add("noisy", EventFired, OutcomeSent, 40*time.Minute)
	add("muted", EventFired, OutcomeSilenced, 0)

	stats, err := db.RuleStatsSince(ctx, start)
	if err != nil {
		t.Fatal(err)
	}
	got := stats["noisy"]
	if got.Firings != 3 || got.Flaps != 1 || got.MedianFiring != 4*time.Minute || !got.LastFired.Equal(start.Add(40*time.Minute)) {
		t.Errorf("noisy = %+v, want 3 firings, 1 flap, median 4m", got)
	}
	if got.Outcomes[OutcomeSent] != 3 || got.Outcomes[OutcomeSilenced] != 1 || got.OnlySilenced() {
		t.Errorf("noisy outcomes = %v", got.Outcomes)
	}
	if m := stats["muted"]; m.Firings != 1 || !m.OnlySilenced() || m.MedianFiring != 0 {
		t.Errorf("muted = %+v", m)
	}
}

func TestFiresTooOften(t *testing.T) {
	policy := TuningPolicy{Days: 7, NoisyPerWeek: 10}
	for _, tc := range []struct {
		stats RuleStats
		want  bool
	}{
		{RuleStats{Firings: 9}, false},
		{RuleStats{Firings: 10}, true},
		{RuleStats{Firings: 1, Flaps: 1}, true},
	} {
		if got := policy.FiresTooOften(tc.stats); got != tc.want {
			t.Errorf("FiresTooOften(%+v) = %v, want %v", tc.stats, got, tc.want)
		}
	}
}

func TestFindTuning(t *testing.T) {
	policy := TuningPolicy{Days: 7, NoisyPerWeek: 10, MutedFirings: 3, NoDataMinutes: 60}
	silenced := RuleStats{Firings: 12, Outcomes: map[string]int{OutcomeSilenced: 12}}
	on := baseRule()
	off := on
	off.Enabled = false
	for _, tc := range []struct {
		name  string
		facts TuningFacts
		want  TuningFinding
	}{
		{"fine", TuningFacts{Rule: on, Stats: RuleStats{Firings: 9}}, ""},
		{"off", TuningFacts{Rule: off, TargetGone: true}, ""},
		{"noisy", TuningFacts{Rule: on, Stats: RuleStats{Firings: 10}}, FindingNoisy},
		{"flapping before noisy", TuningFacts{Rule: on, Stats: RuleStats{Firings: 10, Flaps: 1}}, FindingFlapping},
		{"always muted", TuningFacts{Rule: on, Stats: silenced, Muted: true}, FindingAlwaysMuted},
		{"the mute is over", TuningFacts{Rule: on, Stats: silenced}, FindingNoisy},
		{"no data", TuningFacts{Rule: on, NoData: true, NoChannel: true}, FindingNoData},
		{"no channel", TuningFacts{Rule: on, NoChannel: true}, FindingNoChannel},
		{"target gone first", TuningFacts{Rule: on, NoData: true, TargetGone: true}, FindingTargetGone},
	} {
		got := FindTuning(tc.facts, policy)
		if got != tc.want {
			t.Errorf("%s: finding = %q, want %q", tc.name, got, tc.want)
		}
		if (TuningReason(got, tc.facts, policy) == "") != (tc.want == "") {
			t.Errorf("%s: a finding needs a reason and nothing else does", tc.name)
		}
	}
}

func TestSetRuleLimitOnlyWhenUnchanged(t *testing.T) {
	db, ctx := newTestDB(t), context.Background()
	rule := baseRule()
	if err := db.SaveRule(ctx, rule); err != nil {
		t.Fatal(err)
	}
	next := Limit{Threshold: 90, ForDuration: 5 * time.Minute}
	if ok, err := db.SetRuleLimit(ctx, rule.ID, rule.Action, RuleLimit(rule), next); err != nil || !ok {
		t.Fatalf("set = %t, %v, want applied", ok, err)
	}
	if ok, err := db.SetRuleLimit(ctx, rule.ID, rule.Action, RuleLimit(rule), Limit{Threshold: 99}); err != nil || ok {
		t.Fatalf("set with an old limit = %t, %v, want refused", ok, err)
	}
	if got, err := db.GetRule(ctx, rule.ID); err != nil || RuleLimit(*got) != next {
		t.Fatalf("rule = %+v, %v, want %+v", got, err, next)
	}
}

func TestSetRuleLimitRefusesAChangedAction(t *testing.T) {
	db, ctx := newTestDB(t), context.Background()
	rule := baseRule()
	rule.Action = ActionRestartApp
	if err := db.SaveRule(ctx, rule); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.SetRuleLimit(ctx, rule.ID, "", RuleLimit(rule), Limit{Threshold: 99}); err != nil || ok {
		t.Fatalf("set = %t, %v, want refused", ok, err)
	}
}

func TestReplaceRuleOnlyWhenUnchanged(t *testing.T) {
	db, ctx := newTestDB(t), context.Background()
	rule := baseRule()
	if err := db.SaveRule(ctx, rule); err != nil {
		t.Fatal(err)
	}
	load := func() Rule {
		got, err := db.GetRule(ctx, rule.ID)
		if err != nil {
			t.Fatal(err)
		}
		return *got
	}
	prev := load()
	now := time.Now().UTC()
	if err := db.UpdateState(ctx, rule.ID, nil, &now, true, now, nil); err != nil {
		t.Fatal(err)
	}
	next := prev
	next.Threshold = 91
	if ok, err := db.ReplaceRule(ctx, prev, next); err != nil || !ok {
		t.Fatalf("replace after an evaluation = %t, %v, want saved", ok, err)
	}
	next.Threshold = 92
	if ok, err := db.ReplaceRule(ctx, prev, next); err != nil || ok {
		t.Fatalf("replace of a changed rule = %t, %v, want refused", ok, err)
	}
	if got := load(); got.Threshold != 91 || !got.Firing {
		t.Fatalf("rule = %+v, want threshold 91, still firing", got)
	}
	prev = load()
	if err := db.DeleteRule(ctx, rule.ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.ReplaceRule(ctx, prev, next); err != nil || ok {
		t.Fatalf("replace of a deleted rule = %t, %v, want refused", ok, err)
	}
	if _, err := db.GetRule(ctx, rule.ID); !errors.Is(err, ErrRuleNotFound) {
		t.Fatalf("deleted rule came back: %v", err)
	}
}

// wholeServerKinds are the kinds whose evaluator looks at every app, database, server or the platform itself.
var wholeServerKinds = map[Kind]bool{
	KindVersionSkew: true, KindEmailDeliveryFailing: true, KindCleanupFailing: true, KindUPSOnBattery: true,
	KindDeployFailed: true, KindMonitorDown: true, KindMonitorUnknown: true, KindQueryWatch: true,
	KindAdvisoryMatch: true, KindVulnNewCritical: true, KindVolumeUsage: true,
	KindDatabaseCrashLoop: true, KindDatabaseDiskGrowth: true, KindDatabaseConnectionsSaturated: true,
	KindDatabaseBackupMissing: true, KindDatabaseCacheHitLow: true, KindDatabaseLongQueries: true,
	KindChannelFailing: true, KindChannelCatchup: true,
}

func TestEveryKindChoosesAppOrServer(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			if typ, ok := spec.Type.(*ast.Ident); !ok || typ.Name != "Kind" || len(spec.Values) != 1 {
				return true
			}
			lit, ok := spec.Values[0].(*ast.BasicLit)
			if !ok {
				return true
			}
			value, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			seen++
			kind, chosen := Kind(value), 0
			for _, in := range []bool{appKinds[kind], wholeServerKinds[kind], IsPlatformKind(kind), IsDatabaseKind(kind)} {
				if in {
					chosen++
				}
			}
			if chosen != 1 {
				t.Errorf("%s (%s) is in %d groups, want one: does its evaluator read one app or the whole server?", spec.Names[0].Name, value, chosen)
			}
			if got := WatchesWholeServer(Rule{Kind: kind, ResourceID: "service:web"}); got == appKinds[kind] {
				t.Errorf("WatchesWholeServer(%s) = %t", value, got)
			}
			return true
		})
	}
	if seen < len(appKinds)+len(wholeServerKinds) {
		t.Errorf("found %d kinds, fewer than the ones classified", seen)
	}
	if WatchesWholeServer(Rule{Kind: KindBackupFailed, ResourceID: "service:web", BackupDatabaseName: "main"}) {
		t.Error("a rule for one named database must not count as one for the whole server")
	}
}
