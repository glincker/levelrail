package store

import (
	"context"
	"testing"
)

func TestSetAppIconSurvivesSave(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "x:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppIcon(ctx, "web", "redis"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "x:2", Port: 80}); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if got.Icon != "redis" {
		t.Fatalf("icon = %q, want redis kept across a save", got.Icon)
	}
}
