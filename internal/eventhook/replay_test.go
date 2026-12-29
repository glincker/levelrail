package eventhook

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dataexport"
	"github.com/glincker/levelrail/internal/store"
)

func TestReplayRefusesPendingAndCoolsDown(t *testing.T) {
	t.Setenv(dataexport.AllowPrivateEnv, "true")
	svc, db := newTestService(t, nil)
	now := time.Now()
	svc.d.Now = func() time.Time { return now }
	svc.d.ReplayCooldown = func(context.Context) time.Duration { return time.Minute }
	ctx := context.Background()
	hook, _, err := svc.Create(ctx, Input{Name: "ops", URL: "http://127.0.0.1:1", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	svc.fanOut(ctx, Event{Type: "apps.create"})
	ds, err := db.ListEventDeliveries(ctx, hook.ID, 10)
	if err != nil || len(ds) != 1 {
		t.Fatalf("deliveries %+v err %v", ds, err)
	}
	if _, err := svc.Replay(ctx, ds[0].ID); !errors.Is(err, ErrReplayPending) {
		t.Fatalf("pending replay: %v", err)
	}
	kill := func() {
		dl := ds[0]
		dl.State = store.EventDeliveryDead
		if err := db.UpdateEventDelivery(ctx, dl); err != nil {
			t.Fatal(err)
		}
	}
	kill()
	if _, err := svc.Replay(ctx, ds[0].ID); err != nil {
		t.Fatal(err)
	}
	kill()
	if _, err := svc.Replay(ctx, ds[0].ID); !errors.Is(err, ErrReplayCooldown) {
		t.Fatalf("second replay: %v", err)
	}
	now = now.Add(2 * time.Minute)
	if _, err := svc.Replay(ctx, ds[0].ID); err != nil {
		t.Fatalf("after the cooldown: %v", err)
	}
}
