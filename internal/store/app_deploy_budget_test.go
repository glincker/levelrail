package store

import (
	"context"
	"testing"
)

func TestAppDeployBudget(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:1", Port: 80}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	for _, step := range []struct{ set, want int64 }{{0, 0}, {90, 90}, {120, 120}, {0, 0}} {
		if err := db.SetAppDeployBudget(ctx, "web", step.set); err != nil {
			t.Fatalf("set %d: %v", step.set, err)
		}
		got, err := db.GetAppDeployBudget(ctx, "web")
		if err != nil || got != step.want {
			t.Fatalf("after set %d: got %d, %v", step.set, got, err)
		}
		all, err := db.ListAppDeployBudgets(ctx)
		if err != nil || all["web"] != step.want {
			t.Fatalf("after set %d: list = %v, %v", step.set, all, err)
		}
	}
}
