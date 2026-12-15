package store

import (
	"context"
	"errors"
	"testing"
)

func TestCloudflareActivityFiltersOwnershipAndMax(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	mk := func(id, user string) CloudflareActivityFilterRow {
		return CloudflareActivityFilterRow{ID: id, UserID: user, Name: id, Query: `{}`}
	}
	for _, id := range []string{"f1", "f2"} {
		if err := db.CreateCloudflareActivityFilter(ctx, mk(id, "u1"), 2); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.CreateCloudflareActivityFilter(ctx, mk("f3", "u1"), 2); !errors.Is(err, ErrCloudflareActivityFilterLimit) {
		t.Fatalf("over max: %v", err)
	}
	if err := db.CreateCloudflareActivityFilter(ctx, mk("g1", "u2"), 2); err != nil {
		t.Fatalf("the cap is per user: %v", err)
	}
	if err := db.DeleteCloudflareActivityFilter(ctx, "u2", "f1"); !errors.Is(err, ErrCloudflareActivityFilterNotFound) {
		t.Fatalf("cross user delete: %v", err)
	}
	if rows, _ := db.ListCloudflareActivityFilters(ctx, "u1"); len(rows) != 2 {
		t.Fatalf("u1 rows %d", len(rows))
	}
	if err := db.DeleteCloudflareActivityFilter(ctx, "u1", "f1"); err != nil {
		t.Fatal(err)
	}
}
