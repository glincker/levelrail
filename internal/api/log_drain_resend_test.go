package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestLogDrainResendRoutes(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	cookie := loginTestSession(t, rt, db)
	created := time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)
	if err := db.SaveApp(ctx, store.App{ID: "web", Name: "web", CreatedAt: created, UpdatedAt: created}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:v1", Port: 8080, AppID: "web"}); err != nil {
		t.Fatal(err)
	}

	var hits atomic.Int64
	receiver := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer receiver.Close()
	drain := &store.LogDrain{Type: store.LogDrainHTTP, Target: receiver.URL + "/in?token=sekret", Enabled: true}
	if err := db.UpdateServiceLogDrain(ctx, "web", drain); err != nil {
		t.Fatal(err)
	}
	logs, err := telemetry.Open(ctx, filepath.Join(t.TempDir(), "telemetry.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logs.Close() })
	at := time.Now().Add(-time.Hour)
	if err := logs.WriteLogBatch(ctx, []telemetry.LogEntry{{ResourceID: "service:web", ContainerID: "c", Stream: "stdout", Timestamp: at, Message: "hello"}}); err != nil {
		t.Fatal(err)
	}
	fwd := telemetry.NewDrainForwarder(telemetry.NewLogBroadcaster(), receiver.Client(), nil, "test")
	rt.SetLogDrainResend(telemetry.NewDrainResender(ctx, fwd, logs, func(context.Context, string) (telemetry.DrainConfig, bool, error) {
		return telemetry.DrainConfig{ResourceID: "service:web", Type: telemetry.DrainSinkHTTP, Target: drain.Target, Enabled: true}, true, nil
	}))

	const path = "/api/v1/apps/web/log-drain/resend"
	body := `"since":"` + at.Add(-time.Minute).Format(time.RFC3339) + `","until":"` + at.Add(time.Minute).Format(time.RFC3339) + `"`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, path, `{`+body+`,"dry_run":true}`))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"lines":1`) {
		t.Fatalf("dry run = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "sekret") || hits.Load() != 0 {
		t.Fatalf("dry run leaked or sent: %s", rec.Body.String())
	}

	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "agent", Name: "agent", TokenHash: hashToken("resend-agent"), Abilities: []string{AbilityRoot}, AgentName: "bot"}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{`+body+`}`))
	req.Header.Set("Authorization", "Bearer resend-agent")
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || hits.Load() != 0 {
		t.Fatalf("agent start = %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, path, `{`+body+`,"plan_id":"stale"}`))
	if rec.Code != http.StatusConflict || hits.Load() != 0 {
		t.Fatalf("stale plan = %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, path, `{"since":"2000-01-01T00:00:00Z","until":"2500-01-01T00:00:00Z","dry_run":true}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("overflowing time = %d %s", rec.Code, rec.Body.String())
	}
}

func TestLogResendSince_ServiceAddedToAnOlderApp(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	old := time.Now().Add(-365 * 24 * time.Hour).UTC().Format(time.RFC3339)
	if err := db.SaveApp(ctx, store.App{ID: "shop", Name: "shop", CreatedAt: old, UpdatedAt: old}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "shop-web", Image: "img:v1", Port: 8080, AppID: "shop"}); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.logResendSince(ctx, "shop-web"); !errors.Is(err, errLogResendNoAge) {
		t.Fatalf("with no deploy attempt: %v", err)
	}
	started := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "a1", ServiceName: "shop-web", Image: "img:v1", Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusFailed, StartedAt: started}); err != nil {
		t.Fatal(err)
	}
	if got, err := rt.logResendSince(ctx, "shop-web"); err != nil || !got.Equal(started) {
		t.Fatalf("since = %v %v, want %v", got, err, started)
	}
}
