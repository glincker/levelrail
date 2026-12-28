package alerting

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func scopeOf(service, database string) PreviewScopeSource {
	return func(context.Context) (PreviewScope, error) {
		return PreviewScope{Services: map[string]bool{service: true}, Databases: map[string]bool{database: true}}, nil
	}
}

func failingScope(context.Context) (PreviewScope, error) {
	return PreviewScope{Services: map[string]bool{"web-pr-1": true}}, errors.New("boom")
}

func TestDefaultCrashloopSkipsPreviews(t *testing.T) {
	now := time.Now()
	loop := Rule{ID: DefaultCrashloopRuleID, ResourceID: DefaultRuleResource, Kind: KindCrashloop, Enabled: true, RestartCountThreshold: 3, RestartWindow: time.Hour}
	named := Rule{ID: "mine", ResourceID: "service:web-pr-1", Kind: KindCrashloop, Enabled: true, RestartCountThreshold: 3, RestartWindow: time.Hour}
	for _, tc := range []struct {
		name        string
		app         string
		scope       PreviewScopeSource
		wantDefault bool
	}{
		{"preview", "web-pr-1", scopeOf("web-pr-1", ""), false},
		{"real app", "web", scopeOf("web-pr-1", ""), true},
		{"lookup error", "web-pr-1", failingScope, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tracker := NewRestartTracker()
			for i := 0; i < 5; i++ {
				tracker.Observe("service:"+tc.app, tc.app+"-c", now.Add(time.Duration(i-5)*time.Minute))
			}
			rules := newFakeRuleStore(loop, named)
			e := newTestEngine(rules, nil, nil, tracker, &spyNotifier{})
			e.SetPreviewScope(tc.scope)
			if err := e.Tick(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := rules.get(loop.ID).Firing; got != tc.wantDefault {
				t.Errorf("default rule firing = %v, want %v", got, tc.wantDefault)
			}
			if got := rules.get(named.ID).Firing; got != (tc.app == "web-pr-1") {
				t.Errorf("named rule firing = %v", got)
			}
		})
	}
}

func TestPreviewFiltersOtherSources(t *testing.T) {
	health := NewAppHealthTracker()
	health.Record("c1", "web-pr-1", true, 3, time.Now())
	health.Record("c2", "web", true, 3, time.Now())
	skip := map[string]bool{"web-pr-1": true}
	if got := (previewFreeHealth{health, skip}).UnhealthyApps(); len(got) != 1 || got[0].Service != "web" {
		t.Errorf("unhealthy apps = %+v", got)
	}

	outcomes := NewDeployOutcomeTracker()
	outcomes.Record(DeployOutcome{AppName: "web-pr-1"}, time.Now())
	outcomes.Record(DeployOutcome{AppName: "web"}, time.Now())
	if got := (previewFreeDeploys{outcomes, skip}).RecentDeployFailures(time.Time{}); len(got) != 1 || got[0].AppName != "web" {
		t.Errorf("deploy failures = %+v", got)
	}

	alerts, err := previewFreeDatabaseAlerts{fakeDBAlertSource{in: []DatabaseAlertInput{{Name: "pr-db"}, {Name: "prod-db"}}}, map[string]bool{"pr-db": true}}.DatabaseAlertInputs(context.Background())
	if err != nil || len(alerts) != 1 || alerts[0].Name != "prod-db" {
		t.Errorf("database inputs = %+v, %v", alerts, err)
	}

	left := withoutDatabases([]store.DesiredDatabase{{Name: "pr-db"}, {Name: "prod-db"}}, map[string]bool{"pr-db": true})
	if len(left) != 1 || left[0].Name != "prod-db" {
		t.Errorf("databases = %+v", left)
	}
}
