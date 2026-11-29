package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

func seedEnvFeed(t *testing.T) (*Router, *store.DB) {
	t.Helper()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "p", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_prod", ProjectID: "proj_1", Name: "production", Protected: true, CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for _, s := range []store.DesiredService{
		{Name: "guarded", Image: "img:v1", Port: 3000},
		{Name: "loose", Image: "img:v1", Port: 3000},
	} {
		if err := db.SaveDesiredService(ctx, s); err != nil {
			t.Fatal(err)
		}
		if s.Name == "guarded" {
			if err := db.SetServiceEnvironment(ctx, s.Name, "env_prod"); err != nil {
				t.Fatal(err)
			}
		}
		err := db.RecordEnvChanges(ctx, s.Name, "alice@example.com", "api", []store.EnvChange{
			{Key: "DB_URL", Action: store.EnvChangeChanged}, {Key: "API_KEY", Action: store.EnvChangeAdded},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return rt, db
}

func envFeedItems(rt *Router, abilities []string) map[string]attention.Item {
	r := httptest.NewRequest("GET", "/api/v1/attention", nil)
	out := map[string]attention.Item{}
	for _, it := range rt.envChangeAttentionItems(r, abilities, time.Now().Add(time.Minute)) {
		out[it.Subject] = it
	}
	return out
}

func TestEnvChangeAttention_SeverityPerEnvironment(t *testing.T) {
	rt, _ := seedEnvFeed(t)
	got := envFeedItems(rt, []string{AbilityRead, AbilityReadSensitive})
	if len(got) != 2 {
		t.Fatalf("items = %d, want one per app", len(got))
	}
	if got["guarded"].Severity != attention.Warning {
		t.Errorf("protected app severity = %v, want warning", got["guarded"].Severity)
	}
	if got["loose"].Severity != attention.Info {
		t.Errorf("other app severity = %v, want info", got["loose"].Severity)
	}
	if !strings.Contains(got["guarded"].Detail, "API_KEY") || !strings.Contains(got["guarded"].Detail, "alice@example.com") {
		t.Errorf("sensitive caller detail = %q", got["guarded"].Detail)
	}
}

func TestEnvChangeAttention_HidesKeysAndActorsWithoutSensitive(t *testing.T) {
	rt, _ := seedEnvFeed(t)
	got := envFeedItems(rt, []string{AbilityRead})
	for app, it := range got {
		blob, _ := json.Marshal(it)
		for _, leak := range []string{"DB_URL", "API_KEY", "alice"} {
			if strings.Contains(string(blob), leak) {
				t.Errorf("%s item leaks %q: %s", app, leak, blob)
			}
		}
		if it.Detail != "2 keys changed" || it.Params["count"] != "2" {
			t.Errorf("%s detail = %q params = %v, want a count only", app, it.Detail, it.Params)
		}
	}
	if len(envFeedItems(rt, nil)) != 0 {
		t.Error("a caller without read saw the feed")
	}
}

func TestEnvChangeAttention_OffWhenHoursZero(t *testing.T) {
	rt, _ := seedEnvFeed(t)
	if _, err := rt.runtimeSettings.Set(context.Background(), "env.change_feed.hours", json.RawMessage(`0`), "test"); err != nil {
		t.Fatal(err)
	}
	if got := envFeedItems(rt, []string{AbilityRead, AbilityReadSensitive}); len(got) != 0 {
		t.Fatalf("feed not off at 0 hours: %d items", len(got))
	}
}
