package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"mime"
	"net/http"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/bucketmove"
	"github.com/glincker/levelrail/internal/bucketwebhook"
	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spool"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envBucketCopyMaxObjects           = "APP_BUCKET_COPY_MAX_OBJECTS"
	envBucketCopyTimeoutSeconds       = "APP_BUCKET_COPY_TIMEOUT_SECONDS"
	defaultBucketCopyMaxObjects int64 = 10000
	defaultBucketCopyTimeout    int64 = 300
	bucketCopyBodyLimit               = 4 << 10

	bucketCopyWarnMetadata = "metadata_not_copied"
	bucketCopyWarnPublic   = "target_public"

	codeBucketCopyBusy        = "bucket_copy_busy"
	codeBucketCopyPlanChanged = "bucket_copy_plan_changed"

	copyUnsafeKey     = "unsafe_key"
	copyTooLarge      = "too_large"
	copyTotalLimit    = "total_limit"
	copyOverQuota     = "over_quota"
	copySizeMismatch  = "size_mismatch"
	copySourceChanged = "source_changed"
	copyTargetChanged = "target_changed"
	copyNotOverwrite  = "not_overwritten"
	copyChecksum      = "checksum_mismatch"
	copyVerifyFailed  = "verify_failed"
	copyCompareFailed = "compare_failed"
	copyFailed        = "copy_failed"
)

// bucketCopyRunning holds the targets a copy is writing to right now.
var bucketCopyRunning sync.Map

type bucketCopyBusyKey struct {
	rt     *Router
	target string
}

var errBucketCopyTooLarge = errors.New("too many objects for a dashboard copy, use the CLI: storage buckets copy")

type bucketCopyRequest struct {
	To        string `json:"to"`
	DryRun    bool   `json:"dry_run"`
	Overwrite bool   `json:"overwrite"`
	// PlanHash comes from the dry run; a run is refused when the listings moved.
	PlanHash string `json:"plan_hash"`
}

type bucketCopyCounts struct {
	Missing       int `json:"missing"`
	DifferentSize int `json:"different_size"`
	SameSize      int `json:"same_size"`
}

type bucketCopyReport struct {
	Copied       int                `json:"copied"`
	Verified     int                `json:"verified"`
	SizeOnly     int                `json:"size_only"`
	Bytes        int64              `json:"bytes"`
	MissingCount int                `json:"missing_count"`
	DifferCount  int                `json:"different_count"`
	Missing      []bucketmove.Issue `json:"missing"`
	Differ       []bucketmove.Issue `json:"different"`
	TimedOut     bool               `json:"timed_out"`
	Complete     bool               `json:"complete"`
}

type bucketCopyResource struct {
	Plan     bucketCopyCounts  `json:"plan"`
	Report   *bucketCopyReport `json:"report,omitempty"`
	Warnings []string          `json:"warnings"`
	PlanHash string            `json:"plan_hash,omitempty"`
}

// copyBucket is one side of a server side copy, with keys relative to the bucket.
type copyBucket struct {
	rt     *Router
	client *objectstore.Client
	b      store.StorageBucket
	limit  int
	sizes  map[string]int64
	used   int64
	// seen is the last listing; planned and source are set before a run writes.
	seen    map[string]bucketmove.Object
	planned map[string]bucketmove.Object
	source  *copyBucket

	maxObject, maxTotal, written int64
	codes                        map[string]string
	// mu guards sizes, used, written and codes while objects copy in parallel.
	mu sync.Mutex
}

func (c *copyBucket) List(ctx context.Context) (map[string]bucketmove.Object, error) {
	// ref: 4e163e5645b5
	out := map[string]bucketmove.Object{}
	c.sizes, c.used = map[string]int64{}, 0
	token := ""
	for {
		page, err := c.client.List(ctx, c.b.Prefix, token, bucketListLimit)
		if err != nil {
			return nil, err
		}
		for _, o := range page.Objects {
			key := strings.TrimPrefix(o.Key, c.b.Prefix)
			out[key] = bucketmove.Object{Size: o.Size, Modified: o.LastModified}
			c.sizes[key] = o.Size
			c.used += o.Size
		}
		if len(out) > c.limit {
			return nil, errBucketCopyTooLarge
		}
		if token = page.Next; token == "" {
			c.seen = out
			return out, nil
		}
	}
}

// copyKey refuses a key ScopedKey would rewrite, so "/a" never lands on "a".
func copyKey(prefix, key string) (string, error) {
	full, err := objectstore.ScopedKey(prefix, key)
	if err != nil || full != prefix+key {
		return "", errors.New("unsafe object key")
	}
	return full, nil
}

// unchanged reports whether one object is still as the listing saw it.
func (c *copyBucket) unchanged(ctx context.Context, key string, was map[string]bucketmove.Object) (bool, error) {
	// An exact key sorts first among the keys it prefixes.
	page, err := c.client.List(ctx, c.b.Prefix+key, "", 1)
	if err != nil {
		return false, err
	}
	want, had := was[key]
	if len(page.Objects) == 0 || page.Objects[0].Key != c.b.Prefix+key {
		return !had, nil
	}
	got := page.Objects[0]
	return had && got.Size == want.Size && got.LastModified.Equal(want.Modified), nil
}

func (c *copyBucket) Read(ctx context.Context, key string, w io.Writer) error {
	full, err := copyKey(c.b.Prefix, key)
	if err != nil {
		return err
	}
	body, _, err := c.client.Get(ctx, full)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	_, err = io.Copy(w, body)
	return err
}

func (c *copyBucket) refuse(key, code string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.codes[key] = code
	return errors.New(code)
}

// capCode names the cap a put of size bytes would break, or "". Caller holds mu.
func (c *copyBucket) capCode(key string, size int64) string {
	switch {
	case size > c.maxObject:
		return copyTooLarge
	case c.written+size > c.maxTotal:
		return copyTotalLimit
	case c.b.QuotaBytes > 0 && c.used-c.sizes[key]+size > c.b.QuotaBytes:
		return copyOverQuota
	}
	return ""
}

// reserve counts a put against the caps before it happens, so parallel puts
// cannot pass them together. done settles it with whether the put succeeded.
func (c *copyBucket) reserve(key string, size int64) (done func(ok bool), code string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if code := c.capCode(key, size); code != "" {
		return nil, code
	}
	delta := size - c.sizes[key]
	// Space a smaller replacement frees only counts once it is written.
	held := max(delta, 0)
	c.used += held
	c.written += size
	return func(ok bool) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if !ok {
			c.used -= held
			c.written -= size
			return
		}
		c.used += delta - held
		c.sizes[key] = size
	}, ""
}

// Write spools to disk because an S3 put needs a seekable body.
func (c *copyBucket) Write(ctx context.Context, key string, r io.Reader, size int64) error {
	full, err := copyKey(c.b.Prefix, key)
	if err != nil {
		return c.refuse(key, copyUnsafeKey)
	}
	c.mu.Lock()
	code := c.capCode(key, size)
	c.mu.Unlock()
	if code != "" {
		return c.refuse(key, code)
	}
	tmp, err := spool.Create("bucket-copy")
	if err != nil {
		return fmt.Errorf("temp file: %w", err)
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	// One byte past the listed size is enough to tell that the source grew.
	n, err := io.Copy(tmp, io.LimitReader(r, size+1))
	if err != nil {
		return err
	}
	if n != size {
		return c.refuse(key, copySizeMismatch)
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if ok, err := c.source.unchanged(ctx, key, c.source.seen); err != nil {
		return err
	} else if !ok {
		return c.refuse(key, copySourceChanged)
	}
	if ok, err := c.unchanged(ctx, key, c.planned); err != nil {
		return err
	} else if !ok {
		return c.refuse(key, copyTargetChanged)
	}
	done, code := c.reserve(key, size)
	if code != "" {
		return c.refuse(key, code)
	}
	err = c.client.Put(ctx, full, tmp, mime.TypeByExtension(path.Ext(key)), "")
	done(err == nil)
	if err != nil {
		return err
	}
	c.rt.noteConsoleUpload(ctx, c.b, full)
	c.rt.emitBucketEvent(ctx, c.b, bucketwebhook.ObjectCreated, key, size)
	return nil
}

// copyPlanHash binds a plan to its buckets, the target's visibility, the
// overwrite choice and both listings.
func copyPlanHash(from, to store.StorageBucket, overwrite bool, src, dst map[string]bucketmove.Object) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%q %q %t %t\n", from.ID, to.ID, to.Public, overwrite)
	for side, list := range []map[string]bucketmove.Object{src, dst} {
		for _, k := range slices.Sorted(maps.Keys(list)) {
			_, _ = fmt.Fprintf(h, "%d %q %d %d\n", side, k, list[k].Size, list[k].Modified.UnixNano())
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// reasonCodes swaps storage error text for a fixed code and logs the text.
func (rt *Router) reasonCodes(bucketID string, dst *copyBucket, issues []bucketmove.Issue) []bucketmove.Issue {
	out := make([]bucketmove.Issue, 0, min(len(issues), bucketListLimit))
	for _, i := range issues {
		code := dst.codes[i.Key]
		if _, err := copyKey(dst.b.Prefix, i.Key); err != nil {
			code = copyUnsafeKey
		}
		switch {
		case code != "":
		case strings.HasPrefix(i.Reason, "changed in the target"):
			code = copyTargetChanged
		case strings.HasSuffix(i.Reason, "not overwritten"):
			code = copyNotOverwrite
		case strings.HasPrefix(i.Reason, "checksum differs"):
			code = copyChecksum
		case strings.HasPrefix(i.Reason, "copied but could not be read back"):
			code = copyVerifyFailed
		case strings.HasPrefix(i.Reason, "could not be compared"):
			code = copyCompareFailed
		default:
			code = copyFailed
		}
		if len(out) < bucketListLimit {
			rt.logger.Warn("api: bucket copy: object not copied", slog.String("bucket_id", bucketID), slog.String("key", i.Key), slog.String("code", code), slog.String("detail", i.Reason))
			out = append(out, bucketmove.Issue{Key: i.Key, Reason: code})
		}
	}
	return out
}

// loadCopyTarget applies the same team scope as loadBucketFor to a bucket named in a body.
func (rt *Router) loadCopyTarget(w http.ResponseWriter, r *http.Request, d *StorageDeps, id string) (store.StorageBucket, bool) {
	b, err := d.Buckets.GetStorageBucket(r.Context(), id)
	if errors.Is(err, store.ErrStorageBucketNotFound) || (err == nil && b.Purpose == store.StorageBucketPurposeAssets) {
		writeError(w, http.StatusNotFound, "target bucket not found")
		return store.StorageBucket{}, false
	}
	if err != nil {
		rt.internalError(w, "api: get bucket failed", err)
		return store.StorageBucket{}, false
	}
	apps, err := rt.bucketAppRefs(r.Context(), d, b.ID)
	if err != nil {
		rt.internalError(w, "api: get bucket bindings failed", err)
		return store.StorageBucket{}, false
	}
	allowed, err := rt.bucketAllowed(r, apps, AbilityWrite)
	if err != nil {
		rt.internalError(w, "api: bucket scope check failed", err)
		return store.StorageBucket{}, false
	}
	if !allowed {
		writeError(w, http.StatusNotFound, "target bucket not found")
		return store.StorageBucket{}, false
	}
	return b, true
}

// handleCopyStorageBucket handles POST /api/v1/storage/buckets/{id}/copy: it
// plans or runs a copy into another bucket. Sending it again resumes.
func (rt *Router) handleCopyStorageBucket(w http.ResponseWriter, r *http.Request) {
	// The route names no app, so the per app agent limits never see it.
	if agent, err := rt.callerAgentToken(r); err != nil || agent != nil || rt.callerIsAgent(r) || agentNameFrom(r.Context()) != "" {
		writeError(w, http.StatusForbidden, "agent tokens cannot copy buckets, ask a person to do it")
		return
	}
	d, from, ok := rt.loadBucketFor(w, r, AbilityReadSensitive)
	if !ok {
		return
	}
	req, ok := decodeJSON[bucketCopyRequest](w, r, bucketCopyBodyLimit, decodeStrict())
	if !ok {
		return
	}
	to, ok := rt.loadCopyTarget(w, r, d, req.To)
	if !ok {
		return
	}
	if to.ID == from.ID || (to.TargetID == from.TargetID && to.Prefix == from.Prefix && to.BackendBucket == from.BackendBucket) {
		writeError(w, http.StatusBadRequest, "source and target are the same storage")
		return
	}

	if !req.DryRun {
		busy := bucketCopyBusyKey{rt, to.ID}
		if _, running := bucketCopyRunning.LoadOrStore(busy, true); running {
			writeCodedError(w, http.StatusConflict, codeBucketCopyBusy, "a copy into this bucket is already running")
			return
		}
		defer bucketCopyRunning.Delete(busy)
	}

	settings := rt.runtimeSettings
	if settings == nil {
		settings = runtimesettings.New(nil, os.LookupEnv)
	}
	timeout := time.Duration(envPositiveInt64(envBucketCopyTimeoutSeconds, defaultBucketCopyTimeout)) * time.Second
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	limit := int(envPositiveInt64(envBucketCopyMaxObjects, defaultBucketCopyMaxObjects))
	sides := make([]*copyBucket, 0, 2)
	for _, b := range []store.StorageBucket{from, to} {
		client, ok := rt.bucketClient(ctx, w, d, b)
		if !ok {
			return
		}
		sides = append(sides, &copyBucket{rt: rt, client: client, b: b, limit: limit})
	}
	src, dst := sides[0], sides[1]
	dst.source, dst.codes = src, map[string]string{}
	dst.maxObject = int64(settings.Limit(r.Context(), runtimesettings.KeyBucketCopyMaxObjectBytes))
	dst.maxTotal = int64(settings.Limit(r.Context(), runtimesettings.KeyBucketCopyMaxTotalBytes))

	plan, err := bucketmove.MakePlan(ctx, src, dst)
	switch {
	case errors.Is(err, errBucketCopyTooLarge):
		writeError(w, http.StatusConflict, errBucketCopyTooLarge.Error()+" (limit "+strconv.Itoa(limit)+")")
		return
	case err != nil:
		rt.internalError(w, "api: bucket copy: plan failed", err, slog.String("bucket_id", from.ID))
		return
	}
	res := bucketCopyResource{
		Plan:     bucketCopyCounts{Missing: len(plan.Missing), DifferentSize: len(plan.DiffSize), SameSize: len(plan.SameSize)},
		Warnings: []string{bucketCopyWarnMetadata},
	}
	if to.Public && !from.Public {
		res.Warnings = append(res.Warnings, bucketCopyWarnPublic)
	}
	hash := copyPlanHash(from, to, req.Overwrite, src.seen, dst.seen)
	if req.DryRun {
		res.PlanHash = hash
		writeJSON(w, http.StatusOK, res)
		return
	}
	if req.PlanHash != hash {
		writeCodedError(w, http.StatusPreconditionFailed, codeBucketCopyPlanChanged, "the buckets changed since the plan, or no plan was made: show the plan again")
		return
	}
	dst.planned = dst.seen
	report, err := bucketmove.Run(ctx, src, dst, plan, bucketmove.Options{
		Overwrite: req.Overwrite, MaxCompareBytes: dst.maxTotal,
		Workers: settings.Limit(r.Context(), runtimesettings.KeyBucketCopyWorkers),
	})
	timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)
	detail := map[string]string{
		"bucket_id": from.ID, "name": from.Name, "target_bucket_id": to.ID,
		"copied": strconv.Itoa(len(report.Copied)), "overwrite": strconv.FormatBool(req.Overwrite),
	}
	if err != nil && !timedOut {
		rt.auditStorage(r, "storage_bucket.copy_failed", http.StatusBadGateway, detail)
		rt.internalError(w, "api: bucket copy failed", err, slog.String("bucket_id", from.ID))
		return
	}
	rt.auditStorage(r, "storage_bucket.copy", http.StatusOK, detail)
	res.Report = &bucketCopyReport{
		Copied: len(report.Copied), Verified: len(report.Verified), SizeOnly: len(report.SizeOnly), Bytes: report.Bytes,
		MissingCount: len(report.Missing), DifferCount: len(report.Differ),
		Missing:  rt.reasonCodes(from.ID, dst, report.Missing),
		Differ:   rt.reasonCodes(from.ID, dst, report.Differ),
		TimedOut: timedOut, Complete: !timedOut && report.Complete(),
	}
	writeJSON(w, http.StatusOK, res)
}

var _ bucketmove.Store = (*copyBucket)(nil)
