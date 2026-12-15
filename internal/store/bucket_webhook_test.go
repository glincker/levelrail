package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestBucketWebhookLifecycle(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	w := BucketWebhook{ID: "bwh_1", BucketID: "bkt_1", URL: "https://example.com/h", Events: []string{"object.created"}, KeyPrefix: "img/"}
	if err := db.CreateBucketWebhook(ctx, w, 1); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := db.CreateBucketWebhook(ctx, BucketWebhook{ID: "bwh_2", BucketID: "bkt_1", URL: "https://example.com/x"}, 1); !errors.Is(err, ErrBucketWebhookLimit) {
		t.Fatalf("limit: got %v", err)
	}
	if err := db.CreateBucketWebhook(ctx, BucketWebhook{ID: "bwh_3", BucketID: "bkt_2", URL: "https://example.com/y"}, 1); err != nil {
		t.Fatalf("limit is per bucket: %v", err)
	}
	list, err := db.ListBucketWebhooks(ctx, "bkt_1")
	if err != nil || len(list) != 1 || list[0].KeyPrefix != "img/" || len(list[0].Events) != 1 {
		t.Fatalf("list: %+v %v", list, err)
	}

	now := time.Now().UTC()
	d := BucketWebhookDelivery{ID: "bwd_1", WebhookID: "bwh_1", EventID: "evt_1", EventType: "object.created", Payload: "{}", State: WebhookPending, NextAttemptAt: now, CreatedAt: now}
	if added, err := db.AddBucketWebhookDelivery(ctx, d); err != nil || !added {
		t.Fatalf("add: %v %v", added, err)
	}
	if added, _ := db.AddBucketWebhookDelivery(ctx, d); added {
		t.Fatal("same event must not queue twice")
	}
	due, err := db.DueBucketWebhookDeliveries(ctx, now.Add(time.Second), 10)
	if err != nil || len(due) != 1 {
		t.Fatalf("due: %v %v", due, err)
	}
	due[0].State, due[0].Attempts, due[0].DeliveredAt = WebhookDelivered, 1, &now
	if err := db.RecordBucketWebhookAttempt(ctx, due[0], 50); err != nil {
		t.Fatalf("record: %v", err)
	}
	if due, _ = db.DueBucketWebhookDeliveries(ctx, now.Add(time.Hour), 10); len(due) != 0 {
		t.Fatalf("settled delivery still due: %v", due)
	}
	if log, err := db.ListBucketWebhookDeliveries(ctx, "bwh_1", 10); err != nil || len(log) != 1 || log[0].State != WebhookDelivered {
		t.Fatalf("log: %+v %v", log, err)
	}

	if err := db.DeleteBucketWebhook(ctx, "bwh_1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := db.GetBucketWebhook(ctx, "bwh_1"); !errors.Is(err, ErrBucketWebhookNotFound) {
		t.Fatalf("get after delete: %v", err)
	}
	if log, _ := db.ListBucketWebhookDeliveries(ctx, "bwh_1", 10); len(log) != 0 {
		t.Fatal("delivery log must go with the webhook")
	}
}

func TestDeleteStorageBucketDropsItsWebhooks(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedAssetTarget(t, db)
	if _, err := db.CreateStorageBucket(ctx, StorageBucket{ID: "bkt_d", Name: "d-bucket", TargetID: "tgt1", Prefix: "d/"}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateBucketWebhook(ctx, BucketWebhook{ID: "bwh_d1", BucketID: "bkt_d", URL: "https://example.com/h"}, 5); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := db.AddBucketWebhookDelivery(ctx, BucketWebhookDelivery{ID: "bwd_d1", WebhookID: "bwh_d1", EventID: "e1", EventType: "object.created", Payload: "{}", State: WebhookPending, NextAttemptAt: now, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteStorageBucket(ctx, "bkt_d"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if list, err := db.ListBucketWebhooks(ctx, "bkt_d"); err != nil || len(list) != 0 {
		t.Fatalf("webhooks left: %+v %v", list, err)
	}
	if log, err := db.ListBucketWebhookDeliveries(ctx, "bwh_d1", 10); err != nil || len(log) != 0 {
		t.Fatalf("deliveries left: %+v %v", log, err)
	}
}
