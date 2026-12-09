package store

import (
	"context"
	"testing"
)

func TestPlainStopDropsArmedNap(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "nginx:1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SuspendServiceForNap(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	want := func(state string) {
		t.Helper()
		got, err := db.GetNapState(ctx, "web")
		if err != nil || got != state {
			t.Fatalf("nap state = %q, %v; want %q", got, err, state)
		}
	}
	want(NapArmed)
	if err := db.UpdateServiceSuspended(ctx, "web", false); err != nil {
		t.Fatal(err)
	}
	want(NapArmed)
	if err := db.UpdateServiceSuspended(ctx, "web", true); err != nil {
		t.Fatal(err)
	}
	want(NapDrop)
	if ok, err := db.SwapNapState(ctx, "web", NapArmed, ""); err != nil || ok {
		t.Fatalf("stale swap = %t, %v", ok, err)
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	want("")
}
