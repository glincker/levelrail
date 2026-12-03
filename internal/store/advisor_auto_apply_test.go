package store

import (
	"context"
	"testing"
)

func TestAdvisorAutoApplyDroppedWithApp(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveApp(ctx, App{ID: "a1", Name: "stack", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for name, appID := range map[string]string{"web": "", "member": "a1"} {
		if err := db.SaveDesiredService(ctx, DesiredService{Name: name, Image: "img:1", Port: 3000, AppID: appID}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetAdvisorAutoApplyOptOut(ctx, name, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteApp(ctx, "a1"); err != nil {
		t.Fatal(err)
	}
	if rows, err := db.ListAdvisorAutoApply(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
}
