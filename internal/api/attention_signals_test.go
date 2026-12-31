package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/loadbalancer"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestWebhookSilentAttention(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "web", RepoURL: "https://github.com/org/web.git", Branch: "main", BuildType: "dockerfile"}); err != nil {
		t.Fatal(err)
	}
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")
	if got := rt.webhookSilentAttentionItems(req, []string{AbilityRead}, time.Now()); got != nil {
		t.Fatalf("raised inside the grace period: %+v", got)
	}
	later := time.Now().Add(48 * time.Hour)
	items := rt.webhookSilentAttentionItems(req, []string{AbilityRead}, later)
	if len(items) != 1 || items[0].Subject != "web" || items[0].Params["url"] == "" {
		t.Fatalf("items = %+v, want one for web with the URL", items)
	}
	if !strings.Contains(items[0].Detail, "no public URL is set") {
		t.Fatalf("detail = %q, want it to say no public URL is set", items[0].Detail)
	}
	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"secret"`) {
		t.Fatalf("item carries a secret field: %s", raw)
	}
	rt.saveWebhookDelivery(ctx, "web", "github", "ping", nil, true, http.StatusOK, nil, "", "")
	if got := rt.webhookSilentAttentionItems(req, []string{AbilityRead}, later); got != nil {
		t.Fatalf("delivery did not clear: %+v", got)
	}
}

func TestLBBackendAttention(t *testing.T) {
	reg := loadbalancer.NewRegistry()
	rt, db, cookie := newLBRouter(t, reg, nil)
	seedWebAppForTest(t, db)
	if err := db.SetServiceLoadBalancer(context.Background(), "web", `{}`); err != nil {
		t.Fatal(err)
	}
	observe := func(running bool) {
		reg.Record(loadbalancer.Observation{Service: "web", ObservedAt: time.Now(), Upstreams: []loadbalancer.UpstreamObservation{
			{Upstream: loadbalancer.Upstream{ID: "web-0", Dial: "10.0.0.2:3000"}, Running: true},
			{Upstream: loadbalancer.Upstream{ID: "web-1", Dial: "10.0.0.3:3000", Replica: 1}, Running: running},
		}})
	}
	req := authedRequest(t, cookie, http.MethodGet, "/api/v1/attention/feed", "")
	observe(false)
	items := rt.lbBackendAttentionItems(req, []string{AbilityRead})
	if len(items) != 1 || !strings.Contains(items[0].Detail, "web-1") || strings.Contains(items[0].Detail, "web-0") {
		t.Fatalf("items = %+v, want web-1 named", items)
	}
	observe(true)
	if got := rt.lbBackendAttentionItems(req, []string{AbilityRead}); got != nil {
		t.Fatalf("recovery did not clear: %+v", got)
	}
}

type memoryTelemetry struct {
	TelemetryQuerier
	used, limit float64
	at          time.Time
}

func (m memoryTelemetry) LatestByMetric(_ context.Context, metric string) ([]telemetry.Sample, error) {
	v := m.used
	if metric == telemetry.MetricDBMemoryMax {
		v = m.limit
	}
	return []telemetry.Sample{{ResourceID: "database:cache", Metric: metric, Timestamp: m.at, Value: v}}, nil
}

func TestRedisMemoryAttention(t *testing.T) {
	rt, db := newTestRouter(t)
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")
	now := time.Now()
	for _, tc := range []struct {
		name        string
		used, limit float64
		age         time.Duration
		want        int
	}{
		{"near limit", 95, 100, 0, 1},
		{"below ratio", 50, 100, 0, 0},
		{"no limit", 95, 0, 0, 0},
		{"stale", 95, 100, time.Hour, 0},
	} {
		rt.telemetry = memoryTelemetry{used: tc.used, limit: tc.limit, at: now.Add(-tc.age)}
		if got := rt.redisMemoryAttentionItems(req, []string{AbilityRead}, now); len(got) != tc.want {
			t.Errorf("%s: items = %+v, want %d", tc.name, got, tc.want)
		}
	}
}
