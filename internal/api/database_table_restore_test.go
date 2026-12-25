package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const tableRestorePath = "/api/v1/databases/main/restore-table"

// tableFactsRuntime answers the plan's two reads: the table facts and the free disk.
type tableFactsRuntime struct {
	docker.Runtime
	facts string
}

func (f *tableFactsRuntime) Exec(_ context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	if strings.Contains(strings.Join(cmd, " "), "df -Pk") {
		return io.NopCloser(strings.NewReader("99999999")), nil
	}
	return io.NopCloser(strings.NewReader(f.facts)), nil
}

type fakeTableRestorer struct {
	BackupProtection
	started []backup.TableRestoreSpec
	live    backup.TableRestoreLive
	done    func(int64, error)
	err     error
}

func (f *fakeTableRestorer) StartTableRestore(_ context.Context, _ string, s backup.TableRestoreSpec, live backup.TableRestoreLive, done func(int64, error)) error {
	if f.err != nil {
		return f.err
	}
	f.started, f.live, f.done = append(f.started, s), live, done
	return nil
}

func TestRestoreDatabaseTable(t *testing.T) {
	t.Setenv("APP_DATA_DIR", "")
	rt, db, _ := newViewerTestRouter(t, store.EnginePostgres)
	live, runner := &tableFactsRuntime{}, &fakeTableRestorer{}
	rt.execRuntime = func(string) (docker.Runtime, error) { return live, nil }
	rt.backupProtection = runner
	seedSucceededBackupForCloneRestore(t, db, "main")
	cookie := loginTestSession(t, rt, db)
	post := func(body string) *httptest.ResponseRecorder {
		return viewerDo(t, rt, cookie, http.MethodPost, tableRestorePath, body)
	}
	facts := func(newExists bool) {
		b, _ := json.Marshal(backup.LiveTableFacts{SchemaExists: true, TableExists: true, NewTableExists: newExists, EstimatedRows: 7})
		live.facts = string(b)
	}

	facts(false)
	rec := post(`{"backup_id":"bkh_1","table":"orders","dry_run":true}`)
	var plan tableRestorePlan
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("dry run = %d %s", rec.Code, rec.Body)
	}
	if !strings.HasPrefix(plan.NewTable, "orders_restored_") || !plan.TableExists || *plan.EstimatedRows != 7 || plan.PlanHash == "" || len(runner.started) != 0 {
		t.Fatalf("plan = %+v, started = %v", plan, runner.started)
	}

	body := func(table, hash, confirm string) string {
		b, _ := json.Marshal(tableRestoreRequest{BackupID: "bkh_1", Table: table, NewTable: plan.NewTable, PlanHash: hash, Confirm: confirm})
		return string(b)
	}
	for name, tc := range map[string]struct {
		body string
		want int
	}{
		"no confirm":      {body("orders", plan.PlanHash, ""), http.StatusBadRequest},
		"no plan":         {body("orders", "", "main"), http.StatusBadRequest},
		"other table":     {body("users", plan.PlanHash, "main"), http.StatusConflict},
		"system schema":   {`{"backup_id":"bkh_1","schema":"pg_catalog","table":"pg_class","dry_run":true}`, http.StatusBadRequest},
		"unknown backup":  {`{"backup_id":"nope","table":"orders","dry_run":true}`, http.StatusNotFound},
		"over the source": {`{"backup_id":"bkh_1","table":"orders","new_table":"orders","dry_run":true}`, http.StatusBadRequest},
	} {
		if rec := post(tc.body); rec.Code != tc.want {
			t.Errorf("%s = %d %s, want %d", name, rec.Code, rec.Body, tc.want)
		}
	}
	facts(true)
	if rec := post(body("orders", plan.PlanHash, "main")); rec.Code != http.StatusConflict {
		t.Errorf("existing new table = %d %s", rec.Code, rec.Body)
	}
	facts(false)
	if len(runner.started) != 0 {
		t.Fatalf("a refused request started %v", runner.started)
	}

	runner.err = backup.ErrDrillCapacity
	if rec := post(body("orders", plan.PlanHash, "main")); rec.Code != http.StatusTooManyRequests {
		t.Errorf("no free slot = %d %s", rec.Code, rec.Body)
	}
	runner.err = nil
	rec = post(body("orders", plan.PlanHash, "main"))
	if rec.Code != http.StatusAccepted || len(runner.started) != 1 || runner.live.Container != "db-main" {
		t.Fatalf("start = %d %s, started = %v", rec.Code, rec.Body, runner.started)
	}
	if rec := post(body("orders", plan.PlanHash, "main")); rec.Code != http.StatusConflict {
		t.Errorf("second run = %d %s", rec.Code, rec.Body)
	}
	if err := runner.live.Recheck(t.Context(), nil); err != nil {
		t.Errorf("unchanged database refused: %v", err)
	}
	if err := runner.live.Recheck(t.Context(), []backup.TableName{{"public", "orders"}}); err != nil {
		t.Errorf("a table without rules was refused: %v", err)
	}
	if err := db.UpdateDatabaseSuspended(t.Context(), "main", true); err != nil {
		t.Fatal(err)
	}
	if err := runner.live.Recheck(t.Context(), nil); err == nil {
		t.Error("a stopped database passed the check before the write")
	}
	runner.done(12, nil)

	rec = viewerDo(t, rt, cookie, http.MethodGet, "/api/v1/databases/main/table-restores", "")
	var rows []tableRestoreResource
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil || len(rows) != 2 || rows[0].Status != store.BackupStatusSucceeded || *rows[0].Rows != 12 || rows[1].Status != store.BackupStatusFailed {
		t.Fatalf("runs = %s, err = %v", rec.Body, err)
	}
	trail, err := db.ListAuditEntries(t.Context(), 50, nil, store.AuditEntryFilter{Action: AuditActionTableRestore})
	if err != nil || len(trail) != 2 {
		t.Fatalf("audit = %+v, err = %v", trail, err)
	}
	for _, e := range trail {
		if e.ActorID == "" || e.ActorID == "unknown" || !strings.Contains(e.Detail, `"table":"public.orders"`) {
			t.Errorf("audit entry = %+v", e)
		}
	}
}

func TestRestoreDatabaseTableRefusals(t *testing.T) {
	rt, db, _ := newViewerTestRouter(t, store.EngineMySQL)
	rt.backupProtection = &fakeTableRestorer{err: errors.New("must not start")}
	seedSucceededBackupForCloneRestore(t, db, "main")
	body := `{"backup_id":"bkh_1","table":"orders","dry_run":true}`
	if rec := viewerDo(t, rt, loginTestSession(t, rt, db), http.MethodPost, tableRestorePath, body); rec.Code != http.StatusBadRequest {
		t.Errorf("mysql = %d %s", rec.Code, rec.Body)
	}
	plain := seedMatrixToken(t, db, "table-writer", []string{AbilityRead, AbilityReadSensitive, AbilityWrite, AbilityWriteSensitive})
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, tableRestorePath, body, plain))
	if rec.Code != http.StatusForbidden {
		t.Errorf("token without root = %d", rec.Code)
	}
}

// brokenMaskingStore cannot read rules.
type brokenMaskingStore struct{ *store.DB }

func (brokenMaskingStore) GetLatestMaskingRuleset(context.Context, string) (store.MaskingRuleset, []store.MaskingRule, bool, error) {
	return store.MaskingRuleset{}, nil, false, errors.New("disk gone")
}

func TestRestoreDatabaseTableMasking(t *testing.T) {
	t.Setenv("APP_DATA_DIR", "")
	rt, db, _ := newViewerTestRouter(t, store.EnginePostgres)
	live, runner := &tableFactsRuntime{}, &fakeTableRestorer{}
	rt.execRuntime = func(string) (docker.Runtime, error) { return live, nil }
	rt.backupProtection = runner
	seedSucceededBackupForCloneRestore(t, db, "main")
	cookie := loginTestSession(t, rt, db)
	facts := func(family ...backup.TableName) {
		b, _ := json.Marshal(backup.LiveTableFacts{SchemaExists: true, TableExists: true, Family: family})
		live.facts = string(b)
	}
	dryRun := func(table string) (int, tableRestorePlan, string) {
		rec := viewerDo(t, rt, cookie, http.MethodPost, tableRestorePath, `{"backup_id":"bkh_1","table":"`+table+`","new_table":"copy","dry_run":true}`)
		var plan tableRestorePlan
		_ = json.Unmarshal(rec.Body.Bytes(), &plan)
		return rec.Code, plan, rec.Body.String()
	}

	facts()
	_, before, _ := dryRun("orders")
	same := rt.sameLiveDatabase(mustDatabase(t, db), "none", false)
	if err := same(t.Context(), nil); err != nil {
		t.Fatalf("no rules: %v", err)
	}
	saveEmailRule(t, db, "main") // public.users.email
	if code, _, body := dryRun("users"); code != http.StatusConflict || !strings.Contains(body, "table_masked") {
		t.Errorf("masked table = %d %s", code, body)
	}
	facts(backup.TableName{"public", "users_2026"}, backup.TableName{"public", "users"})
	if code, _, body := dryRun("users_2026"); code != http.StatusConflict {
		t.Errorf("partition of a masked table = %d %s", code, body)
	}
	facts()
	code, after, body := dryRun("orders")
	if code != http.StatusOK || after.PlanHash == before.PlanHash {
		t.Errorf("unmasked table = %d %s, plan hash kept its value: %v", code, body, after.PlanHash == before.PlanHash)
	}
	if err := same(t.Context(), nil); err == nil {
		t.Error("rules added after the plan did not stop the write")
	}
	if err := rt.sameLiveDatabase(mustDatabase(t, db), "rs1@1", false)(t.Context(), []backup.TableName{{"public", "users"}}); !errors.Is(err, errTableMasked) {
		t.Errorf("a table that is masked in the backup's layout = %v", err)
	}

	// The rule goes away in version 2. It still counts while the table itself is gone.
	if _, err := db.SaveMaskingRuleset(t.Context(), store.MaskingRuleset{ID: "rs2", DatabaseName: "main", CreatedAt: "t"}, nil); err != nil {
		t.Fatal(err)
	}
	if code, _, body := dryRun("users"); code != http.StatusOK {
		t.Errorf("live table without a current rule = %d %s", code, body)
	}
	live.facts = `{"schema_exists":true,"table_exists":false}`
	if code, _, body := dryRun("users"); code != http.StatusConflict || !strings.Contains(body, "table_masked") {
		t.Errorf("dropped table with an earlier rule = %d %s", code, body)
	}
	if code, _, body := dryRun("orders"); code != http.StatusOK {
		t.Errorf("dropped table without any rule = %d %s", code, body)
	}
	users := []backup.TableName{{"public", "users"}}
	if err := rt.sameLiveDatabase(mustDatabase(t, db), "rs2@2", true)(t.Context(), users); !errors.Is(err, errTableMasked) {
		t.Errorf("earlier rule right before the write = %v", err)
	}

	rt.databases = brokenMaskingStore{db}
	if code, _, body := dryRun("orders"); code != http.StatusInternalServerError || strings.Contains(body, "disk gone") {
		t.Errorf("unreadable rules = %d %s", code, body)
	}
}

func mustDatabase(t *testing.T, db *store.DB) store.DesiredDatabase {
	t.Helper()
	d, err := db.GetDesiredDatabase(t.Context(), "main")
	if err != nil {
		t.Fatal(err)
	}
	return *d
}
