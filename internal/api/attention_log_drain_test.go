package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

type fakeDrainHealth map[string]telemetry.DrainHealth

func (f fakeDrainHealth) Health(id string) (telemetry.DrainHealth, bool) {
	h, ok := f[id]
	return h, ok
}

func TestLogDrainAttention_AppearsClearsAndStaysScoped(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	f.rt.runtimeSettings = runtimesettings.New(f.db, func(string) (string, bool) { return "", false })
	disableAttentionCache(t, f.rt)
	for _, app := range []string{appA, appB} {
		drain := &store.LogDrain{Type: store.LogDrainHTTP, Target: "https://logs.example.com/in?token=sekret", Enabled: true}
		if err := f.db.UpdateServiceLogDrain(ctx, app, drain); err != nil {
			t.Fatal(err)
		}
	}
	failing := telemetry.DrainHealth{Failures: 3, DroppedLines: 90, LastError: "the receiver answered 401", LastErrorAt: time.Now()}
	health := fakeDrainHealth{"service:" + appA: failing, "service:" + appB: failing}
	f.rt.SetLogDrainHealth(health)

	get := func(path string) string {
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodGet, path, ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d: %s", path, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}

	body := get("/api/v1/attention/feed")
	if !strings.Contains(body, kindLogDrainFailing+":"+appA) || !strings.Contains(body, "apps log-drain set "+appA) {
		t.Fatalf("item missing: %s", body)
	}
	if !strings.Contains(body, `"/apps/`+appA+`/integrations"`) {
		t.Fatalf("item does not open the drain settings: %s", body)
	}
	if strings.Contains(body, appB) || strings.Contains(body, "sekret") {
		t.Fatalf("other team or secret in feed: %s", body)
	}
	if body := get("/api/v1/apps/" + appA + "/log-drain"); !strings.Contains(body, `"state":"failing"`) {
		t.Fatalf("delivery missing: %s", body)
	}

	health["service:"+appA] = telemetry.DrainHealth{Failures: 2, LastErrorAt: time.Now()}
	if body := get("/api/v1/attention/feed"); strings.Contains(body, kindLogDrainFailing) {
		t.Fatalf("below threshold still listed: %s", body)
	}
	health["service:"+appA] = telemetry.DrainHealth{LastSuccessAt: time.Now()}
	if body := get("/api/v1/apps/" + appA + "/log-drain"); !strings.Contains(body, `"state":"ok"`) || strings.Contains(body, `"fix"`) {
		t.Fatalf("not ok after recovery: %s", body)
	}
	delete(health, "service:"+appA)
	if body := get("/api/v1/apps/" + appA + "/log-drain"); !strings.Contains(body, `"state":"no_data"`) {
		t.Fatalf("want no data after restart: %s", body)
	}
}
