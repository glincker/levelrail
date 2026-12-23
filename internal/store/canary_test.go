package store

import "testing"

func TestCanaryRelease(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()

	if _, ok, err := db.GetCanaryRelease(ctx, "web"); err != nil || ok {
		t.Fatalf("missing row ok=%v err=%v", ok, err)
	}
	c := CanaryRelease{ServiceName: "web", CanaryService: "web--canary", Image: "nginx:2", Weight: 10}
	if err := db.SetCanaryRelease(ctx, c); err != nil {
		t.Fatal(err)
	}
	c.Weight = 40
	if err := db.SetCanaryRelease(ctx, c); err != nil {
		t.Fatal(err)
	}
	got, ok, err := db.GetCanaryRelease(ctx, "web")
	if err != nil || !ok || got.Weight != 40 || got.CanaryService != "web--canary" || got.CreatedAt.IsZero() {
		t.Fatalf("got %+v ok=%v err=%v", got, ok, err)
	}
	list, err := db.ListCanaryReleases(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if err := db.DeleteCanaryRelease(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := db.GetCanaryRelease(ctx, "web"); ok {
		t.Fatal("row survived delete")
	}
}

func TestCanaryStepPausesRoundTrip(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	c := CanaryRelease{ServiceName: "web", CanaryService: "web--canary", Image: "nginx:2", Weight: 10,
		Stages: []int{10, 50, 100}, PauseSecs: []int{300, CanaryManualPause, 0}, IntervalSecs: 60}
	if err := db.SetCanaryRelease(ctx, c); err != nil {
		t.Fatal(err)
	}
	got, _, err := db.GetCanaryRelease(ctx, "web")
	if err != nil || len(got.Stages) != 3 || got.PauseSecs[0] != 300 || got.PauseSecs[1] != CanaryManualPause || got.PauseSecs[2] != 0 {
		t.Fatalf("got %+v err=%v", got, err)
	}
	c.PauseSecs = nil
	if err := db.SetCanaryRelease(ctx, c); err != nil {
		t.Fatal(err)
	}
	if got, _, _ = db.GetCanaryRelease(ctx, "web"); got.PauseSecs != nil || len(got.Stages) != 3 {
		t.Fatalf("plain stages grew pauses: %+v", got)
	}
}

func TestSetCanaryStatusReasonGuarded(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	c := CanaryRelease{ServiceName: "web", CanaryService: "web--canary", Image: "nginx:2", Weight: 0, StageIndex: 1}
	if err := db.SetCanaryRelease(ctx, c); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.SetCanaryStatusReason(ctx, "web", "nginx:2", 1, "held: x"); err != nil || ok {
		t.Fatalf("weight 0 row updated ok=%v err=%v", ok, err)
	}
	c.Weight = 20
	if err := db.SetCanaryRelease(ctx, c); err != nil {
		t.Fatal(err)
	}
	if ok, _ := db.SetCanaryStatusReason(ctx, "web", "nginx:2", 2, "held: x"); ok {
		t.Fatal("stage mismatch updated")
	}
	if ok, _ := db.SetCanaryStatusReason(ctx, "web", "nginx:3", 1, "held: x"); ok {
		t.Fatal("image mismatch updated")
	}
	if ok, err := db.SetCanaryStatusReason(ctx, "web", "nginx:2", 1, "held: x"); err != nil || !ok {
		t.Fatalf("matching row ok=%v err=%v", ok, err)
	}
	got, _, _ := db.GetCanaryRelease(ctx, "web")
	if got.StatusReason != "held: x" || got.Weight != 20 {
		t.Fatalf("got %+v", got)
	}
}

func TestAdvanceCanaryStageGuarded(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	c := CanaryRelease{ServiceName: "web", CanaryService: "web--canary", Image: "nginx:2", Weight: 0, StageIndex: 0}
	if err := db.SetCanaryRelease(ctx, c); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.AdvanceCanaryStage(ctx, "web", "nginx:2", 0, 10, 1, 50); err != nil || ok {
		t.Fatalf("operator changed weight but advanced ok=%v err=%v", ok, err)
	}
	c.Weight = 10
	if err := db.SetCanaryRelease(ctx, c); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.AdvanceCanaryStage(ctx, "web", "nginx:2", 0, 10, 1, 50); err != nil || !ok {
		t.Fatalf("matching advance ok=%v err=%v", ok, err)
	}
	got, _, _ := db.GetCanaryRelease(ctx, "web")
	if got.StageIndex != 1 || got.Weight != 50 {
		t.Fatalf("got %+v", got)
	}
}
