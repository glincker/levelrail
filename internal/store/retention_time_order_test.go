package store

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/whlog"
)

// Count based retention orders created_at as text, so every stamp must have the same width.
func TestRetentionTrimKeepsNewestAcrossShortFractions(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	older := time.Date(2026, 12, 31, 6, 51, 43, 605_000_000, time.UTC)
	for _, at := range []time.Time{older, older.Add(73 * time.Microsecond)} {
		h := DatabaseQueryHistory{DatabaseName: "main", PrincipalType: "user", PrincipalID: "u1", Mode: "read", SQL: "select 1", CreatedAt: at}
		if _, err := db.AddDatabaseQueryHistory(ctx, h, 1); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.ListDatabaseQueryHistory(ctx, "main", "user", "u1", 10)
	if err != nil || len(got) != 1 || !got[0].CreatedAt.Equal(older.Add(73*time.Microsecond)) {
		t.Fatalf("trim kept %+v, err = %v", got, err)
	}
}

func TestRetentionOrderedStampsAreFixedWidth(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	whole := time.Unix(1000, 0).UTC()
	if err := db.RecordWebhookAttempt(ctx, whlog.Attempt{Kind: whlog.KindEvent, TargetID: "ewh_1", Attempt: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddStatusWebhookDelivery(ctx, StatusWebhookDelivery{ID: "swd_1", WebhookID: "swh_1", EventID: "e1", State: WebhookPending, NextAttemptAt: whole, CreatedAt: whole}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddBucketWebhookDelivery(ctx, BucketWebhookDelivery{ID: "bwd_1", WebhookID: "bwh_1", EventID: "e1", State: WebhookPending, NextAttemptAt: whole, CreatedAt: whole}); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"webhook_delivery_attempts", "status_webhook_deliveries", "bucket_webhook_deliveries"} {
		var stamp string
		if err := db.QueryRowContext(ctx, `SELECT created_at FROM `+table).Scan(&stamp); err != nil {
			t.Fatal(err)
		}
		if len(stamp) != len(appEventTimeFormat) {
			t.Errorf("%s created_at = %q, want fixed width", table, stamp)
		}
	}
}
