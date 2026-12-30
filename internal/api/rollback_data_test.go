package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbschema"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type rollbackDataSeed struct {
	// ages are how long ago each thing happened.
	baseline, removed, checked time.Duration
	suspended                  bool
}

func seedRollbackData(t *testing.T, db *store.DB, s rollbackDataSeed) {
	t.Helper()
	ctx := context.Background()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	stamp := func(age time.Duration) string { return now.Add(-age).Format(time.RFC3339) }
	must(db.SaveDesiredService(ctx, store.DesiredService{
		Name: "web", Image: "web:v2", Port: 80,
		DatabaseEnv: map[string]store.DatabaseEnvRef{"DATABASE_URL": {Database: "pg", Field: "url"}},
	}))
	must(db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg", Engine: store.EnginePostgres, Version: "16"}))
	if s.suspended {
		must(db.UpdateDatabaseSuspended(ctx, "pg", true))
	}
	for _, d := range []struct {
		id  string
		age time.Duration
	}{{"d1", 10 * time.Hour}, {"d2", 5 * time.Hour}} {
		must(db.SaveDeployAttempt(ctx, store.DeployAttempt{
			ID: d.id, ServiceName: "web", Image: "web:" + d.id, Status: store.DeployAttemptStatusRunning,
			Source: store.DeployAttemptSourceImage, StartedAt: now.Add(-d.age),
		}))
		must(db.FinishDeployAttempt(ctx, d.id, store.DeployAttemptStatusSucceeded, now.Add(-d.age+time.Minute), ""))
	}
	change := func(age time.Duration, changes string) {
		_, err := db.ExecContext(ctx, `INSERT INTO database_schema_changes (database_name, at, changes, deploys) VALUES ('pg', ?, ?, '[]')`, stamp(age), changes)
		must(err)
	}
	if s.baseline > 0 {
		change(s.baseline, "[]")
	}
	if s.removed > 0 {
		raw, err := json.Marshal([]dbschema.Change{{Object: dbschema.ObjectColumn, Kind: dbschema.ChangeRemoved, Schema: "public", Table: "zzorders", Name: "zztotal"}})
		must(err)
		change(s.removed, string(raw))
	}
	_, err := db.ExecContext(ctx, `INSERT INTO database_schema_state (database_name, snapshot, checked_at) VALUES ('pg', '{}', ?)`, stamp(s.checked))
	must(err)
}

func TestRollbackData(t *testing.T) {
	t.Parallel()
	const path = "/api/v1/apps/web/deploys/d1/rollback-data"
	tests := []struct {
		name      string
		seed      rollbackDataSeed
		verdict   string
		why       string
		ability   string
		wantNames bool
	}{
		{"removal with full access", rollbackDataSeed{baseline: 11 * time.Hour, removed: 3 * time.Hour, checked: time.Hour}, "breaking", "", AbilityRoot, true},
		{"removal without database read", rollbackDataSeed{baseline: 11 * time.Hour, removed: 3 * time.Hour, checked: time.Hour}, "unknown", rollbackWhyNoAccess, AbilityRead, false},
		{"history starts after the release", rollbackDataSeed{checked: time.Hour}, "unknown", rollbackWhyTooOld, AbilityRoot, false},
		{"read older than the newest deploy", rollbackDataSeed{baseline: 11 * time.Hour, checked: 6 * time.Hour}, "unknown", rollbackWhyStale, AbilityRoot, false},
		{"stopped", rollbackDataSeed{baseline: 11 * time.Hour, checked: time.Hour, suspended: true}, "unknown", rollbackWhyStopped, AbilityRoot, false},
		{"stopped with a recorded removal", rollbackDataSeed{baseline: 11 * time.Hour, removed: 3 * time.Hour, checked: time.Hour, suspended: true}, "breaking", "", AbilityRoot, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rt, db := newTestRouter(t)
			seedRollbackData(t, db, tt.seed)
			token := seedMatrixToken(t, db, "rollback-data", []string{tt.ability})
			reads := 0
			rt.execRuntime = func(string) (docker.Runtime, error) {
				reads++
				return nil, errors.New("no runtime in this test")
			}
			rec := bearerGet(rt, path+"?refresh=true", token)
			var out rollbackDataResource
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Databases) != 1 {
				t.Fatalf("status = %d, body = %s, err = %v", rec.Code, rec.Body.String(), err)
			}
			got := out.Databases[0]
			if out.Verdict != tt.verdict || got.Why != tt.why {
				t.Errorf("verdict = %q why = %q, want %q %q", out.Verdict, got.Why, tt.verdict, tt.why)
			}
			named := strings.Contains(rec.Body.String(), "zzorders") || strings.Contains(rec.Body.String(), "zztotal")
			if named != tt.wantNames {
				t.Errorf("names in body = %v, want %v: %s", named, tt.wantNames, rec.Body.String())
			}
			if reads != 0 {
				t.Errorf("a GET read the database %d times", reads)
			}
			if hidden := tt.ability == AbilityRead; got.DetailsHidden != hidden || (got.Name == "") != hidden {
				t.Errorf("details_hidden = %v name = %q, want hidden %v", got.DetailsHidden, got.Name, hidden)
			}
		})
	}
}

func TestRollbackData_HidesAnUnlinkedDatabase(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	seedRollbackData(t, db, rollbackDataSeed{baseline: 11 * time.Hour, checked: time.Hour})
	if err := db.SavePredeploySnapshot(ctx, store.PredeploySnapshot{
		ID: "s1", App: "web", DeployID: "d2", PriorDeployID: "d1", DatabaseName: "zzold", Engine: store.EnginePostgres,
		Status: store.PredeploySnapshotSucceeded, CreatedAt: time.Now().Add(-5 * time.Hour).UTC().Format(time.RFC3339),
	}); err != nil {
		t.Fatal(err)
	}
	for ability, named := range map[string]bool{AbilityRoot: true, AbilityRead: false} {
		rec := bearerGet(rt, "/api/v1/apps/web/deploys/d1/rollback-data", seedMatrixToken(t, db, "unlinked-"+ability, []string{ability}))
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "zzold") != named {
			t.Errorf("%s: status = %d, want name shown %v: %s", ability, rec.Code, named, rec.Body.String())
		}
	}
}

func TestRefreshRollbackData(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, ability string
		checked       time.Duration
		status, reads int
	}{
		{"reads the database", AbilityRoot, time.Hour, http.StatusOK, 1},
		{"checked a moment ago", AbilityRoot, time.Second, http.StatusOK, 0},
		{"checked before the newest deploy", AbilityRoot, 6 * time.Hour, http.StatusOK, 1},
		{"write without database read", AbilityWrite, time.Hour, http.StatusOK, 0},
		{"read only", AbilityRead, time.Hour, http.StatusForbidden, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rt, db := newTestRouter(t)
			seedRollbackData(t, db, rollbackDataSeed{baseline: 11 * time.Hour, checked: tt.checked})
			reads := 0
			rt.execRuntime = func(string) (docker.Runtime, error) {
				reads++
				return nil, errors.New("no runtime in this test")
			}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/web/deploys/d1/rollback-data/refresh", nil)
			req.Header.Set("Authorization", "Bearer "+seedMatrixToken(t, db, "refresh", []string{tt.ability}))
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, req)
			if rec.Code != tt.status || reads != tt.reads {
				t.Errorf("status = %d reads = %d, want %d %d: %s", rec.Code, reads, tt.status, tt.reads, rec.Body.String())
			}
		})
	}
}

// A refresh that read nothing must not repeat the older verdict as if it were new.
func TestRefreshRollbackData_SaysWhenNothingWasRead(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		busy bool
		why  string
	}{
		"container is not running":    {false, rollbackWhyStopped},
		"another read is in progress": {true, rollbackWhyBusy},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rt, db := newTestRouter(t)
			seedRollbackData(t, db, rollbackDataSeed{baseline: 11 * time.Hour, checked: time.Hour})
			rt.execRuntime = func(string) (docker.Runtime, error) { return maskRuntimeFake{}, nil }
			if tt.busy {
				rt.schemaReads.Store("pg", true)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/web/deploys/d1/rollback-data/refresh", nil)
			req.Header.Set("Authorization", "Bearer "+seedMatrixToken(t, db, "unread", []string{AbilityRoot}))
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, req)
			var out rollbackDataResource
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Databases) != 1 {
				t.Fatalf("status = %d, body = %s, err = %v", rec.Code, rec.Body.String(), err)
			}
			if out.Verdict != dbschema.VerdictUnknown || out.Databases[0].Why != tt.why {
				t.Errorf("verdict = %q why = %q, want unknown %q", out.Verdict, out.Databases[0].Why, tt.why)
			}
		})
	}
}

// Rollback data names tables only for a caller the schema history page also answers.
func TestRollbackData_NamesFollowSchemaHistoryAccess(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		abilities []string
		effect    string
		want      bool
	}{
		"read":                       {[]string{AbilityRead}, "", false},
		"write":                      {[]string{AbilityRead, AbilityWrite}, "", false},
		"read sensitive":             {[]string{AbilityRead, AbilityReadSensitive}, "", true},
		"read with a database grant": {[]string{AbilityRead}, "Allow", true},
		"root with a database deny":  {[]string{AbilityRoot}, "Deny", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rt, db := newTestRouter(t)
			ctx := context.Background()
			seedRollbackData(t, db, rollbackDataSeed{baseline: 11 * time.Hour, removed: 3 * time.Hour, checked: time.Hour})
			token := seedMatrixToken(t, db, "parity", tt.abilities)
			if tt.effect != "" {
				doc := `{"Statement":[{"Effect":"` + tt.effect + `","Action":["db:read"],"Resource":["database:pg"]}]}`
				if err := db.SavePolicy(ctx, store.Policy{ID: "pol_parity", Name: "parity", Document: doc}); err != nil {
					t.Fatal(err)
				}
				if err := db.AttachPolicy(ctx, "att_parity", "pol_parity", store.PrincipalTypeToken, "parity"); err != nil {
					t.Fatal(err)
				}
			}
			history := bearerGet(rt, "/api/v1/databases/pg/schema-history", token)
			data := bearerGet(rt, "/api/v1/apps/web/deploys/d1/rollback-data", token)
			if data.Code != http.StatusOK {
				t.Fatalf("rollback data status = %d: %s", data.Code, data.Body.String())
			}
			named := strings.Contains(data.Body.String(), "zzorders")
			if named != tt.want || (history.Code == http.StatusOK) != tt.want {
				t.Errorf("names shown = %v, schema history status = %d, want access %v", named, history.Code, tt.want)
			}
		})
	}
}
