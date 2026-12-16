package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/bucketwebhook"
	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// uploadWatchBatch bounds the rows one pass touches so a large table cannot stall the loop.
const uploadWatchBatch = 200

// uploadWatchStore is the persistence surface the watcher needs; *store.DB satisfies it.
type uploadWatchStore interface {
	AddBucketUploadWatch(ctx context.Context, w store.BucketUploadWatch, maxRows, totalMax int) error
	HasBucketUploadWatch(ctx context.Context, bucketID, key string) (bool, error)
	RecordBucketUploadWatchSeen(ctx context.Context, bucketID, key string, modified time.Time, etag string) error
	NextBucketUploadWatches(ctx context.Context, limit int) ([]store.BucketUploadWatch, error)
	MarkBucketUploadWatchChecked(ctx context.Context, id string, checked time.Time, seenModified *time.Time, seenETag string) error
	DeleteBucketUploadWatch(ctx context.Context, id string) error
}

type objectHeader interface {
	Head(ctx context.Context, key string) (objectstore.ObjectInfo, error)
}

// uploadWatcher raises object.created for objects written through presigned PUT URLs, which never touch the control plane.
type uploadWatcher struct {
	st     uploadWatchStore
	bucket func(ctx context.Context, id string) (store.StorageBucket, error)
	client func(ctx context.Context, b store.StorageBucket) (objectHeader, error)
	emit   func(ctx context.Context, b store.StorageBucket, key string, size int64)
	limit  func(ctx context.Context, key string, def int) int
	now    func() time.Time
	log    *slog.Logger

	zeroLogged bool
}

// watchPass holds what one pass shares between rows: bucket lookups, clients and buckets that already failed.
type watchPass struct {
	buckets map[string]store.StorageBucket
	clients map[string]objectHeader
	broken  map[string]bool
}

// pass checks one batch of watches within the interval budget and reports how many events it emitted.
func (u *uploadWatcher) pass(ctx context.Context) (int, error) {
	// ref: b703eb2752a4
	rows, err := u.st.NextBucketUploadWatches(ctx, uploadWatchBatch)
	if err != nil {
		return 0, err
	}
	// Rows left when the budget runs out keep their old check time, so they come first next pass.
	budget := time.Duration(u.limit(ctx, runtimesettings.KeyBucketWebhookWatchSecs, runtimesettings.BucketWebhookWatchSecsDef)) * time.Second
	start := u.now()
	ps := &watchPass{buckets: map[string]store.StorageBucket{}, clients: map[string]objectHeader{}, broken: map[string]bool{}}
	emitted := 0
	for _, w := range rows {
		if ctx.Err() != nil {
			return emitted, ctx.Err()
		}
		if u.now().Sub(start) > budget {
			break
		}
		if u.check(ctx, ps, w) {
			emitted++
		}
	}
	return emitted, nil
}

// settle drops an expired row or stamps it checked so the queue rotates.
func (u *uploadWatcher) settle(ctx context.Context, w store.BucketUploadWatch, seenMod *time.Time, seenETag string) {
	now := u.now()
	if !now.Before(w.ExpiresAt) {
		_ = u.st.DeleteBucketUploadWatch(ctx, w.ID)
		return
	}
	if err := u.st.MarkBucketUploadWatchChecked(ctx, w.ID, now, seenMod, seenETag); err != nil {
		u.log.Warn("api: upload watch update failed", slog.String("watch_id", w.ID), slog.String("error", err.Error()))
	}
}

func (u *uploadWatcher) lookup(ctx context.Context, ps *watchPass, id string) (store.StorageBucket, error) {
	if b, ok := ps.buckets[id]; ok {
		return b, nil
	}
	b, err := u.bucket(ctx, id)
	if err == nil {
		ps.buckets[id] = b
	}
	return b, err
}

func (u *uploadWatcher) check(ctx context.Context, ps *watchPass, w store.BucketUploadWatch) bool {
	b, err := u.lookup(ctx, ps, w.BucketID)
	if errors.Is(err, store.ErrStorageBucketNotFound) {
		_ = u.st.DeleteBucketUploadWatch(ctx, w.ID)
		return false
	}
	if err != nil {
		u.log.Warn("api: upload watch bucket lookup failed", slog.String("watch_id", w.ID), slog.String("error", err.Error()))
		u.settle(ctx, w, nil, w.LastSeenETag)
		return false
	}
	if b.State == store.BucketStateDeleting {
		_ = u.st.DeleteBucketUploadWatch(ctx, w.ID)
		return false
	}
	if b.State == store.BucketStatePending || b.State == store.BucketStateFailed || ps.broken[w.BucketID] {
		u.settle(ctx, w, nil, w.LastSeenETag)
		return false
	}
	c, ok := ps.clients[w.BucketID]
	if !ok {
		if c, err = u.client(ctx, b); err != nil {
			u.log.Warn("api: upload watch client failed", slog.String("watch_id", w.ID), slog.String("error", err.Error()))
			ps.broken[w.BucketID] = true
			u.settle(ctx, w, nil, w.LastSeenETag)
			return false
		}
		ps.clients[w.BucketID] = c
	}
	secs := u.limit(ctx, runtimesettings.KeyBucketWebhookWatchHeadSecs, runtimesettings.BucketWebhookWatchHeadSecsDef)
	hctx, cancel := context.WithTimeout(ctx, time.Duration(secs)*time.Second)
	info, err := c.Head(hctx, w.Key)
	cancel()
	fired := false
	var seenMod *time.Time
	seenETag := w.LastSeenETag
	switch {
	case err == nil:
		mod := info.LastModified.UTC()
		if mod.IsZero() {
			if !u.zeroLogged {
				u.zeroLogged = true
				u.log.Debug("api: upload watch object has no modified time", slog.String("watch_id", w.ID))
			}
			break
		}
		// S3 stamps whole seconds, so compare against the issue time rounded down.
		fresh := !mod.Before(w.IssuedAt.Truncate(time.Second))
		changed := w.LastSeenModified == nil || !mod.Equal(*w.LastSeenModified) || info.ETag != w.LastSeenETag
		if fresh && changed {
			u.emit(ctx, b, strings.TrimPrefix(w.Key, b.Prefix), info.Size)
			seenMod, seenETag, fired = &mod, info.ETag, true
		}
	case !errors.Is(err, objectstore.ErrObjectNotFound):
		// A slow or failing backend would stall every row of the bucket, so the rest wait for the next pass.
		u.log.Warn("api: upload watch head failed", slog.String("watch_id", w.ID), slog.String("error", err.Error()))
		ps.broken[w.BucketID] = true
	}
	u.settle(ctx, w, seenMod, seenETag)
	return fired
}

func (u *uploadWatcher) run(ctx context.Context) {
	for {
		wait := time.Duration(u.limit(ctx, runtimesettings.KeyBucketWebhookWatchSecs, runtimesettings.BucketWebhookWatchSecsDef)) * time.Second
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if _, err := u.pass(ctx); err != nil && ctx.Err() == nil {
			u.log.Warn("api: upload watch pass failed", slog.String("error", err.Error()))
		}
	}
}

func (rt *Router) uploadWatcher() *uploadWatcher {
	if rt.storage == nil || rt.storage.Buckets == nil || rt.storage.Clients == nil {
		return nil
	}
	st, ok := any(rt.storage.Buckets).(uploadWatchStore)
	if !ok {
		return nil
	}
	return &uploadWatcher{
		st:     st,
		bucket: rt.storage.Buckets.GetStorageBucket,
		client: func(ctx context.Context, b store.StorageBucket) (objectHeader, error) {
			c, _, err := rt.storage.Clients.Client(ctx, b.TargetID)
			return c, err
		},
		emit: func(ctx context.Context, b store.StorageBucket, key string, size int64) {
			rt.emitBucketEvent(ctx, b, bucketwebhook.ObjectCreated, key, size)
		},
		limit: func(ctx context.Context, key string, def int) int {
			if rt.runtimeSettings == nil {
				return def
			}
			return rt.runtimeSettings.Limit(ctx, key)
		},
		now: time.Now,
		log: rt.logger,
	}
}

// watchPresignedUpload records a watch when a webhook of the bucket wants object.created for key; it never fails the presign.
func (rt *Router) watchPresignedUpload(ctx context.Context, b store.StorageBucket, key string, ttl time.Duration) {
	svc := rt.bucketHookService()
	u := rt.uploadWatcher()
	if svc == nil || u == nil {
		return
	}
	hooks, err := svc.List(ctx, b.ID)
	if err != nil {
		rt.logger.Warn("api: upload watch webhook lookup failed", slog.String("bucket_id", b.ID), slog.String("error", err.Error()))
		return
	}
	rel := strings.TrimPrefix(key, b.Prefix)
	wanted := slices.ContainsFunc(hooks, func(h store.BucketWebhook) bool {
		return (len(h.Events) == 0 || slices.Contains(h.Events, bucketwebhook.ObjectCreated)) && strings.HasPrefix(rel, h.KeyPrefix)
	})
	if !wanted {
		return
	}
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return
	}
	now := u.now()
	hours := u.limit(ctx, runtimesettings.KeyBucketWebhookWatchHours, runtimesettings.BucketWebhookWatchHoursDef)
	ttl = min(ttl, time.Duration(hours)*time.Hour)
	w := store.BucketUploadWatch{ID: "uw_" + hex.EncodeToString(raw[:]), BucketID: b.ID, Key: key, IssuedAt: now, ExpiresAt: now.Add(ttl)}
	maxRows := u.limit(ctx, runtimesettings.KeyBucketWebhookWatchMax, runtimesettings.BucketWebhookWatchMaxDef)
	total := u.limit(ctx, runtimesettings.KeyBucketWebhookWatchTotal, runtimesettings.BucketWebhookWatchTotalDef)
	if err := u.st.AddBucketUploadWatch(ctx, w, maxRows, total); err != nil {
		rt.logger.Warn("api: record upload watch failed", slog.String("bucket_id", b.ID), slog.String("error", err.Error()))
	}
}

// noteConsoleUpload records the version a console upload wrote on a matching watch, so the watcher does not raise a second event.
// It is best effort and only does the extra Head when a watch row exists for the key.
func (rt *Router) noteConsoleUpload(ctx context.Context, b store.StorageBucket, key string) {
	u := rt.uploadWatcher()
	if u == nil {
		return
	}
	if has, err := u.st.HasBucketUploadWatch(ctx, b.ID, key); err != nil || !has {
		return
	}
	c, err := u.client(ctx, b)
	if err != nil {
		return
	}
	secs := u.limit(ctx, runtimesettings.KeyBucketWebhookWatchHeadSecs, runtimesettings.BucketWebhookWatchHeadSecsDef)
	hctx, cancel := context.WithTimeout(ctx, time.Duration(secs)*time.Second)
	info, err := c.Head(hctx, key)
	cancel()
	if err != nil || info.LastModified.IsZero() {
		return
	}
	_ = u.st.RecordBucketUploadWatchSeen(ctx, b.ID, key, info.LastModified.UTC(), info.ETag)
}
