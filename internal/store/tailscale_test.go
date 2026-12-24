package store_test

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/store/storetest"
)

func TestDeletingAnAppDropsItsTailscaleAddress(t *testing.T) {
	db, ctx := storetest.Open(t), t.Context()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	for _, s := range []store.TailscaleServe{{Port: 443}, {App: "web", Port: 8443, Funnel: true}} {
		if err := db.SaveTailscaleServe(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	got, err := db.ListTailscaleServes(ctx)
	if err != nil || len(got) != 1 || got[0].App != "" {
		t.Errorf("serves = %+v, %v, want only the dashboard", got, err)
	}
}
