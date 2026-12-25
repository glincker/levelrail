package deploy

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestReleaserGateVerdicts(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name       string
		verdict    GateVerdict
		wantStatus string
		wantRun    bool
		wantExpiry bool
	}{
		{"open", GateOpen, store.DeployAttemptStatusSucceeded, true, false},
		{"wait", GateWait, store.DeployAttemptStatusHeld, false, false},
		{"expired", GateExpired, store.DeployAttemptStatusFailed, false, true},
		{"superseded", GateSuperseded, store.DeployAttemptStatusSuperseded, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hs := newFakeHeldStore()
			id, err := HoldForNode(ctx, hs, "web", "web:2", store.DeployAttemptSourceImage,
				HeldRequest{Kind: HeldKindImage, Image: "web:2"}, NodeWait{NodeName: "worker-b", ExpiresAt: time.Now().Add(time.Hour)}, "note")
			if err != nil {
				t.Fatal(err)
			}
			if got := hs.attempts[id].Reason; got != "NodeOffline: server worker-b is offline note" {
				t.Fatalf("reason = %q", got)
			}
			ran, expired := false, false
			r := Releaser{
				Store: hs, Freeze: fakeFreezeStore{},
				Handlers: map[string]ReleaseHandler{HeldKindImage: func(context.Context, store.DeployAttempt, HeldRequest) error {
					ran = true
					return nil
				}},
				Gate:    func(context.Context, store.DeployAttempt, bool) (GateVerdict, string) { return tc.verdict, "why" },
				Expired: func(context.Context, store.DeployAttempt, string) { expired = true },
			}
			if _, err := r.ReleaseDue(ctx); err != nil {
				t.Fatal(err)
			}
			if hs.attempts[id].Status != tc.wantStatus || ran != tc.wantRun || expired != tc.wantExpiry {
				t.Fatalf("status = %s ran = %v expired = %v", hs.attempts[id].Status, ran, expired)
			}
		})
	}
}

// One long replay must not hold up the others, and each is claimed before its row says running.
func TestReleaserSpawnsEachReplay(t *testing.T) {
	ctx := context.Background()
	hs := newFakeHeldStore()
	for _, svc := range []string{"api", "web"} {
		if _, err := HoldDeploy(ctx, hs, svc, svc+":2", store.DeployAttemptSourceImage, HeldRequest{Kind: HeldKindImage}, FreezeStatus{}); err != nil {
			t.Fatal(err)
		}
	}
	var spawned []func()
	owned, ran := map[string]bool{}, 0
	r := Releaser{
		Store: hs, Freeze: fakeFreezeStore{},
		Handlers: map[string]ReleaseHandler{HeldKindImage: func(_ context.Context, a store.DeployAttempt, _ HeldRequest) error {
			if !owned[a.ID] {
				t.Errorf("%s ran unclaimed", a.ServiceName)
			}
			ran++
			return nil
		}},
		Own: func(id string) func() {
			if hs.attempts[id].Status != store.DeployAttemptStatusHeld {
				t.Errorf("claimed after the row was already %s", hs.attempts[id].Status)
			}
			owned[id] = true
			return func() { delete(owned, id) }
		},
		Spawn: func(run func()) { spawned = append(spawned, run) },
	}
	if n, err := r.ReleaseDue(ctx); err != nil || n != 2 || ran != 0 || len(spawned) != 2 {
		t.Fatalf("started %d, %v; ran %d, spawned %d", n, err, ran, len(spawned))
	}
	for _, run := range spawned {
		run()
	}
	if ran != 2 || len(owned) != 0 {
		t.Fatalf("ran %d, still claimed %v", ran, owned)
	}
	for _, a := range hs.attempts {
		if a.Status != store.DeployAttemptStatusSucceeded {
			t.Errorf("%s = %s, want succeeded", a.ServiceName, a.Status)
		}
	}
}
