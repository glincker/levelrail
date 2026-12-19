package store

import (
	"context"
	"errors"
	"testing"
)

func TestInsertDesiredServiceNeverOverwrites(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "mine:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertDesiredService(ctx, DesiredService{Name: "web", Image: "theirs:1", Port: 81}); !errors.Is(err, ErrServiceExists) {
		t.Fatalf("insert = %v, want ErrServiceExists", err)
	}
	if err := db.InsertSuspendedDesiredService(ctx, DesiredService{Name: "web", Image: "theirs:2", Port: 81}); !errors.Is(err, ErrServiceExists) {
		t.Fatalf("suspended insert = %v, want ErrServiceExists", err)
	}
	got, err := db.GetDesiredService(ctx, "web")
	if err != nil || got.Image != "mine:1" {
		t.Fatalf("row = %+v, %v, want the original kept", got, err)
	}
	if err := db.InsertDesiredService(ctx, DesiredService{Name: "fresh", Image: "x:1", Port: 80}); err != nil {
		t.Fatalf("insert new: %v", err)
	}
}
