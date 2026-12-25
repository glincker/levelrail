package backup

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/mailstorage"
	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/store"
)

var auditNow = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

const auditDest = "this-bucket"

type fakeStorage struct {
	objects   []StoredObject
	uploads   []UnfinishedUpload
	prot      StorageProtection
	deleteErr error
	deleted   []string
}

func (f *fakeStorage) ListObjects(_ context.Context, prefix, _ string, _ int) ([]StoredObject, string, error) {
	var out []StoredObject
	for _, o := range f.objects {
		if strings.HasPrefix(o.Key, prefix) {
			out = append(out, o)
		}
	}
	slices.SortFunc(out, func(a, b StoredObject) int { return strings.Compare(a.Key, b.Key) })
	return out, "", nil
}

func (f *fakeStorage) ListUploads(context.Context, string, int) ([]UnfinishedUpload, bool, error) {
	return f.uploads, false, nil
}

func (f *fakeStorage) OldVersions(context.Context, int) (int, int64, bool, error) {
	return 0, 0, false, nil
}

func (f *fakeStorage) Protection(context.Context) (StorageProtection, error) { return f.prot, nil }

func (f *fakeStorage) Delete(_ context.Context, key string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.deleted = append(f.deleted, key)
	return nil
}

func (f *fakeStorage) DestinationID() string { return auditDest }

type fakeStorageRecords struct {
	referenced bool
	// destination is what the failed delete was recorded for; missing means there is no such record.
	destination string
	missing     bool
}

func (f fakeStorageRecords) BackupKeyReferenced(context.Context, string) (bool, error) {
	return f.referenced, nil
}

func (f fakeStorageRecords) GetBackupTombstone(_ context.Context, targetID, key string) (store.BackupTombstone, bool, error) {
	return store.BackupTombstone{ID: 1, TargetID: targetID, ObjectKey: key, Destination: f.destination}, !f.missing, nil
}

func (f fakeStorageRecords) ResolveBackupTombstone(context.Context, int64) error { return nil }

func auditObject(key string, age time.Duration) StoredObject {
	return StoredObject{Key: key, Size: 10, Modified: auditNow.Add(-age)}
}

var auditLimits = StorageLimits{OrphanMinAge: 48 * time.Hour, MaxObjects: 10000, MaxItems: 100}

func TestBuildStorageReportOnlyOffersFailedDeletes(t *testing.T) {
	t.Parallel()
	old := 100 * time.Hour
	name := func(id string) string { return "pg/pg-20260101T000000Z-" + id + ".dump" }
	live, failed, young, moved, unknown, inUse, copied, failedCopy, foreign := name("a"), name("b"), name("c"), name("d"), name("e"), name("f"), name("g"), name("h"), name("i")
	upload, liveUpload := name("u"), name("v")
	p := &fakeStorage{
		objects: []StoredObject{
			auditObject(live, old), auditObject(failed, old), auditObject(young, time.Hour), auditObject(moved, old), auditObject(unknown, old), auditObject(inUse, old),
			auditObject(copied, old), auditObject(copied+CopyManifestSuffix, old), auditObject(failedCopy, old), auditObject(failedCopy+CopyManifestSuffix, old),
			auditObject(foreign, old), auditObject("photos/cat.jpg", old),
		},
		uploads: []UnfinishedUpload{
			{Key: upload, UploadID: "1", Started: auditNow.Add(-old)},
			{Key: liveUpload, UploadID: "2", Started: auditNow.Add(-old)},
		},
	}
	row := func(target, key, status string) store.BackupObjectRow {
		return store.BackupObjectRow{TargetID: target, Key: key, Kind: store.BackupObjectDatabase, Resource: "pg", Status: status, StartedAt: "2026-01-01T00:00:00Z"}
	}
	stone := func(key, destination string) store.BackupTombstone {
		return store.BackupTombstone{TargetID: "t1", ObjectKey: key, Destination: destination}
	}
	rep, err := BuildStorageReport(context.Background(), p, StorageInputs{
		TargetID: "t1",
		Rows: []store.BackupObjectRow{
			row("t1", live, store.BackupStatusSucceeded), row("t2", inUse, store.BackupStatusSucceeded),
			row("t1", upload, store.BackupStatusFailed), row("t1", liveUpload, store.BackupStatusRunning),
		},
		Tombstones: []store.BackupTombstone{
			stone(failed, auditDest), stone(young, auditDest), stone(moved, "another-bucket"), stone(unknown, ""), stone(inUse, auditDest), stone(failedCopy, auditDest),
		},
	}, auditLimits, auditNow)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, it := range rep.Items {
		got[it.Key] = it.Reason
		if it.Removable != (it.Key == failed) {
			t.Errorf("%s removable = %v (%s)", it.Key, it.Removable, it.Reason)
		}
	}
	want := map[string]string{
		failed: "", young: StorageReasonTooNew, moved: StorageReasonDestinationChanged, unknown: StorageReasonDestinationUnknown,
		inUse: StorageReasonInUse, copied: StorageReasonSecondCopy, failedCopy: StorageReasonSecondCopy, foreign: StorageReasonNoRecord,
		upload: StorageReasonUpload, liveUpload: StorageReasonInUse,
	}
	if !maps.Equal(got, want) {
		t.Errorf("items = %v, want %v", got, want)
	}
}

func TestStorageCleanerRechecksAndNeverClaimsFreedSpace(t *testing.T) {
	t.Parallel()
	key := "pg/pg-20260101T000000Z-b.dump"
	obj := auditObject(key, 100*time.Hour)
	item := StorageItem{ID: "i", Class: StorageClassFailedDelete, Key: key, Bytes: obj.Size, Modified: obj.Modified, Removable: true}
	ours := fakeStorageRecords{destination: auditDest}
	plain := StorageProtection{VersioningKnown: true}
	one := []StoredObject{obj}
	refused := fmt.Errorf("%w: AccessDenied", ErrStorageDeleteRefused)
	cases := []struct {
		name    string
		records fakeStorageRecords
		storage *fakeStorage
		before  error
		status  string
		freed   int64
		deletes int
	}{
		{"removed", ours, &fakeStorage{objects: one, prot: plain}, nil, StorageRemoved, 10, 1},
		{"a row appeared", fakeStorageRecords{destination: auditDest, referenced: true}, &fakeStorage{objects: one, prot: plain}, nil, StorageSkipped, 0, 0},
		{"no failed delete", fakeStorageRecords{missing: true}, &fakeStorage{objects: one, prot: plain}, nil, StorageSkipped, 0, 0},
		{"other bucket", fakeStorageRecords{destination: "another-bucket"}, &fakeStorage{objects: one, prot: plain}, nil, StorageSkipped, 0, 0},
		{"unknown bucket", fakeStorageRecords{}, &fakeStorage{objects: one, prot: plain}, nil, StorageSkipped, 0, 0},
		{"second copy", ours, &fakeStorage{objects: []StoredObject{obj, auditObject(key+CopyManifestSuffix, 100*time.Hour)}, prot: plain}, nil, StorageSkipped, 0, 0},
		{"rewritten", ours, &fakeStorage{objects: []StoredObject{auditObject(key, time.Hour)}, prot: plain}, nil, StorageSkipped, 0, 0},
		{"stopped", ours, &fakeStorage{objects: one, prot: plain}, errors.New("no audit"), StorageSkipped, 0, 0},
		{"versioned", ours, &fakeStorage{objects: one, prot: StorageProtection{VersioningKnown: true, Versioning: StorageVersioningEnabled}}, nil, StorageHidden, 0, 1},
		{"suspended", ours, &fakeStorage{objects: one, prot: StorageProtection{VersioningKnown: true, Versioning: StorageVersioningSuspended}}, nil, StorageRemoved, 0, 1},
		{"refused", ours, &fakeStorage{objects: one, prot: plain, deleteErr: refused}, nil, StorageRefused, 0, 0},
		{"no answer", ours, &fakeStorage{objects: one, prot: plain, deleteErr: errors.New("timeout")}, nil, StorageUncertain, 0, 0},
	}
	for _, tc := range cases {
		c := StorageCleaner{Provider: tc.storage, Records: tc.records, TargetID: "t1", Limits: auditLimits, Protection: tc.storage.prot, Now: auditNow,
			BeforeDelete: func(context.Context, StorageItem) error { return tc.before }}
		out := c.Remove(context.Background(), item)
		if out.Status != tc.status || out.FreedBytes != tc.freed || len(tc.storage.deleted) != tc.deletes {
			t.Errorf("%s: status %q freed %d deletes %d (%s)", tc.name, out.Status, out.FreedBytes, len(tc.storage.deleted), out.Reason)
		}
	}
}

// A key form that is not recognized here would be counted as "other" in the breakdown.
func TestClassifyStorageKeyKnowsEveryWriter(t *testing.T) {
	t.Parallel()
	at := auditNow
	keys := map[string]string{
		"pg/pg-20260101T000000Z-abc.dump.zst.age":                                 StorageKindDatabaseDump,
		volumeObjectKey("web", "data", at, "abcdef", "tar", ""):                   StorageKindVolume,
		"volumes/web/data" + store.ContinuousCopyMarker + "20260101T000000Z-a.db": StorageKindVolume,
		"compose/shop/db/db-20260101T000000Z-run.dump":                            StorageKindCompose,
		"pg/base-20260101T000000Z.tar":                                            StorageKindBaseBackup,
		WALPrefix("pg") + "000000010000000000000001":                              StorageKindLogShipping,
		BinlogPrefix("my") + "bin.000001":                                         StorageKindLogShipping,
		OplogPrefix("mongo", at) + "x.bson":                                       StorageKindLogShipping,
		cpbackup.DataKey("inst", at):                                              StorageKindControlPlane,
		cpbackup.EscrowPrefix + "/inst/x.escrow.age":                              StorageKindControlPlane,
		objectstore.ObjectKey("logs", "service:web", at.UnixNano()):               StorageKindLogArchive,
		mailstorage.BackupKey("mail1", at):                                        StorageKindMail,
		"buckets/assets/a.png":                                                    StorageKindBucketData,
		"build-cache/web/blob":                                                    StorageKindBuildCache,
		resticRepoDir + "/data/ab":                                                StorageKindIncremental,
		DrillObjectPrefix + "1":                                                   StorageKindProbe,
		"random/file.txt":                                                         StorageKindOther,
	}
	for key, want := range keys {
		if got, _ := classifyStorageKey(key); got != want {
			t.Errorf("classify(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestBuildStorageReportNamesMissingBackups(t *testing.T) {
	t.Parallel()
	row := func(id, target, key, status string) store.BackupObjectRow {
		return store.BackupObjectRow{HistoryID: id, TargetID: target, Key: key, Kind: store.BackupObjectDatabase, Resource: "pg", Status: status, StartedAt: "2026-01-01T00:00:00Z"}
	}
	in := StorageInputs{TargetID: "t1", Rows: []store.BackupObjectRow{
		row("present", "t1", "pg/a.dump", store.BackupStatusSucceeded),
		row("gone", "t1", "pg/b.dump", store.BackupStatusSucceeded),
		row("failed", "t1", "pg/c.dump", store.BackupStatusFailed),
		row("elsewhere", "t2", "pg/d.dump", store.BackupStatusSucceeded),
		row("failed-delete", "t1", "pg/e.dump", store.BackupStatusSucceeded),
		row("incremental", "t1", ResticKey("web", "data", "abc"), store.BackupStatusSucceeded),
	}, Tombstones: []store.BackupTombstone{{TargetID: "t1", ObjectKey: "pg/e.dump"}}}
	objects := []StoredObject{auditObject("pg/a.dump", time.Hour), auditObject("pg/z.dump", time.Hour)}
	for name, tc := range map[string]struct {
		limits  StorageLimits
		next    string
		checked bool
		want    []string
	}{
		"complete listing": {limits: auditLimits, checked: true, want: []string{"gone"}},
		"cut off listing":  {limits: StorageLimits{MaxObjects: 1, MaxItems: 100}, next: "more"},
	} {
		p := &pagedStorage{fakeStorage: fakeStorage{objects: objects}, next: tc.next}
		rep, err := BuildStorageReport(context.Background(), p, in, tc.limits, auditNow)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var got []string
		for _, m := range rep.Missing {
			got = append(got, m.HistoryID)
		}
		if rep.MissingChecked != tc.checked || !slices.Equal(got, tc.want) {
			t.Errorf("%s: checked %v, missing %v", name, rep.MissingChecked, got)
		}
	}
}

// pagedStorage says there is another page when next is set.
type pagedStorage struct {
	fakeStorage
	next string
}

func (p *pagedStorage) ListObjects(ctx context.Context, prefix, token string, limit int) ([]StoredObject, string, error) {
	out, _, err := p.fakeStorage.ListObjects(ctx, prefix, token, limit)
	return out, p.next, err
}
