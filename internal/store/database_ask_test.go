package store

import (
	"context"
	"errors"
	"testing"
)

func TestDatabaseAskOptInIsOffByDefaultAndLeavesWithTheDatabase(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	on := DatabaseAsk{DatabaseName: "shop", Enabled: true}
	if err := db.SetDatabaseAsk(ctx, on); !errors.Is(err, ErrDatabaseNotFound) {
		t.Fatalf("opt in of an unknown database: %v", err)
	}
	create := func() {
		t.Helper()
		if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "shop", Engine: EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
	}
	enabled := func() bool {
		t.Helper()
		got, err := db.GetDatabaseAsk(ctx, "shop")
		if err != nil {
			t.Fatal(err)
		}
		return got.Enabled
	}
	create()
	if enabled() {
		t.Fatal("a new database is opted in")
	}
	if err := db.SetDatabaseAsk(ctx, on); err != nil {
		t.Fatal(err)
	}
	if !enabled() {
		t.Fatal("opt in was not stored")
	}
	if err := db.DeleteDesiredDatabase(ctx, "shop"); err != nil {
		t.Fatal(err)
	}
	create()
	if enabled() {
		t.Fatal("a recreated database inherited the opt in")
	}
}
