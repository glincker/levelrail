package bucketwebhook

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestEmitSignsAndFiltersByPrefix(t *testing.T) {
	t.Setenv(EnvAllowHTTP, "true")
	t.Setenv(EnvAllowPrivate, "true")
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	var gotSig, gotTS, gotType string
	var gotBody []byte
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		hits++
		gotSig, gotTS, gotType = r.Header.Get("X-Signature"), r.Header.Get("X-Timestamp"), r.Header.Get("X-Event-Type")
		gotBody, _ = io.ReadAll(r.Body)
	}))
	t.Cleanup(srv.Close)

	svc := New(db, func() Sealer { return nil }, func(context.Context) Limits {
		return Limits{MaxAttempts: 2, Timeout: 5 * time.Second, RetryBase: time.Second, PerBucket: 5, LogKeep: 20}
	}, nil)
	ctx := context.Background()
	hook, secret, err := svc.Create(ctx, "bkt_1", srv.URL, []string{ObjectCreated}, "img/")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	for _, ev := range []Event{
		{Type: ObjectCreated, BucketID: "bkt_1", BucketName: "media", Key: "doc/a.txt"},
		{Type: ObjectDeleted, BucketID: "bkt_1", BucketName: "media", Key: "img/a.png"},
		{Type: ObjectCreated, BucketID: "bkt_1", BucketName: "media", Key: "img/a.png", Size: 7},
	} {
		if err := svc.Emit(ctx, ev); err != nil {
			t.Fatalf("emit: %v", err)
		}
	}
	n, err := svc.ProcessDue(ctx)
	if err != nil || n != 1 || hits != 1 {
		t.Fatalf("process: n=%d hits=%d err=%v", n, hits, err)
	}
	if gotType != ObjectCreated || gotSig != Sign(secret, gotTS, gotBody) {
		t.Fatalf("bad signature or type %q", gotType)
	}
	log, err := svc.Deliveries(ctx, "bkt_1", hook.ID)
	if err != nil || len(log) != 1 || log[0].State != store.WebhookDelivered {
		t.Fatalf("log: %+v %v", log, err)
	}
	if _, err := svc.Get(ctx, "bkt_other", hook.ID); err == nil {
		t.Fatal("a webhook must not be readable through another bucket")
	}
}
