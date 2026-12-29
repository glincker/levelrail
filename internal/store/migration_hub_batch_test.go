package store

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestListAllMigrationItemsMatchesPerSession(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for id, names := range map[string][]string{"s1": {"b", "a"}, "s2": {"c"}, "s3": nil} {
		var items []MigrationItem
		for _, n := range names {
			items = append(items, MigrationItem{SessionID: id, SourceDB: n, TargetName: n, Selected: true})
		}
		if err := db.CreateMigrationSession(ctx, MigrationSession{ID: id, Engine: "postgres", CreatedAt: time.Now()}, items); err != nil {
			t.Fatal(err)
		}
	}
	all, err := db.ListAllMigrationItems(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"s1", "s2", "s3"} {
		one, err := db.ListMigrationItems(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(all[id], one) {
			t.Errorf("%s = %+v, want %+v", id, all[id], one)
		}
	}
}
