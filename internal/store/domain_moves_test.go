package store

import (
	"context"
	"testing"
	"time"
)

func TestDomainMoveValuesGoWithTheAppAndTheWindow(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now()
	for app, at := range map[string]time.Time{"web": now, "api": now, "old": now.Add(-48 * time.Hour)} {
		if err := db.SaveDesiredService(ctx, DesiredService{Name: app, Image: "img:v1"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SaveDomainMoveValues(ctx, "mv1", app, []byte("b"), []byte("a"), at); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if err := db.PruneDomainMoveValues(ctx, now.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	for app, want := range map[string]bool{"web": false, "old": false, "api": true} {
		_, _, found, err := db.GetDomainMoveValues(ctx, "mv1", app)
		if err != nil || found != want {
			t.Errorf("%s: found = %v %v, want %v", app, found, err, want)
		}
	}
}
