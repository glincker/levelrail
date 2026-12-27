package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// quietTelemetry answers like the real store: minute rows every two minutes for a short
// range, hour rows for a long one. peak is the open connections at a time.
type quietTelemetry struct {
	TelemetryQuerier
	peak func(time.Time) float64
}

func (q *quietTelemetry) QueryMetrics(_ context.Context, _, metric string, from, to time.Time) ([]telemetry.Sample, error) {
	step, width := 2*time.Minute, time.Hour
	if to.Sub(from) <= 7*24*time.Hour {
		width = step
	}
	var out []telemetry.Sample
	for at := from.Truncate(width); !at.After(to); at = at.Add(width) {
		if at.Before(from) {
			continue
		}
		s := telemetry.Sample{Timestamp: at, Count: int64(width / step)}
		for t := at; q.peak != nil && metric == telemetry.MetricDBConnTotal && t.Before(at.Add(width)); t = t.Add(step) {
			s.Max = max(s.Max, q.peak(t))
		}
		out = append(out, s)
	}
	return out, nil
}

// connectedAt is one client connected in the given range before now.
func connectedAt(from, to time.Duration) func(time.Time) float64 {
	now := time.Now()
	return func(t time.Time) float64 {
		if t.After(now.Add(-from)) && t.Before(now.Add(-to)) {
			return 1
		}
		return 0
	}
}

// listingRuntime is a Postgres container that answers the logical database query.
type listingRuntime struct {
	docker.Runtime
	out string
}

func (l *listingRuntime) InspectByName(context.Context, string) (*docker.ContainerState, error) {
	return &docker.ContainerState{ID: "c1", Running: true}, nil
}

func (l *listingRuntime) ExecWithInput(context.Context, string, []string, io.Reader) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(l.out)), nil
}

func setLogicalDatabases(rt *Router, out string) {
	rt.execRuntime = func(string) (docker.Runtime, error) { return &listingRuntime{out: out}, nil }
}

func newUnusedDatabaseRouter(t *testing.T) (*Router, *store.DB, *quietTelemetry) {
	t.Helper()
	rt, db := newTestRouter(t)
	q := &quietTelemetry{}
	rt.telemetry = q
	setLogicalDatabases(rt, "objects=0\nend=\n")
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "old", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	execUnusedDB(t, db, `UPDATE desired_databases SET created_at = '2020-01-01T00:00:00Z'`)
	return rt, db, q
}

func execUnusedDB(t *testing.T, db *store.DB, query string) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), query); err != nil {
		t.Fatal(err)
	}
}

func getUnusedDatabases(t *testing.T, rt *Router, cookie *http.Cookie) unusedReportResponse {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/unused-report", ""))
	var got unusedReportResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("unused report = %d, %v: %s", rec.Code, err, rec.Body.String())
	}
	return got
}

func TestUnusedReport_DatabaseListedOnlyWithoutAnyUse(t *testing.T) {
	app := func(s store.DesiredService) func(*testing.T, *store.DB, *quietTelemetry) {
		return func(t *testing.T, db *store.DB, _ *quietTelemetry) {
			s.Name, s.Image, s.Port, s.Replicas = "web", "img:v1", 3000, 1
			if err := db.SaveDesiredService(context.Background(), s); err != nil {
				t.Fatal(err)
			}
		}
	}
	sql := func(query string) func(*testing.T, *store.DB, *quietTelemetry) {
		return func(t *testing.T, db *store.DB, _ *quietTelemetry) { execUnusedDB(t, db, query) }
	}
	for name, tc := range map[string]struct {
		use  func(*testing.T, *store.DB, *quietTelemetry)
		want string
	}{
		"nothing":            {app(store.DesiredService{Env: map[string]string{"URL": "postgres://db-older:5432"}}), ""},
		"linked app":         {app(store.DesiredService{DatabaseEnv: map[string]store.DatabaseEnvRef{"URL": {Database: "old", Field: "url"}}}), "linked_apps"},
		"address in env":     {app(store.DesiredService{Env: map[string]string{"URL": "postgres://u@db-old:5432/x"}}), "linked_apps"},
		"address in command": {app(store.DesiredService{Command: []string{"sh", "-c", "wait\ndb-old"}}), "linked_apps"},
		"stopped app": {func(t *testing.T, db *store.DB, q *quietTelemetry) {
			app(store.DesiredService{Env: map[string]string{"HOST": "db-old"}})(t, db, q)
			execUnusedDB(t, db, `UPDATE desired_services SET suspended = 1`)
		}, "linked_apps"},
		"public port": {sql(`UPDATE desired_databases SET publicly_accessible = 1, public_port = 5555`), "public_access"},
		"scheduled SQL": {sql(`INSERT INTO database_sql_schedules (id, database_name, name, principal_type, principal_id, sql_text, fingerprint, cron, last_due, created_at, updated_at)
			VALUES ('s', 'old', 'n', 'user', 'u', 'select 1', 'f', '* * * * *', 0, '', '')`), "in_use_by_feature"},
		"login": {sql(`INSERT INTO database_access_users (id, database_name, role, kind, preset, created_at) VALUES ('a', 'old', 'bi', 'user', 'read', '')`), "in_use_by_feature"},
		"stack": {sql(`INSERT INTO stacks (id, name, project_id, created_at) VALUES ('st', 'shop', 'p', '');
			INSERT INTO stack_resources (stack_id, kind, key) VALUES ('st', 'Database', 'Database/old')`), "managed_by_stack"},
		"external record": {sql(`INSERT INTO external_databases (name, engine, host, port, created_at, updated_at) VALUES ('x', 'postgres', 'db-old', 5432, '', '')`), "named_elsewhere"},
		"new database":    {sql(`UPDATE desired_databases SET created_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now')`), "too_new"},
		"other engine":    {sql(`UPDATE desired_databases SET engine = 'mysql'`), "connections_not_measured"},
		"already stopped": {sql(`UPDATE desired_databases SET suspended = 1`), "not_running"},
		"open connection": {func(_ *testing.T, _ *store.DB, q *quietTelemetry) {
			q.peak = connectedAt(70*time.Minute, 50*time.Minute)
		}, "connections_seen"},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, q := newUnusedDatabaseRouter(t)
			tc.use(t, db, q)
			got := getUnusedDatabases(t, rt, loginTestSession(t, rt, db))
			if tc.want == "" {
				if len(got.Databases) != 1 || got.Databases[0].PlanID == "" || got.Total != 0 {
					t.Fatalf("report = %+v", got)
				}
				return
			}
			if len(got.Databases) != 0 || len(got.DatabasesKept) != 1 || got.DatabasesKept[0].Uses[0].Code != tc.want {
				t.Fatalf("databases = %+v, kept = %+v, note = %q, want %s", got.Databases, got.DatabasesKept, got.DatabasesNote, tc.want)
			}
		})
	}
}

func TestUnusedSamples_NewestMinuteRowOnTheHourIsNotAnHourBucket(t *testing.T) {
	rt, _, _ := newUnusedDatabaseRouter(t)
	hour := time.Now().UTC().Truncate(time.Hour)
	scan := &unusedDatabaseScan{rt: rt, now: hour.Add(time.Minute)}
	got, err := scan.samples(context.Background(), "old", telemetry.MetricDBConnTotal, hour.Add(-3*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if last := got[len(got)-1]; !last.At.Equal(hour) || last.Width != time.Minute {
		t.Fatalf("newest sample = %+v, want a minute row at %s", last, hour)
	}
}

func TestUnusedReport_HourlyBackupDoesNotHideAClient(t *testing.T) {
	hour := time.Now().UTC().Truncate(time.Hour)
	duringBackup := func(at time.Time) bool { return at.Minute() < 2 }
	for name, tc := range map[string]struct {
		client func(time.Time) bool
		listed bool
	}{
		"only the backups": {func(time.Time) bool { return false }, true},
		"one client over several samples": {func(at time.Time) bool {
			since := at.Sub(hour.Add(-100 * time.Hour))
			return since >= 0 && since < 10*time.Minute
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, q := newUnusedDatabaseRouter(t)
			q.peak = func(at time.Time) float64 {
				if duringBackup(at) || tc.client(at) {
					return 1
				}
				return 0
			}
			ctx := context.Background()
			if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "t1", Name: "s3", Provider: "aws", Bucket: "backups"}); err != nil {
				t.Fatal(err)
			}
			for i := range 31 * 24 {
				id, start := fmt.Sprintf("b%d", i), hour.Add(-time.Duration(i)*time.Hour)
				if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: id, DatabaseName: "old", TargetID: "t1", StartedAt: start.Format(time.RFC3339)}); err != nil {
					t.Fatal(err)
				}
				if err := db.FinishBackupHistory(ctx, id, store.BackupStatusSucceeded, 10, "", "", start.Add(time.Minute).Format(time.RFC3339)); err != nil {
					t.Fatal(err)
				}
			}
			got := getUnusedDatabases(t, rt, loginTestSession(t, rt, db))
			if (len(got.Databases) == 1) != tc.listed || !tc.listed && got.DatabasesKept[0].Uses[0].Code != "connections_seen" {
				t.Fatalf("databases = %+v, kept = %+v", got.Databases, got.DatabasesKept)
			}
		})
	}
}

func TestUnusedReport_KeepsServerWithDataOutsideTheBackup(t *testing.T) {
	for name, tc := range map[string]struct{ out, want string }{
		"another database":          {"db=reports\nobjects=0\nend=\n", "data_outside_backup"},
		"tables in the postgres db": {"objects=3\nend=\n", "data_outside_backup"},
		"cut answer":                {"objects=0\n", "check_failed"},
		"no answer":                 {"", "check_failed"},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, _ := newUnusedDatabaseRouter(t)
			setLogicalDatabases(rt, tc.out)
			got := getUnusedDatabases(t, rt, loginTestSession(t, rt, db))
			if len(got.Databases) != 0 || got.DatabasesKept[0].Uses[0].Code != tc.want {
				t.Fatalf("databases = %+v, kept = %+v", got.Databases, got.DatabasesKept)
			}
		})
	}
}

func TestUnusedDatabases_CallerWithoutFullViewLearnsAndStopsNothing(t *testing.T) {
	rt, db, _ := newUnusedDatabaseRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "hidden", Image: "img:v1", Port: 3000, Replicas: 1,
		DatabaseEnv: map[string]store.DatabaseEnvRef{"URL": {Database: "old", Field: "url"}}}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "part", Name: "part", TokenHash: hashToken("part-tok"), Abilities: []string{AbilityRoot}}); err != nil {
		t.Fatal(err)
	}
	doc := `{"Statement":[{"Effect":"Deny","Action":["*"],"Resource":["app:hidden"]}]}`
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol", Name: "no-hidden", Document: doc}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att", "pol", store.PrincipalTypeToken, "part"); err != nil {
		t.Fatal(err)
	}
	rec := bindingsDo(t, rt, http.MethodGet, "/api/v1/unused-report", "part-tok", "")
	if body := rec.Body.String(); rec.Code != http.StatusOK || !strings.Contains(body, "cannot see every app") || strings.Contains(body, "hidden") || strings.Contains(body, `"old"`) {
		t.Fatalf("report = %d: %s", rec.Code, body)
	}
	rec = bindingsDo(t, rt, http.MethodPost, "/api/v1/databases/old/stop", "part-tok", `{"unused_plan_id":"x","backup_id":"y"}`)
	if rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "hidden") {
		t.Fatalf("stop = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestStopUnusedDatabase_BoundToPlanAndBackup(t *testing.T) {
	recent := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	for name, tc := range map[string]struct {
		change func(*testing.T, *store.DB, *quietTelemetry)
		body   func(plan string) string
		want   int
	}{
		"unchanged":     {nil, nil, http.StatusOK},
		"wrong plan":    {nil, func(string) string { return `{"unused_plan_id":"other","backup_id":"good"}` }, http.StatusConflict},
		"failed backup": {nil, func(p string) string { return `{"unused_plan_id":"` + p + `","backup_id":"bad"}` }, http.StatusConflict},
		"other backup":  {nil, func(p string) string { return `{"unused_plan_id":"` + p + `","backup_id":"foreign"}` }, http.StatusConflict},
		"no backup":     {nil, func(p string) string { return `{"unused_plan_id":"` + p + `"}` }, http.StatusBadRequest},
		"broken body":   {nil, func(string) string { return `{"unused_plan_id":` }, http.StatusBadRequest},
		"client came": {func(_ *testing.T, _ *store.DB, q *quietTelemetry) {
			q.peak = connectedAt(70*time.Minute, 50*time.Minute)
		}, nil, http.StatusConflict},
		"version changed": {func(t *testing.T, db *store.DB, _ *quietTelemetry) {
			execUnusedDB(t, db, `UPDATE desired_databases SET version = '17'`)
		}, nil, http.StatusConflict},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, q := newUnusedDatabaseRouter(t)
			ctx := context.Background()
			if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "t1", Name: "s3", Provider: "aws", Bucket: "backups"}); err != nil {
				t.Fatal(err)
			}
			for id, b := range map[string][2]string{"good": {"old", store.BackupStatusSucceeded}, "bad": {"old", store.BackupStatusFailed}, "foreign": {"main", store.BackupStatusSucceeded}} {
				if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: id, DatabaseName: b[0], TargetID: "t1", StartedAt: recent}); err != nil {
					t.Fatal(err)
				}
				if err := db.FinishBackupHistory(ctx, id, b[1], 10, "", "", recent); err != nil {
					t.Fatal(err)
				}
			}
			cookie := loginTestSession(t, rt, db)
			plan := getUnusedDatabases(t, rt, cookie).Databases[0].PlanID
			if tc.change != nil {
				tc.change(t, db, q)
			}
			body := `{"unused_plan_id":"` + plan + `","backup_id":"good"}`
			if tc.body != nil {
				body = tc.body(plan)
			}
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/old/stop", body))
			d, err := db.GetDesiredDatabase(ctx, "old")
			if err != nil {
				t.Fatal(err)
			}
			if rec.Code != tc.want || d.Suspended != (tc.want == http.StatusOK) {
				t.Fatalf("stop = %d, stopped = %v: %s", rec.Code, d.Suspended, rec.Body.String())
			}
		})
	}
}
