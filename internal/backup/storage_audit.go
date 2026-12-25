package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// ErrStorageCheckUnsupported means the target's storage cannot be listed and accounted for.
var ErrStorageCheckUnsupported = errors.New("backup: the storage check works on S3 compatible targets only")

// Classes of a storage item.
const (
	StorageClassUpload       = "upload"
	StorageClassFailedDelete = "failed_delete"
	StorageClassUnknown      = "unknown"
)

// Why an item is listed but not removable.
const (
	StorageReasonNoRecord   = "no_record"
	StorageReasonSecondCopy = "second_copy"
	StorageReasonUpload     = "unfinished_upload"
	StorageReasonTooNew     = "too_new"
	StorageReasonNotListed  = "not_listed"
	StorageReasonInUse      = "in_use"
	// StorageReasonDestinationUnknown is a failed delete with no record of the bucket it was for.
	StorageReasonDestinationUnknown = "destination_unknown"
	StorageReasonDestinationChanged = "destination_changed"
)

// Outcomes of removing one item.
const (
	StorageRemoved = "removed"
	// StorageHidden is a delete on a versioned bucket: the object is gone from view and still charged.
	StorageHidden  = "hidden"
	StorageSkipped = "skipped"
	StorageRefused = "refused"
	// StorageUncertain is a delete whose answer never arrived: the object may or may not be gone.
	StorageUncertain = "unknown"
)

// What a bucket answers about versioning; empty means it never kept versions.
const (
	StorageVersioningEnabled   = "Enabled"
	StorageVersioningSuspended = "Suspended"
)

// ErrStorageDeleteRefused means the provider answered a delete with a refusal, so the object is still there.
var ErrStorageDeleteRefused = errors.New("backup: the provider refused the delete")

const storagePageSize = 1000

const storageResolveTimeout = 10 * time.Second

// StoredObject is one object in the bucket.
type StoredObject struct {
	Key      string
	Size     int64
	Modified time.Time
}

// UnfinishedUpload is a multipart upload that was never completed; its parts are charged.
type UnfinishedUpload struct {
	Key      string
	UploadID string
	Started  time.Time
	Bytes    int64
}

// StorageProtection is what decides whether a delete frees space.
type StorageProtection struct {
	Versioning      string
	VersioningKnown bool
	ObjectLock      bool
}

// Frees is true only when the bucket is known never to have kept versions.
func (p StorageProtection) Frees() bool { return p.VersioningKnown && p.Versioning == "" }

// StorageProvider is the bucket surface the check and cleanup use. It never deletes object versions.
type StorageProvider interface {
	// DestinationID is the store.BackupDestinationID of the storage this provider was opened on.
	DestinationID() string
	ListObjects(ctx context.Context, prefix, token string, limit int) (objects []StoredObject, next string, err error)
	ListUploads(ctx context.Context, prefix string, limit int) (uploads []UnfinishedUpload, partial bool, err error)
	OldVersions(ctx context.Context, limit int) (count int, bytes int64, partial bool, err error)
	Protection(ctx context.Context) (StorageProtection, error)
	Delete(ctx context.Context, key string) error
}

// StorageLimits bounds a check and decides what is old enough to remove.
type StorageLimits struct {
	OrphanMinAge time.Duration
	MaxObjects   int
	MaxItems     int
}

// StorageInputs is what the control plane's own records say.
type StorageInputs struct {
	TargetID   string
	Rows       []store.BackupObjectRow
	Tombstones []store.BackupTombstone
}

// StorageUsage is the space one resource's objects take.
type StorageUsage struct {
	Kind     string `json:"kind"`
	Resource string `json:"resource"`
	Objects  int    `json:"objects"`
	Bytes    int64  `json:"bytes"`
}

// StorageItem is one thing left behind.
type StorageItem struct {
	ID        string    `json:"id"`
	Class     string    `json:"class"`
	Key       string    `json:"key"`
	UploadID  string    `json:"upload_id,omitempty"`
	Bytes     int64     `json:"bytes"`
	Modified  time.Time `json:"modified"`
	Kind      string    `json:"kind"`
	Resource  string    `json:"resource,omitempty"`
	Removable bool      `json:"removable"`
	Reason    string    `json:"reason,omitempty"`
	Error     string    `json:"error,omitempty"`
	Attempts  int       `json:"attempts,omitempty"`
	// Newer than the newest backup on record: it may belong to this server after a restore, import it first.
	Newer bool `json:"newer_than_records,omitempty"`
}

// StorageMonth is the size of the successful backups taken in one month.
type StorageMonth struct {
	Month string `json:"month"`
	Bytes int64  `json:"bytes"`
}

// StorageMissing is a backup recorded as succeeded whose object the storage no longer lists.
type StorageMissing struct {
	HistoryID string `json:"history_id"`
	Key       string `json:"key"`
	Kind      string `json:"kind"`
	Resource  string `json:"resource"`
	Bytes     int64  `json:"bytes"`
	StartedAt string `json:"started_at"`
}

// StorageReport accounts for one target.
type StorageReport struct {
	CheckedAt      time.Time      `json:"checked_at"`
	Partial        bool           `json:"partial"`
	Objects        int            `json:"objects"`
	Bytes          int64          `json:"bytes"`
	Usage          []StorageUsage `json:"usage"`
	Items          []StorageItem  `json:"items"`
	ItemsTruncated bool           `json:"items_truncated"`
	OldVersions    int            `json:"old_versions"`
	OldBytes       int64          `json:"old_version_bytes"`
	Versioning     string         `json:"versioning"`
	VersionsKnown  bool           `json:"versioning_known"`
	ObjectLock     bool           `json:"object_lock"`
	Unsupported    []string       `json:"unsupported"`
	Trend          []StorageMonth `json:"trend"`
	// MissingChecked is false when the object listing was cut off, so an empty Missing proves nothing.
	MissingChecked   bool             `json:"missing_checked"`
	Missing          []StorageMissing `json:"missing"`
	MissingTruncated bool             `json:"missing_truncated"`
}

// missingBackups names succeeded backups on this target with no listed object, newest first.
// An incremental key is a snapshot id inside a shared repository, not an object, so it is left out.
func missingBackups(in StorageInputs, listed map[string]bool, failedDeletes map[string]store.BackupTombstone, limit int) ([]StorageMissing, bool) {
	out := []StorageMissing{}
	for _, r := range in.Rows {
		if r.TargetID != in.TargetID || r.Status != store.BackupStatusSucceeded || listed[r.Key] || strings.HasPrefix(r.Key, resticKeyPrefix) {
			continue
		}
		if _, failing := failedDeletes[r.Key]; failing {
			continue
		}
		out = append(out, StorageMissing{HistoryID: r.HistoryID, Key: r.Key, Kind: r.Kind, Resource: r.Resource, Bytes: r.SizeBytes, StartedAt: r.StartedAt})
	}
	slices.SortStableFunc(out, func(a, b StorageMissing) int { return strings.Compare(b.StartedAt, a.StartedAt) })
	if limit > 0 && len(out) > limit {
		return out[:limit], true
	}
	return out, false
}

// Report sections that a provider may not offer.
const (
	storageSectionUploads  = "uploads"
	storageSectionVersions = "versions"
)

// A section cut off by the time limit is incomplete, not missing from the provider.
func (r *StorageReport) sectionFailed(ctx context.Context, section string) {
	// ref: 1f759195c784
	if ctx.Err() != nil {
		r.Partial = true
		return
	}
	r.Unsupported = append(r.Unsupported, section)
}

func storageItemID(class, key, uploadID string) string {
	sum := sha256.Sum256([]byte(class + "\x00" + key + "\x00" + uploadID))
	return hex.EncodeToString(sum[:12])
}

// StoragePlanHash binds a confirmation to the exact items and sizes and dates the user was shown.
func StoragePlanHash(targetID string, items []StorageItem) string {
	lines := make([]string, 0, len(items))
	for _, it := range items {
		lines = append(lines, fmt.Sprintf("%s|%d|%d", it.ID, it.Bytes, it.Modified.Unix()))
	}
	slices.Sort(lines)
	sum := sha256.Sum256([]byte(targetID + "\n" + strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

type storageRecords struct {
	referenced map[string]bool
	live       map[string]bool
	owner      map[string]store.BackupObjectRow
	newest     time.Time
}

func indexRows(targetID string, rows []store.BackupObjectRow) storageRecords {
	rec := storageRecords{referenced: map[string]bool{}, live: map[string]bool{}, owner: map[string]store.BackupObjectRow{}}
	for _, r := range rows {
		rec.referenced[r.Key] = true
		rec.live[r.Key] = rec.live[r.Key] || r.Status != store.BackupStatusFailed
		rec.owner[r.Key] = r
		if r.Kind == store.BackupObjectCopy {
			rec.referenced[r.Key+CopyManifestSuffix] = true
			rec.owner[r.Key+CopyManifestSuffix] = r
		}
		if at, err := time.Parse(time.RFC3339, r.StartedAt); err == nil && r.TargetID == targetID && at.After(rec.newest) {
			rec.newest = at
		}
	}
	return rec
}

// failedDeleteFacts is what decides whether a recorded failed delete may be repeated.
type failedDeleteFacts struct {
	recorded, current string
	referenced        bool
	secondCopy        bool
	age, minAge       time.Duration
}

// blocked names why the object must stay, empty when the delete may be repeated.
func (f failedDeleteFacts) blocked() string {
	switch {
	case f.referenced:
		return StorageReasonInUse
	case f.recorded == "":
		return StorageReasonDestinationUnknown
	case f.recorded != f.current:
		return StorageReasonDestinationChanged
	case f.secondCopy:
		return StorageReasonSecondCopy
	case f.age < f.minAge:
		return StorageReasonTooNew
	}
	return ""
}

// BuildStorageReport lists the bucket and compares it with the records. A deadline on ctx or a cap
// yields a partial report; it never yields a wider set of removable objects.
func BuildStorageReport(ctx context.Context, p StorageProvider, in StorageInputs, lim StorageLimits, now time.Time) (StorageReport, error) {
	rep := StorageReport{CheckedAt: now.UTC(), Usage: []StorageUsage{}, Items: []StorageItem{}, Unsupported: []string{}, Trend: storageTrend(in), Missing: []StorageMissing{}}
	rec := indexRows(in.TargetID, in.Rows)
	tombs := map[string]store.BackupTombstone{}
	for _, t := range in.Tombstones {
		tombs[t.ObjectKey] = t
	}
	// An error leaves the unknown fields unset, and unknown never counts as freeing space.
	prot, _ := p.Protection(ctx)
	rep.Versioning, rep.VersionsKnown, rep.ObjectLock = prot.Versioning, prot.VersioningKnown, prot.ObjectLock

	usage := map[[2]string]*StorageUsage{}
	seenTombs := map[string]bool{}
	manifests := map[string]bool{}
	listed := map[string]bool{}
	listedAll := false
	var items []StorageItem
	token := ""
	for {
		objs, next, err := p.ListObjects(ctx, "", token, storagePageSize)
		if err != nil {
			if token != "" && ctx.Err() != nil {
				rep.Partial = true
				break
			}
			return StorageReport{}, fmt.Errorf("backup: list stored objects: %w", err)
		}
		for _, o := range objs {
			rep.Objects++
			listed[o.Key] = true
			rep.Bytes += o.Size
			kind, resource := classifyStorageKey(o.Key)
			row, known := rec.owner[o.Key]
			if known {
				resource = row.Resource
			}
			k := [2]string{kind, resource}
			if usage[k] == nil {
				usage[k] = &StorageUsage{Kind: kind, Resource: resource}
			}
			usage[k].Objects++
			usage[k].Bytes += o.Size
			if base, ok := strings.CutSuffix(o.Key, CopyManifestSuffix); ok {
				manifests[base] = true
			}
			it := StorageItem{Key: o.Key, Bytes: o.Size, Modified: o.Modified.UTC(), Kind: kind, Resource: resource}
			t, failing := tombs[o.Key]
			switch {
			case failing:
				seenTombs[o.Key] = true
				it.Class, it.Error, it.Attempts = StorageClassFailedDelete, t.Reason, t.Attempts
			case !rec.referenced[o.Key] && backupShaped(kind):
				it.Class, it.Reason = StorageClassUnknown, StorageReasonNoRecord
				it.Newer = !rec.newest.IsZero() && o.Modified.After(rec.newest)
			default:
				continue
			}
			items = append(items, it)
		}
		if next == "" {
			listedAll = true
			break
		}
		if rep.Objects >= lim.MaxObjects || ctx.Err() != nil {
			rep.Partial = true
			break
		}
		token = next
	}
	// A cut off listing says nothing about what it did not reach.
	if listedAll {
		rep.MissingChecked = true
		rep.Missing, rep.MissingTruncated = missingBackups(in, listed, tombs, lim.MaxItems)
	}
	// Decided after the listing: the manifest that marks a second copy sorts after the copy itself.
	for i := range items {
		it := &items[i]
		if it.Class == StorageClassFailedDelete {
			it.Reason = failedDeleteFacts{
				recorded: tombs[it.Key].Destination, current: p.DestinationID(), referenced: rec.referenced[it.Key],
				secondCopy: manifests[it.Key], age: now.Sub(it.Modified), minAge: lim.OrphanMinAge,
			}.blocked()
			it.Removable = it.Reason == ""
		} else if manifests[it.Key] {
			it.Reason = StorageReasonSecondCopy
		}
	}
	for _, t := range in.Tombstones {
		if !seenTombs[t.ObjectKey] {
			kind, resource := classifyStorageKey(t.ObjectKey)
			items = append(items, StorageItem{Class: StorageClassFailedDelete, Key: t.ObjectKey, Kind: kind, Resource: resource,
				Reason: StorageReasonNotListed, Error: t.Reason, Attempts: t.Attempts})
		}
	}

	items = append(items, uploadItems(ctx, p, rec, lim, &rep)...)
	if n, b, partial, err := p.OldVersions(ctx, lim.MaxObjects); err != nil {
		rep.sectionFailed(ctx, storageSectionVersions)
	} else {
		rep.OldVersions, rep.OldBytes = n, b
		rep.Partial = rep.Partial || partial
	}

	for _, u := range usage {
		rep.Usage = append(rep.Usage, *u)
	}
	slices.SortFunc(rep.Usage, func(a, b StorageUsage) int {
		if a.Bytes != b.Bytes {
			return int(min(max(b.Bytes-a.Bytes, -1), 1))
		}
		return strings.Compare(a.Kind+a.Resource, b.Kind+b.Resource)
	})
	for i := range items {
		items[i].ID = storageItemID(items[i].Class, items[i].Key, items[i].UploadID)
	}
	// Removable first, so a truncated list still shows everything that can be acted on.
	slices.SortStableFunc(items, func(a, b StorageItem) int {
		if a.Removable != b.Removable {
			if a.Removable {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Key, b.Key)
	})
	if lim.MaxItems > 0 && len(items) > lim.MaxItems {
		items, rep.ItemsTruncated = items[:lim.MaxItems], true
	}
	rep.Items = append(rep.Items, items...)
	return rep, nil
}

// uploadItems lists unfinished uploads. None is removable: a restored copy of this database holds the
// same records, so they cannot prove which server is sending the parts.
func uploadItems(ctx context.Context, p StorageProvider, rec storageRecords, lim StorageLimits, rep *StorageReport) []StorageItem {
	uploads, partial, err := p.ListUploads(ctx, "", lim.MaxItems)
	if err != nil {
		rep.sectionFailed(ctx, storageSectionUploads)
		return nil
	}
	rep.Partial = rep.Partial || partial
	out := make([]StorageItem, 0, len(uploads))
	for _, u := range uploads {
		kind, resource := classifyStorageKey(u.Key)
		it := StorageItem{Class: StorageClassUpload, Key: u.Key, UploadID: u.UploadID, Bytes: u.Bytes,
			Modified: u.Started.UTC(), Kind: kind, Resource: resource, Reason: StorageReasonUpload}
		if rec.live[u.Key] {
			it.Reason = StorageReasonInUse
		}
		out = append(out, it)
	}
	return out
}

const storageTrendMonths = 6

func storageTrend(in StorageInputs) []StorageMonth {
	sums := map[string]int64{}
	for _, r := range in.Rows {
		if r.TargetID == in.TargetID && r.Status == store.BackupStatusSucceeded && len(r.StartedAt) >= len("2006-01") {
			sums[r.StartedAt[:len("2006-01")]] += r.SizeBytes
		}
	}
	out := make([]StorageMonth, 0, len(sums))
	for m, b := range sums {
		out = append(out, StorageMonth{Month: m, Bytes: b})
	}
	slices.SortFunc(out, func(a, b StorageMonth) int { return strings.Compare(a.Month, b.Month) })
	return out[max(0, len(out)-storageTrendMonths):]
}

// StorageRecords answers the last-moment questions asked before each removal.
type StorageRecords interface {
	BackupKeyReferenced(ctx context.Context, key string) (bool, error)
	GetBackupTombstone(ctx context.Context, targetID, key string) (store.BackupTombstone, bool, error)
	ResolveBackupTombstone(ctx context.Context, id int64) error
}

// StorageOutcome is what happened to one item.
type StorageOutcome struct {
	ID         string `json:"id"`
	Key        string `json:"key"`
	Class      string `json:"class"`
	Status     string `json:"status"`
	Reason     string `json:"reason,omitempty"`
	FreedBytes int64  `json:"freed_bytes"`
}

// StorageCleaner removes items one by one, rechecking each against the records and the bucket.
type StorageCleaner struct {
	Provider   StorageProvider
	Records    StorageRecords
	TargetID   string
	Limits     StorageLimits
	Protection StorageProtection
	Now        time.Time
	// BeforeDelete runs right before each delete is sent; an error stops that delete.
	BeforeDelete func(ctx context.Context, it StorageItem) error
}

// Remove repeats one failed delete if the object is still exactly what was shown and nothing needs it.
func (c StorageCleaner) Remove(ctx context.Context, it StorageItem) StorageOutcome {
	out := StorageOutcome{ID: it.ID, Key: it.Key, Class: it.Class, Status: StorageSkipped}
	if !it.Removable || it.Class != StorageClassFailedDelete {
		out.Reason = "not removable"
		return out
	}
	stone, found, err := c.Records.GetBackupTombstone(ctx, c.TargetID, it.Key)
	if err != nil {
		out.Reason = err.Error()
		return out
	}
	if !found {
		out.Reason = "the failed delete is no longer on record"
		return out
	}
	objs, _, err := c.Provider.ListObjects(ctx, it.Key, "", 1)
	if err != nil {
		out.Reason = err.Error()
		return out
	}
	if len(objs) == 0 || objs[0].Key != it.Key {
		out.Reason = StorageReasonNotListed
		return out
	}
	if objs[0].Size != it.Bytes || !objs[0].Modified.Equal(it.Modified) {
		out.Reason = "it changed since the check"
		return out
	}
	manifest, _, err := c.Provider.ListObjects(ctx, it.Key+CopyManifestSuffix, "", 1)
	if err != nil {
		out.Reason = err.Error()
		return out
	}
	referenced, err := c.Records.BackupKeyReferenced(ctx, it.Key)
	if err != nil {
		out.Reason = err.Error()
		return out
	}
	out.Reason = failedDeleteFacts{
		recorded: stone.Destination, current: c.Provider.DestinationID(), referenced: referenced,
		secondCopy: len(manifest) > 0, age: c.Now.Sub(objs[0].Modified), minAge: c.Limits.OrphanMinAge,
	}.blocked()
	if out.Reason != "" {
		return out
	}
	if err := c.BeforeDelete(ctx, it); err != nil {
		out.Reason = err.Error()
		return out
	}
	if err := c.Provider.Delete(ctx, it.Key); err != nil {
		out.Status, out.Reason = StorageUncertain, err.Error()
		if errors.Is(err, ErrStorageDeleteRefused) {
			out.Status = StorageRefused
		}
		return out
	}
	switch {
	case c.Protection.Frees():
		out.Status, out.FreedBytes = StorageRemoved, it.Bytes
	case !c.Protection.VersioningKnown:
		out.Status, out.Reason = StorageRemoved, "the provider does not say whether it keeps versions, so freed space is not counted"
	case c.Protection.Versioning == StorageVersioningSuspended:
		out.Status, out.Reason = StorageRemoved, "versioning is suspended, so the delete can be final; older versions may remain and freed space is not counted"
	default:
		out.Status, out.Reason = StorageHidden, "the bucket keeps old versions, so no space is freed until a bucket rule expires them"
	}
	// The object is gone, so its record goes even if the caller has disconnected.
	done, cancel := context.WithTimeout(context.WithoutCancel(ctx), storageResolveTimeout)
	defer cancel()
	if err := c.Records.ResolveBackupTombstone(done, stone.ID); err != nil {
		out.Reason = err.Error()
	}
	return out
}
