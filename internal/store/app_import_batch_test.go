package store

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestListAllAppImportItemsMatchesPerSession(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for id, names := range map[string][]string{"s1": {"b", "a"}, "s2": {"c"}, "s3": nil} {
		var items []AppImportItem
		for _, n := range names {
			items = append(items, AppImportItem{SessionID: id, SourceID: id + n, SourceName: n, State: AppImportPlanned, Domains: []string{n + ".example.com"}})
		}
		if err := db.CreateAppImportSession(ctx, AppImportSession{ID: id, CreatedAt: time.Now()}, items); err != nil {
			t.Fatal(err)
		}
	}
	all, err := db.ListAllAppImportItems(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"s1", "s2", "s3"} {
		one, err := db.ListAppImportItems(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(all[id], one) {
			t.Errorf("%s = %+v, want %+v", id, all[id], one)
		}
	}
}
