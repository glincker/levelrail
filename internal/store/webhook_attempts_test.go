package store

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/whlog"
)

func TestWebhookAttemptRetentionTrim(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for i := 1; i <= 5; i++ {
		a := whlog.Attempt{Kind: whlog.KindEvent, TargetID: "ewh_1", DeliveryID: "d1", Event: "deploy.succeeded", Attempt: i, StatusCode: 500, Retain: 3}
		if err := db.RecordWebhookAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.RecordWebhookAttempt(ctx, whlog.Attempt{Kind: whlog.KindBucket, TargetID: "bwh_1", Event: "x", Attempt: 1, Retain: 3}); err != nil {
		t.Fatal(err)
	}
	list, err := db.ListWebhookAttempts(ctx, "ewh_1", 10)
	if err != nil || len(list) != 3 || list[0].Attempt != 5 {
		t.Fatalf("trim: %+v %v", list, err)
	}
	if other, _ := db.ListWebhookAttempts(ctx, "bwh_1", 10); len(other) != 1 {
		t.Fatalf("other target trimmed: %+v", other)
	}
	if _, err := db.GetWebhookAttempt(ctx, list[0].ID); err != nil {
		t.Fatal(err)
	}
}
