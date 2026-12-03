package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestTemplateUpgradeRunsPersistInterruptAndPrune(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if _, err := db.LatestTemplateUpgradeRun(ctx, "a"); !errors.Is(err, ErrTemplateUpgradeRunNotFound) {
		t.Fatalf("empty latest err = %v", err)
	}
	for i := 1; i <= 3; i++ {
		id, err := db.StartTemplateUpgradeRun(ctx, TemplateUpgradeRun{AppID: "a", State: TemplateUpgradeStateWatching, FromRevision: i, StartedAt: "2026-01-01T00:00:00Z"}, 2)
		if err != nil {
			t.Fatal(err)
		}
		if i < 3 {
			if err := db.UpdateTemplateUpgradeRun(ctx, TemplateUpgradeRun{ID: id, State: "succeeded", ToRevision: i + 1}); err != nil {
				t.Fatal(err)
			}
		}
	}
	all, err := db.queryTemplateUpgradeRuns(ctx, `ORDER BY id`)
	if err != nil || len(all) != 2 || all[0].FromRevision != 2 {
		t.Fatalf("kept runs = %+v, %v; want revisions 2 and 3", all, err)
	}
	left, err := db.InterruptTemplateUpgradeRuns(ctx, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	if err != nil || len(left) != 1 || left[0].AppID != "a" {
		t.Fatalf("interrupted = %+v, %v", left, err)
	}
	got, err := db.LatestTemplateUpgradeRuns(ctx)
	if err != nil || len(got) != 1 || got[0].State != TemplateUpgradeStateInterrupted || got[0].Message != TemplateUpgradeInterruptedMessage || got[0].FinishedAt != "2026-01-02T00:00:00Z" {
		t.Fatalf("latest = %+v, %v", got, err)
	}
	if again, err := db.InterruptTemplateUpgradeRuns(ctx, time.Now()); err != nil || len(again) != 0 {
		t.Fatalf("second interrupt = %+v, %v", again, err)
	}
	if err := db.DeleteComposeRevisions(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.LatestTemplateUpgradeRun(ctx, "a"); !errors.Is(err, ErrTemplateUpgradeRunNotFound) {
		t.Fatalf("runs must go with the stack, err = %v", err)
	}
}
