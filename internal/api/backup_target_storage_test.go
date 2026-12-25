package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

const (
	storageTestKey  = "pg/pg-20260101T000000Z-h1.dump"
	storageTestKey2 = "pg/pg-20260101T000000Z-h2.dump"
)

type fakeStorageTester struct {
	fakeBackupTargetTester
	db          *store.DB
	destination string
	modified    time.Time
	deleteErr   error
	afterDelete func()
	deleted     []string
}

func (f *fakeStorageTester) StorageProvider(ctx context.Context, id string) (backup.StorageProvider, error) {
	target, err := f.db.GetBackupTarget(ctx, id)
	if err != nil {
		return nil, err
	}
	f.destination = store.BackupDestinationID(target.Endpoint, target.Region, target.Bucket)
	return f, nil
}

func (f *fakeStorageTester) DestinationID() string { return f.destination }

func (f *fakeStorageTester) ListObjects(_ context.Context, prefix, _ string, _ int) ([]backup.StoredObject, string, error) {
	var out []backup.StoredObject
	for _, key := range []string{storageTestKey, storageTestKey2} {
		if strings.HasPrefix(key, prefix) {
			out = append(out, backup.StoredObject{Key: key, Size: 7, Modified: f.modified})
		}
	}
	return out, "", nil
}

func (f *fakeStorageTester) ListUploads(context.Context, string, int) ([]backup.UnfinishedUpload, bool, error) {
	return nil, false, nil
}

func (f *fakeStorageTester) OldVersions(context.Context, int) (int, int64, bool, error) {
	return 0, 0, false, nil
}

func (f *fakeStorageTester) Protection(context.Context) (backup.StorageProtection, error) {
	return backup.StorageProtection{VersioningKnown: true}, nil
}

func (f *fakeStorageTester) Delete(_ context.Context, key string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.deleted = append(f.deleted, key)
	if f.afterDelete != nil {
		f.afterDelete()
	}
	return nil
}

type storageFixture struct {
	t      *testing.T
	rt     *Router
	db     *store.DB
	tester *fakeStorageTester
	cookie *http.Cookie
	target backupTargetResource
	base   string
}

// newStorageFixture has one target with two objects whose deletes failed.
func newStorageFixture(t *testing.T) *storageFixture {
	t.Helper()
	tester := &fakeStorageTester{modified: time.Now().Add(-200 * time.Hour).UTC()}
	rt, db := newTestRouterWithBackupTargetTest(t, &fakeBackupSecretsSetter{}, tester)
	tester.db = db
	f := &storageFixture{t: t, rt: rt, db: db, tester: tester, cookie: loginTestSession(t, rt, db)}
	f.target = createTestBackupTarget(t, rt, f.cookie)
	f.base = "/api/v1/backup-targets/" + f.target.ID + "/storage-check"
	destination := store.BackupDestinationID(f.target.Endpoint, f.target.Region, f.target.Bucket)
	for _, key := range []string{storageTestKey, storageTestKey2} {
		if err := db.AddBackupTombstone(context.Background(), f.target.ID, key, destination, "AccessDenied"); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f *storageFixture) call(method, path, body string) *httptest.ResponseRecorder {
	f.t.Helper()
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(f.t, f.cookie, method, path, body))
	return rec
}

func (f *storageFixture) check() []backup.StorageItem {
	f.t.Helper()
	if rec := f.call(http.MethodPost, f.base, ""); rec.Code != http.StatusAccepted {
		f.t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
	}
	var check storageCheckResource
	for deadline := time.Now().Add(5 * time.Second); check.State != storageCheckDone; {
		if time.Now().After(deadline) {
			f.t.Fatalf("check did not finish, state %q %s", check.State, check.Error)
		}
		time.Sleep(10 * time.Millisecond)
		if err := json.Unmarshal(f.call(http.MethodGet, f.base, "").Body.Bytes(), &check); err != nil {
			f.t.Fatal(err)
		}
	}
	if len(check.Report.Items) != 2 {
		f.t.Fatalf("items = %+v", check.Report.Items)
	}
	return check.Report.Items
}

func (f *storageFixture) body(items []backup.StorageItem, hash, confirm string, dryRun bool) string {
	f.t.Helper()
	req := storageCleanRequest{PlanHash: hash, Confirm: confirm, DryRun: dryRun}
	for _, it := range items {
		req.Items = append(req.Items, it.ID)
	}
	raw, err := json.Marshal(req)
	if err != nil {
		f.t.Fatal(err)
	}
	return string(raw)
}

func (f *storageFixture) planHash(items []backup.StorageItem) string {
	f.t.Helper()
	var plan storageCleanResponse
	rec := f.call(http.MethodPost, f.base+"/clean", f.body(items, "", "", true))
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || plan.PlanHash == "" {
		f.t.Fatalf("plan = %d %s %v", rec.Code, rec.Body.String(), err)
	}
	return plan.PlanHash
}

func (f *storageFixture) clean(items []backup.StorageItem) storageCleanResponse {
	f.t.Helper()
	rec := f.call(http.MethodPost, f.base+"/clean", f.body(items, f.planHash(items), f.target.Name, false))
	var res storageCleanResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
		f.t.Fatalf("clean = %d %s %v", rec.Code, rec.Body.String(), err)
	}
	return res
}

func (f *storageFixture) audited(action string) []store.AuditEntry {
	f.t.Helper()
	entries, err := f.db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{Action: action})
	if err != nil {
		f.t.Fatal(err)
	}
	return entries
}

func TestStorageCheckCleanNeedsShownPlanAndTargetName(t *testing.T) {
	t.Parallel()
	f := newStorageFixture(t)
	items := f.check()
	hash := f.planHash(items)
	for name, body := range map[string]string{
		"stale plan": f.body(items, "x", f.target.Name, false),
		"no confirm": f.body(items, hash, "", false),
	} {
		if rec := f.call(http.MethodPost, f.base+"/clean", body); rec.Code < http.StatusBadRequest {
			t.Errorf("%s: status %d", name, rec.Code)
		}
	}
	if len(f.tester.deleted) != 0 {
		t.Fatalf("deleted before confirmation: %v", f.tester.deleted)
	}
	if res := f.clean(items); len(f.tester.deleted) != 2 || res.FreedBytes != 14 {
		t.Fatalf("result = %+v, deleted %v", res, f.tester.deleted)
	}
	if left, err := f.db.ListBackupTombstonesForTarget(context.Background(), f.target.ID); err != nil || len(left) != 0 {
		t.Errorf("failed deletes left = %+v, %v", left, err)
	}
	intents, outcomes := f.audited(auditActionStorageRemoveIntent), f.audited(auditActionStorageRemoveOutcome)
	if len(intents) != 2 || len(outcomes) != 2 {
		t.Errorf("audit has %d intents and %d outcomes, want 2 and 2", len(intents), len(outcomes))
	}
}

func TestStorageCleanStopsWhenTheSessionIsRevoked(t *testing.T) {
	t.Parallel()
	f := newStorageFixture(t)
	items := f.check()
	f.tester.afterDelete = func() { f.rt.sessions.revoke(f.cookie.Value) }
	res := f.clean(items)
	if len(f.tester.deleted) != 1 {
		t.Fatalf("deleted = %v, want only the first", f.tester.deleted)
	}
	if len(res.Outcomes) != 2 || res.Outcomes[1].Status != backup.StorageSkipped || res.Outcomes[1].Reason != errStorageCallerGone.Error() {
		t.Errorf("outcomes = %+v", res.Outcomes)
	}
	if n := len(f.audited(auditActionStorageRemoveIntent)); n != 1 {
		t.Errorf("intents = %d, want 1", n)
	}
}

func TestStorageCleanRefusesAfterTheTargetMoved(t *testing.T) {
	t.Parallel()
	f := newStorageFixture(t)
	shown := f.check()
	if !shown[0].Removable || !shown[1].Removable {
		t.Fatalf("items = %+v, want both removable before the move", shown)
	}
	if err := f.db.UpdateBackupTarget(context.Background(), f.target.ID, f.target.Name, f.target.Provider, f.target.Endpoint, f.target.Region, "another-bucket"); err != nil {
		t.Fatal(err)
	}
	for _, o := range f.clean(shown).Outcomes {
		if o.Status != backup.StorageSkipped || o.Reason != backup.StorageReasonDestinationChanged {
			t.Errorf("outcome = %+v, want destination_changed", o)
		}
	}
	if len(f.tester.deleted) != 0 {
		t.Fatalf("deleted from the new bucket: %v", f.tester.deleted)
	}
	// Forget the first run, so the cooldown does not refuse a second check.
	f.rt.storageChecks.mu.Lock()
	f.rt.storageChecks.runs = nil
	f.rt.storageChecks.mu.Unlock()
	for _, it := range f.check() {
		if it.Removable || it.Reason != backup.StorageReasonDestinationChanged {
			t.Errorf("item = %+v, want list only", it)
		}
	}
}

type failingStorageAudit struct{ AuditStore }

func (f failingStorageAudit) SaveAuditEntry(ctx context.Context, e store.AuditEntry) error {
	if e.Action == auditActionStorageRemoveIntent {
		return errors.New("disk full")
	}
	return f.AuditStore.SaveAuditEntry(ctx, e)
}

func TestStorageCleanStopsWithoutAnIntentEntry(t *testing.T) {
	t.Parallel()
	f := newStorageFixture(t)
	items := f.check()
	f.rt.auditLog = failingStorageAudit{f.rt.auditLog}
	res := f.clean(items)
	if len(f.tester.deleted) != 0 || len(res.Outcomes) != 1 || res.Outcomes[0].Reason != errStorageNoAudit.Error() {
		t.Fatalf("deleted %v, outcomes %+v, want a stop before the first delete", f.tester.deleted, res.Outcomes)
	}
}

func TestStorageCleanRecordsRefusedAndUnknownOutcomes(t *testing.T) {
	t.Parallel()
	for status, deleteErr := range map[string]error{
		backup.StorageRefused:   backup.ErrStorageDeleteRefused,
		backup.StorageUncertain: errors.New("timeout"),
	} {
		t.Run(status, func(t *testing.T) {
			t.Parallel()
			f := newStorageFixture(t)
			f.tester.deleteErr = deleteErr
			f.clean(f.check())
			entries := f.audited(auditActionStorageRemoveOutcome)
			if len(entries) != 2 || slices.ContainsFunc(entries, func(e store.AuditEntry) bool {
				return e.StatusCode != http.StatusBadGateway || !strings.Contains(e.Detail, `"status":"`+status+`"`)
			}) {
				t.Errorf("outcome entries = %+v", entries)
			}
			if left, err := f.db.ListBackupTombstonesForTarget(context.Background(), f.target.ID); err != nil || len(left) != 2 {
				t.Errorf("failed deletes left = %d, %v, want both kept", len(left), err)
			}
		})
	}
}

// prunedRecords returns a row on the first read that is gone on the second.
type prunedRecords struct {
	storageCheckStore
	reads int
}

func (r *prunedRecords) ListBackupObjectRows(context.Context) ([]store.BackupObjectRow, error) {
	r.reads++
	row := func(id string) store.BackupObjectRow {
		return store.BackupObjectRow{HistoryID: id, TargetID: "t1", Key: "pg/" + id + ".dump", Status: store.BackupStatusSucceeded}
	}
	if r.reads == 1 {
		return []store.BackupObjectRow{row("kept"), row("pruned")}, nil
	}
	return []store.BackupObjectRow{row("kept")}, nil
}

func (r *prunedRecords) ListBackupTombstonesForTarget(context.Context, string) ([]store.BackupTombstone, error) {
	return nil, nil
}

func TestStorageCheckDoesNotReportBackupsPrunedMeanwhile(t *testing.T) {
	t.Parallel()
	report, err := runStorageCheck(context.Background(), &fakeStorageTester{}, &prunedRecords{}, "t1", backup.StorageLimits{MaxObjects: 100, MaxItems: 100})
	if err != nil {
		t.Fatal(err)
	}
	if !report.MissingChecked || len(report.Missing) != 1 || report.Missing[0].HistoryID != "kept" {
		t.Fatalf("checked %v, missing %+v", report.MissingChecked, report.Missing)
	}
}
