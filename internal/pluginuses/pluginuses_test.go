package pluginuses

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

func emptySources() Sources {
	return Sources{
		Channels:      func(context.Context) ([]alerting.NotificationChannel, error) { return nil, nil },
		Rules:         func(context.Context) ([]alerting.Rule, error) { return nil, nil },
		DeployTargets: func(context.Context) ([]alerting.DeployTarget, error) { return nil, nil },
		Routes:        func(context.Context) ([]store.AlertRoute, error) { return nil, nil },
		OnCall:        func(context.Context) ([]store.OnCallSchedule, error) { return nil, nil },
		DNSChoice:     func(context.Context) (string, error) { return "", nil },
		Servers:       func(context.Context) ([]store.NodeProvision, error) { return nil, nil },
	}
}

func TestFindEachKindOfUse(t *testing.T) {
	src := emptySources()
	src.Channels = func(context.Context) ([]alerting.NotificationChannel, error) {
		return []alerting.NotificationChannel{
			{ID: "chn_1", Name: "Ops", Kind: "plugin:example", NotifyURL: "s3cret-value", Enabled: true},
			{ID: "chn_2", Name: "Other", Kind: "slack"},
		}, nil
	}
	src.Rules = func(context.Context) ([]alerting.Rule, error) {
		return []alerting.Rule{
			{ID: "r1", Name: "cpu", ResourceID: "service:web", ChannelID: "chn_1"},
			{ID: "r2", Name: "inline", ResourceID: "service:api", NotifyKind: "plugin:example", NotifyURL: "s3cret-value"},
		}, nil
	}
	src.DeployTargets = func(context.Context) ([]alerting.DeployTarget, error) {
		return []alerting.DeployTarget{{ID: "d1", ResourceID: "service:web", ChannelID: "chn_1"}}, nil
	}
	src.Routes = func(context.Context) ([]store.AlertRoute, error) {
		return []store.AlertRoute{{ID: "a1", Name: "critical", ChannelID: "chn_1"}}, nil
	}
	src.OnCall = func(context.Context) ([]store.OnCallSchedule, error) {
		return []store.OnCallSchedule{{Name: "primary", DefaultChannelID: "chn_1"}}, nil
	}
	src.DNSChoice = func(context.Context) (string, error) { return "example", nil }
	src.Servers = func(context.Context) ([]store.NodeProvision, error) {
		return []store.NodeProvision{
			{ID: "s1", Name: "edge", Provider: "example", Status: store.NodeProvisionStatusReady},
			{ID: "s2", Name: "gone", Provider: "example", Status: store.NodeProvisionStatusDestroyed},
			{ID: "s3", Name: "released", Provider: "example", Status: store.NodeProvisionStatusFailed, ReleasedAt: time.Now()},
			{ID: "s4", Name: "elsewhere", Provider: "hetzner", Status: store.NodeProvisionStatusReady},
		}, nil
	}

	got := Find(context.Background(), "example", "notification_channel", []string{"Status"}, src)
	if !got.InUse || got.Unused() || !got.DNSProvider || len(got.NotChecked) != 0 {
		t.Fatalf("report = %+v", got)
	}
	if len(got.Channels) != 1 || len(got.Channels[0].Rules) != 1 || !slices.Equal(got.Channels[0].DeployApps, []string{"web"}) ||
		!slices.Equal(got.Channels[0].Routes, []string{"critical"}) || !slices.Equal(got.Channels[0].OnCall, []string{"primary"}) {
		t.Errorf("channels = %+v", got.Channels)
	}
	if len(got.InlineRules) != 1 || got.InlineRules[0].App != "api" {
		t.Errorf("inline rules = %+v", got.InlineRules)
	}
	if len(got.Servers) != 1 || got.Servers[0].ID != "s1" {
		t.Errorf("servers = %+v", got.Servers)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "s3cret-value") {
		t.Errorf("destination leaked: %s", raw)
	}
}

func TestFindUnusedNotCheckedAndBuiltin(t *testing.T) {
	ctx := context.Background()
	if got := Find(ctx, "example", "panel", nil, emptySources()); !got.Unused() {
		t.Errorf("empty = %+v", got)
	}

	failing := emptySources()
	failing.Servers = func(context.Context) ([]store.NodeProvision, error) { return nil, errors.New("down") }
	got := Find(ctx, "example", "cloud_provider", nil, failing)
	if got.Unused() || !slices.Equal(got.NotChecked, []string{SourceServers}) {
		t.Errorf("one source down = %+v", got)
	}

	builtin := emptySources()
	builtin.Servers = func(context.Context) ([]store.NodeProvision, error) {
		return []store.NodeProvision{{ID: "s1", Provider: "hetzner", Status: store.NodeProvisionStatusReady}}, nil
	}
	builtin.BuiltinProvider = func(id string) bool { return id == "hetzner" }
	if got := Find(ctx, "hetzner", "cloud_provider", nil, builtin); len(got.Servers) != 0 {
		t.Errorf("built-in id = %+v", got.Servers)
	}
}
