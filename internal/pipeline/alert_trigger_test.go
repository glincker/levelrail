package pipeline

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestAlertTriggerValidate(t *testing.T) {
	doc := func(on string) []byte {
		return []byte("version: 1\nname: heal\non:\n  alert: " + on + "\njobs:\n  a:\n    image: alpine:3\n    steps:\n      - run: echo ok\n")
	}
	for _, tc := range []struct {
		name, on string
		valid    bool
	}{
		{"rules only", "{ rules: [disk] }", true},
		{"with severity", "{ rules: disk, severity: [warning, critical] }", true},
		{"no rules", "{ rules: [] }", false},
		{"missing rules", "{ severity: [critical] }", false},
		{"bad severity", "{ rules: [disk], severity: [loud] }", false},
	} {
		if _, issues := Validate(doc(tc.on)); (len(issues) == 0) != tc.valid {
			t.Errorf("%s: issues = %v, want valid=%v", tc.name, issues, tc.valid)
		}
	}
}

func TestAlertTriggerStarts(t *testing.T) {
	h := newHarness(t, func(string) execResult { return execResult{} })
	now := time.Now().UTC()
	h.e.cfg.Now = func() time.Time { return now }
	h.e.cfg.AlertCooldown = func(context.Context) time.Duration { return time.Minute }
	save := func(id, owner string) {
		_, err := h.db.SavePipeline(context.Background(), store.Pipeline{
			ID: id, AppName: owner, Name: id, Enabled: true, CreatedAt: now, UpdatedAt: now,
			YAML: "version: 1\nname: " + id + "\non:\n  alert: { rules: [disk], severity: [critical] }\njobs:\n  a:\n    image: alpine:3\n    steps:\n      - run: echo ok\n",
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	save("own", "web")
	save("other", "api")
	save("proj", store.ProjectPipelineOwner("p1"))
	save("foreign", store.ProjectPipelineOwner("p2"))
	save("inst", store.InstancePipelineOwner())

	started := func() map[string]int {
		runs, err := h.db.ListActivePipelineRuns(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]int{}
		for _, r := range runs {
			out[r.PipelineID]++
			if a, ok := AlertOf(r); !ok || a.Rule != "disk" || r.TriggerActor != "alert:disk" {
				t.Errorf("run = %+v alert = %+v", r.TriggerActor, a)
			}
		}
		return out
	}
	check := func(step string, want map[string]int) {
		got := started()
		for _, id := range []string{"own", "other", "proj", "foreign", "inst"} {
			if got[id] != want[id] {
				t.Errorf("%s: %s started %d, want %d", step, id, got[id], want[id])
			}
		}
	}
	fired := FiredAlert{RuleID: "r1", Rule: "disk", Severity: "critical", App: "web", ProjectID: "p1"}
	h.e.AlertFired(context.Background(), FiredAlert{RuleID: "r1", Rule: "disk", App: "web", ProjectID: "p1"})
	check("severity filtered", map[string]int{})
	h.e.AlertFired(context.Background(), fired)
	h.e.AlertFired(context.Background(), fired)
	check("app rule with a matching name", map[string]int{"own": 1, "proj": 1})
	now = now.Add(2 * time.Minute)
	h.e.AlertFired(context.Background(), FiredAlert{RuleID: "r2", Rule: "disk", Severity: "critical", Platform: true})
	check("platform rule", map[string]int{"own": 1, "proj": 1, "inst": 1})
	h.e.AlertFired(context.Background(), FiredAlert{RuleID: "r3", Rule: "disk", Severity: "critical", App: "shop", ProjectID: "p3"})
	check("app in another project", map[string]int{"own": 1, "proj": 1, "inst": 1})
}

func TestAlertCooldownFromStoredRun(t *testing.T) {
	h := newHarness(t, func(string) execResult { return execResult{} })
	ctx, now := context.Background(), time.Now().UTC()
	h.e.cfg.Now = func() time.Time { return now }
	if _, err := h.db.SavePipeline(ctx, store.Pipeline{ID: "inst", AppName: store.InstancePipelineOwner(), Name: "inst", Enabled: true, CreatedAt: now, UpdatedAt: now,
		YAML: "version: 1\nname: inst\non:\n  alert: { rules: [disk] }\njobs:\n  a:\n    image: alpine:3\n    steps:\n      - run: echo ok\n"}); err != nil {
		t.Fatal(err)
	}
	// Stands in for a run started before a restart.
	if _, err := h.db.CreatePipelineRun(ctx, store.PipelineRun{ID: "old", PipelineID: "inst", AppName: store.InstancePipelineOwner(),
		TriggerKind: TriggerAlert, TriggerPayload: `{"rule_id":"r1","alert_rule":"disk"}`, CreatedAt: now.Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		runs, err := h.db.ListActivePipelineRuns(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return len(runs)
	}
	fired := FiredAlert{RuleID: "r1", Rule: "disk", Platform: true}
	h.e.AlertFired(ctx, fired)
	if got := count(); got != 1 {
		t.Fatalf("runs inside the cooldown = %d, want 1", got)
	}
	now = now.Add(DefaultAlertCooldown)
	h.e.AlertFired(ctx, fired)
	if got := count(); got != 2 {
		t.Fatalf("runs after the cooldown = %d, want 2", got)
	}
}

func TestAlertValidateRequiredParameter(t *testing.T) {
	doc := func(param string) []byte {
		return []byte("version: 1\nname: heal\non:\n  alert: { rules: [disk] }\nparameters:\n  - " + param + "\njobs:\n  a:\n    image: alpine:3\n    steps:\n      - run: echo ok\n")
	}
	if _, issues := Validate(doc("{ name: target, required: true }")); len(issues) == 0 {
		t.Error("required parameter with no default was accepted")
	}
	if _, issues := Validate(doc("{ name: target, required: true, default: web }")); len(issues) != 0 {
		t.Errorf("required parameter with a default: issues = %v", issues)
	}
}
