package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/queueview"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestQueueSeriesCap(t *testing.T) {
	t.Setenv("APP_QUEUE_HISTORY_MAX_SERIES", "2")
	t.Setenv("APP_QUEUE_HISTORY_MAX_ID_BYTES", "20")
	var c queueSeriesCap
	day := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	admit := func(database string, now time.Time, names ...string) string {
		var queues []queueview.Queue
		for _, n := range names {
			queues = append(queues, queueview.Queue{Prefix: "bull", Name: n})
		}
		var got []string
		for _, q := range c.admit(database, queues, now) {
			got = append(got, q.Name)
		}
		return strings.Join(got, ",")
	}
	for _, step := range []struct {
		name, database string
		now            time.Time
		queues         []string
		want           string
	}{
		{"long name is left out", "cache", day, []string{strings.Repeat("x", 30), "a"}, "a"},
		{"full after two", "cache", day, []string{"b", "c"}, "b"},
		{"known queues stay, new ones do not", "cache", day.Add(time.Minute), []string{"d", "a", "b"}, "a,b"},
		{"another database has its own room", "other", day, []string{"d"}, "d"},
		{"a new day starts over", "cache", day.Add(24 * time.Hour), []string{"d", "a", "b"}, "d,a"},
	} {
		if got := admit(step.database, step.now, step.queues...); got != step.want {
			t.Errorf("%s: %q, want %q", step.name, got, step.want)
		}
	}
}

// oldQueueTelemetry holds one reading from an hour ago.
type oldQueueTelemetry struct{ TelemetryQuerier }

func (oldQueueTelemetry) QueryMetrics(_ context.Context, id, metric string, from, to time.Time) ([]telemetry.Sample, error) {
	at := time.Now().Add(-time.Hour)
	if at.Before(from) || at.After(to) {
		return nil, nil
	}
	return []telemetry.Sample{{ResourceID: id, Metric: metric, Timestamp: at, Value: 7}}, nil
}

func TestQueueHistory_LeavesOutADeletedDatabaseOfTheSameName(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		age  time.Duration
		want bool
	}{
		"created after the reading":  {10 * time.Minute, false},
		"created before the reading": {48 * time.Hour, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rt, db := newTestRouter(t)
			ctx := context.Background()
			if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "cache", Engine: store.EngineRedis, Version: "7"}); err != nil {
				t.Fatal(err)
			}
			created := time.Now().UTC().Add(-tt.age).Truncate(time.Second)
			if _, err := db.ExecContext(ctx, `UPDATE desired_databases SET created_at = ? WHERE name = 'cache'`, created.Format(time.RFC3339)); err != nil {
				t.Fatal(err)
			}
			if err := db.SaveDesiredService(ctx, store.DesiredService{
				Name: "web", Image: "web:1", Port: 80,
				DatabaseEnv: map[string]store.DatabaseEnvRef{"REDIS_URL": {Database: "cache", Field: "url"}},
			}); err != nil {
				t.Fatal(err)
			}
			rt.execRuntime = func(string) (docker.Runtime, error) { return &queueRuntime{}, nil }
			rt.telemetry = oldQueueTelemetry{}

			rec := bearerGet(rt, "/api/v1/apps/web/queues/cache/emails/history", seedMatrixToken(t, db, "queues", []string{AbilityRoot}))

			var got queueHistoryResource
			if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != http.StatusOK || err != nil {
				t.Fatalf("history = %d %s (%v)", rec.Code, rec.Body.String(), err)
			}
			if got.From.Before(created) {
				t.Errorf("from = %s, before the database was created at %s", got.From, created)
			}
			if has := len(got.Points) > 0; has != tt.want {
				t.Errorf("points = %d, want any: %v", len(got.Points), tt.want)
			}
		})
	}
}

// The control plane wires a Federator, which cannot write by itself.
func TestQueueHistorySampler_WritesThroughTheLocalFederator(t *testing.T) {
	t.Setenv("APP_QUEUE_HISTORY_INTERVAL", "10ms")
	rt, db := newTestRouter(t)
	ctx, cancel := context.WithCancel(context.Background())
	tdb, err := telemetry.Open(ctx, filepath.Join(t.TempDir(), "telemetry.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tdb.Close() })
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "cache", Engine: store.EngineRedis, Version: "7"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{
		Name: "web", Image: "web:1", Port: 80,
		DatabaseEnv: map[string]store.DatabaseEnvRef{"REDIS_URL": {Database: "cache", Field: "url"}},
	}); err != nil {
		t.Fatal(err)
	}
	rt.execRuntime = func(string) (docker.Runtime, error) { return &queueRuntime{}, nil }
	WithTelemetryQuerier(telemetry.NewLocalFederator(tdb))(rt)
	if _, ok := telemetrySink[autoscaleGaugeSink](rt.telemetry); !ok {
		t.Error("autoscale gauges have no writer")
	}

	done := make(chan error, 1)
	go func() { done <- rt.RunQueueHistorySampler(ctx) }()
	defer func() {
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("sampler returned %v, want context canceled", err)
		}
	}()

	id := queueResourceID("cache", "bull", "emails")
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		got, err := rt.telemetry.QueryMetrics(ctx, id, metricQueueWaiting, time.Now().Add(-time.Minute), time.Now().Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		if len(got) > 0 {
			return
		}
	}
	t.Fatal("no queue sample was recorded")
}
