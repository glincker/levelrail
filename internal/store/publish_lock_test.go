package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPublishLockAndHeldBuilds(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	now := time.Now()

	first, err := db.SetPublishLock(ctx, PublishLock{ServiceName: "web", Reason: "a", LockedBy: "x", LockedAt: now, PinnedImage: "web:1"})
	if err != nil {
		t.Fatal(err)
	}
	again, err := db.SetPublishLock(ctx, PublishLock{ServiceName: "web", Reason: "b", LockedBy: "y", LockedAt: now.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if again.Reason != first.Reason || again.LockedBy != "x" {
		t.Fatalf("second lock overwrote the first: %+v", again)
	}

	if err := db.SaveHeldBuild(ctx, "d1", DesiredService{Name: "web", Image: "web:2", Port: 80}, now); err != nil {
		t.Fatal(err)
	}
	if ids, _ := db.ListHeldBuildIDs(ctx, "web"); !ids["d1"] {
		t.Fatalf("held ids = %v", ids)
	}
	svc, err := db.GetHeldBuild(ctx, "d1")
	if err != nil || svc.Image != "web:2" {
		t.Fatalf("GetHeldBuild = %+v, %v", svc, err)
	}
	for i := 0; i < 2; i++ {
		if err := db.MarkHeldBuildPublished(ctx, "d1", "x", now); err != nil {
			t.Fatalf("mark %d: %v", i, err)
		}
	}
	if _, err := db.GetHeldBuild(ctx, "d1"); !errors.Is(err, ErrHeldBuildNotFound) {
		t.Fatalf("published build still readable: %v", err)
	}
	if cleared, _ := db.ClearPublishLock(ctx, "web"); !cleared {
		t.Fatal("clear reported not locked")
	}
	if cleared, _ := db.ClearPublishLock(ctx, "web"); cleared {
		t.Fatal("second clear reported locked")
	}
}

func TestListPublishLocksCountsBuildsSinceLastPublish(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, app := range []string{"web", "idle"} {
		if _, err := db.SetPublishLock(ctx, PublishLock{ServiceName: app, LockedBy: "x", LockedAt: base}); err != nil {
			t.Fatal(err)
		}
	}
	for i, id := range []string{"d1", "d2", "d3", "d4"} {
		if err := db.SaveHeldBuild(ctx, id, DesiredService{Name: "web"}, base.Add(time.Duration(i+1)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	// Publishing d2 makes the older d1 moot; d3 and d4 still wait.
	if err := db.MarkHeldBuildPublished(ctx, "d2", "x", base.Add(9*time.Hour)); err != nil {
		t.Fatal(err)
	}
	got, err := db.ListPublishLocks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ServiceName != "idle" || got[0].Waiting != 0 || got[0].WaitingSince != nil {
		t.Fatalf("locks = %+v", got)
	}
	if got[1].Waiting != 2 || got[1].WaitingSince == nil || !got[1].WaitingSince.Equal(base.Add(3*time.Hour)) {
		t.Fatalf("web = %+v", got[1])
	}
}
