package api

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/objectstore/objectstoretest"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

func TestUploadWatcherFiresOncePerUpload(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "true")
	srv := objectstoretest.New("b")
	t.Cleanup(srv.Close)
	c, err := objectstore.New(objectstore.Config{Endpoint: srv.URL, Region: "auto", Bucket: "b", AccessKeyID: "k", SecretAccessKey: "s", PathStyle: true})
	if err != nil {
		t.Fatalf("objectstore.New: %v", err)
	}
	db := openTestDB(t)
	ctx := context.Background()
	clock := time.Now().UTC().Truncate(time.Second)
	bucket := store.StorageBucket{ID: "bk", Prefix: "buckets/x/"}
	var keys []string
	u := &uploadWatcher{
		st:     db,
		bucket: func(context.Context, string) (store.StorageBucket, error) { return bucket, nil },
		client: func(context.Context, store.StorageBucket) (objectHeader, error) { return c, nil },
		emit:   func(_ context.Context, _ store.StorageBucket, key string, _ int64) { keys = append(keys, key) },
		limit:  func(_ context.Context, _ string, def int) int { return def },
		now:    func() time.Time { return clock },
		log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	full := "buckets/x/in.txt"
	if err := db.AddBucketUploadWatch(ctx, store.BucketUploadWatch{ID: "uw1", BucketID: "bk", Key: full, IssuedAt: clock, ExpiresAt: clock.Add(time.Minute)}, 10, 1000); err != nil {
		t.Fatalf("add watch: %v", err)
	}
	if n, err := u.pass(ctx); err != nil || n != 0 {
		t.Fatalf("pass before upload = %d, %v; want 0", n, err)
	}
	srv.Put(full, []byte("hello"), clock.Add(time.Second))
	if n, err := u.pass(ctx); err != nil || n != 1 || len(keys) != 1 || keys[0] != "in.txt" {
		t.Fatalf("pass after upload = %d, %v, keys %v; want one event for in.txt", n, err, keys)
	}
	if n, _ := u.pass(ctx); n != 0 || len(keys) != 1 {
		t.Fatalf("unchanged object fired again: %d, keys %v", n, keys)
	}
	clock = clock.Add(2 * time.Minute)
	if _, err := u.pass(ctx); err != nil {
		t.Fatalf("final pass: %v", err)
	}
	if rows, _ := db.NextBucketUploadWatches(ctx, 10); len(rows) != 0 || len(keys) != 1 {
		t.Fatalf("expired watch kept (%d rows) or refired (%v)", len(rows), keys)
	}
}

type blockingHeader struct{ calls int }

func (h *blockingHeader) Head(ctx context.Context, _ string) (objectstore.ObjectInfo, error) {
	h.calls++
	<-ctx.Done()
	return objectstore.ObjectInfo{}, ctx.Err()
}

func TestUploadWatcherDeadlineAndConsoleRecord(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	clock := time.Now().UTC().Truncate(time.Second)
	bucket := store.StorageBucket{ID: "bk", Prefix: "p/"}
	hdr := &blockingHeader{}
	var keys []string
	u := &uploadWatcher{
		st:     db,
		bucket: func(context.Context, string) (store.StorageBucket, error) { return bucket, nil },
		client: func(context.Context, store.StorageBucket) (objectHeader, error) { return hdr, nil },
		emit:   func(_ context.Context, _ store.StorageBucket, key string, _ int64) { keys = append(keys, key) },
		limit: func(_ context.Context, k string, def int) int {
			if k == runtimesettings.KeyBucketWebhookWatchHeadSecs {
				return 0 // an already expired deadline stands in for a hung backend
			}
			return def
		},
		now: func() time.Time { return clock },
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	for _, k := range []string{"p/a", "p/b", "p/c"} {
		w := store.BucketUploadWatch{ID: "uw" + k, BucketID: "bk", Key: k, IssuedAt: clock, ExpiresAt: clock.Add(time.Minute)}
		if err := db.AddBucketUploadWatch(ctx, w, 10, 100); err != nil {
			t.Fatalf("add: %v", err)
		}
	}
	if n, err := u.pass(ctx); err != nil || n != 0 || hdr.calls != 1 {
		t.Fatalf("pass = %d, %v, heads %d; want one hung head, then the bucket skipped", n, err, hdr.calls)
	}
	// A console upload recorded on the row keeps the watcher from firing for the same version.
	mod := clock.Add(time.Second)
	if err := db.RecordBucketUploadWatchSeen(ctx, "bk", "p/a", mod, "etag"); err != nil {
		t.Fatalf("record: %v", err)
	}
	u.client = func(context.Context, store.StorageBucket) (objectHeader, error) {
		return fixedHeader{objectstore.ObjectInfo{LastModified: mod, ETag: "etag", Size: 1}}, nil
	}
	u.limit = func(_ context.Context, _ string, def int) int { return def }
	if n, _ := u.pass(ctx); n != 2 || len(keys) != 2 {
		t.Fatalf("fired %d (%v); want only the two unrecorded rows", n, keys)
	}
}

type fixedHeader struct{ info objectstore.ObjectInfo }

func (h fixedHeader) Head(context.Context, string) (objectstore.ObjectInfo, error) {
	return h.info, nil
}
