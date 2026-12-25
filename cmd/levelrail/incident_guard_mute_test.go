package main

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
)

type failingAlertSource struct{ rules, silences, windows error }

func (f failingAlertSource) ListEnabledRules(context.Context) ([]alerting.Rule, error) {
	return nil, f.rules
}

func (f failingAlertSource) ListActiveSilences(context.Context, time.Time) ([]alerting.Silence, error) {
	return nil, f.silences
}

func (f failingAlertSource) ListMaintenanceWindows(context.Context) ([]alerting.MaintenanceWindow, error) {
	return nil, f.windows
}

func TestIncidentGuardMutedRuleOnReadFailure(t *testing.T) {
	boom := errors.New("boom")
	for name, c := range map[string]struct {
		src  failingAlertSource
		want bool
	}{
		"ok":       {failingAlertSource{}, false},
		"rules":    {failingAlertSource{rules: boom}, true},
		"silences": {failingAlertSource{silences: boom}, true},
		"windows":  {failingAlertSource{windows: boom}, true},
	} {
		g := incidentAlertGuard{Src: c.src, Logger: slog.New(slog.DiscardHandler)}
		if got := g.mutedRule(context.Background(), "r1", time.Now()); got != c.want {
			t.Errorf("%s: muted = %v, want %v", name, got, c.want)
		}
	}
}

type mutedWebSource struct{ rule alerting.Rule }

func (m mutedWebSource) ListEnabledRules(context.Context) ([]alerting.Rule, error) {
	return []alerting.Rule{m.rule}, nil
}

func (mutedWebSource) ListActiveSilences(_ context.Context, now time.Time) ([]alerting.Silence, error) {
	return []alerting.Silence{{ID: "sil_1", Matchers: alerting.SilenceMatcher{Apps: []string{"web"}}, StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour)}}, nil
}

func (mutedWebSource) ListMaintenanceWindows(context.Context) ([]alerting.MaintenanceWindow, error) {
	return nil, nil
}

func TestIncidentGuardAppMuteCoversOnlyTheAppsOwnRules(t *testing.T) {
	for kind, want := range map[alerting.Kind]bool{
		alerting.KindCrashloop:         true,
		alerting.KindDeployFailed:      false,
		alerting.KindVersionSkew:       false,
		alerting.KindDatabaseCrashLoop: false,
	} {
		g := incidentAlertGuard{Src: mutedWebSource{alerting.Rule{ID: "r1", Kind: kind, ResourceID: "service:web", Enabled: true}}, Logger: slog.New(slog.DiscardHandler)}
		if got := g.mutedRule(context.Background(), "r1", time.Now()); got != want {
			t.Errorf("%s: muted = %v, want %v", kind, got, want)
		}
	}
}
