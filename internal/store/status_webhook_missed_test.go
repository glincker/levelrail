package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestStatusWebhookMissedCapAndSingleRequeue(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "missed.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 4 {
		at := base.Add(time.Duration(i) * time.Minute)
		if _, err := db.AddStatusWebhookDelivery(ctx, StatusWebhookDelivery{ID: fmt.Sprintf("swd_%d", i), WebhookID: "swh_1",
			EventID: fmt.Sprintf("evt_%d", i), EventType: "incident_opened", Payload: "{}", State: WebhookMissed, NextAttemptAt: at, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.PruneStatusWebhookMissed(ctx, "swh_1", 2); err != nil {
		t.Fatal(err)
	}
	left, err := db.ListStatusWebhookDeliveriesByState(ctx, "swh_1", WebhookMissed, 10)
	if err != nil || len(left) != 2 || left[0].ID != "swd_2" {
		t.Fatalf("left = %+v, %v", left, err)
	}
	for i, want := range []bool{true, false} {
		got, err := db.RequeueStatusWebhookDelivery(ctx, "swh_1", "swd_2", base)
		if err != nil || got != want {
			t.Fatalf("requeue %d = %v, %v, want %v", i, got, err, want)
		}
	}
	if got, err := db.RequeueStatusWebhookDelivery(ctx, "swh_other", "swd_3", base); err != nil || got {
		t.Fatalf("requeue through another webhook = %v, %v", got, err)
	}
}
