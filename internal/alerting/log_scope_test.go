package alerting

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

type fakeScope map[string][]telemetry.LogEntry

func (f fakeScope) LogTargets(_ context.Context, _ []string, _ LogSelector) ([]LogTarget, int, error) {
	var out []LogTarget
	for _, name := range []string{"a", "b", "quiet"} {
		out = append(out, LogTarget{Source: LogSourceNode, Label: name, ResourceID: name})
	}
	return out, 0, nil
}

func (f fakeScope) ReadLogTarget(_ context.Context, t LogTarget, _, _ time.Time, _ string, _ int) ([]telemetry.LogEntry, bool, error) {
	return f[t.ResourceID], false, nil
}

func TestEvaluateScopedLogRuleCountsAcrossSourcesAndNamesThem(t *testing.T) {
	now := time.Now().UTC()
	line := func(ago time.Duration) telemetry.LogEntry {
		return telemetry.LogEntry{Timestamp: now.Add(-ago), Message: "I/O error"}
	}
	src := fakeScope{"a": {line(time.Minute)}, "b": {line(2 * time.Minute)}}
	rule := Rule{ID: "r", Kind: KindLogPattern, ResourceID: LogScopeResource, LogRule: &LogRuleConfig{Count: 2, Sources: []string{LogSourceNode}}}
	policy := LogRulePolicy{EvalEvery: time.Minute, MaxWindow: time.Hour, MaxRows: 10, Samples: 5}

	next, res, err := EvaluateScopedLogRule(context.Background(), src, rule, policy, "https://hub.example", now)
	if err != nil {
		t.Fatal(err)
	}
	if !next.Firing || res.Matched != 2 {
		t.Fatalf("firing=%t matched=%d, want firing with 2", next.Firing, res.Matched)
	}
	for _, want := range []string{"lines read from node a, node b", "no lines from node quiet", "https://hub.example/log-search?"} {
		if !strings.Contains(res.Notice, want) {
			t.Errorf("notice %q lacks %q", res.Notice, want)
		}
	}
	if len(res.Samples) != 2 || !strings.HasPrefix(res.Samples[0], "[node b] ") {
		t.Errorf("samples = %q, want source prefixes, oldest first", res.Samples)
	}

	rule.LogRule.Count = 1
	policy.MaxRows = 1
	_, res, err = EvaluateScopedLogRule(context.Background(), src, rule, policy, "", now)
	if err != nil {
		t.Fatal(err)
	}
	if res.Matched != 1 || !res.Truncated {
		t.Errorf("matched=%d truncated=%t, want the row budget to mark it partial", res.Matched, res.Truncated)
	}
}

func TestScopedLogRuleIsNotAnApp(t *testing.T) {
	r := Rule{Kind: KindLogPattern, ResourceID: LogScopeResource}
	if r.App() != "" || !WatchesWholeServer(r) {
		t.Errorf("app=%q wholeServer=%t", r.App(), WatchesWholeServer(r))
	}
}
