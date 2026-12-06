package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestAgentSignInStore(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "signin.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	now := time.Now().UTC().Truncate(time.Millisecond)
	lim := AgentSignInLimits{PendingMax: 3, PerIPMax: 2, PerIPSpan: time.Hour}
	create := func(id, ip string, at time.Time) error {
		return db.CreateAgentSignInRequest(ctx, AgentSignInRequest{
			ID: id, DeviceCodeHash: "d-" + id, UserCodeHash: "u-" + id, Channel: "cli", Name: id, ClientKind: "other",
			RequestedAbilities: []string{"read"}, IP: ip, PollInterval: 5 * time.Second, CreatedAt: at, ExpiresAt: at.Add(10 * time.Minute),
		}, lim)
	}
	for _, step := range []struct {
		id, ip string
		want   error
	}{{"a", "ip1", nil}, {"b", "ip1", nil}, {"c", "ip1", ErrAgentSignInIPLimit}, {"d", "ip2", nil}, {"e", "ip3", ErrAgentSignInPendingFull}} {
		if err := create(step.id, step.ip, now); !errors.Is(err, step.want) {
			t.Fatalf("create %s = %v, want %v", step.id, err, step.want)
		}
	}

	got, err := db.AgentSignInByDeviceHash(ctx, "d-a")
	if err != nil || got.ID != "a" || got.Status != AgentSignInPending || !got.ExpiresAt.Equal(now.Add(10*time.Minute)) {
		t.Fatalf("by device hash = %+v, %v", got, err)
	}
	if got, err = db.AgentSignInByUserCodeHash(ctx, "u-b"); err != nil || got.ID != "b" {
		t.Fatalf("by user hash = %+v, %v", got, err)
	}
	if _, err := db.AgentSignInByDeviceHash(ctx, "nope"); !errors.Is(err, ErrAgentSignInNotFound) {
		t.Fatalf("unknown hash = %v", err)
	}

	for _, p := range []struct {
		after    time.Duration
		slow     bool
		interval time.Duration
	}{{0, false, 0}, {time.Second, true, 10 * time.Second}, {2 * time.Second, true, 15 * time.Second}, {20 * time.Second, false, 0}} {
		slow, interval, err := db.PaceAgentSignInPoll(ctx, "a", now.Add(p.after), 15*time.Second)
		if err != nil || slow != p.slow || interval != p.interval {
			t.Fatalf("poll at %s = %v %s %v", p.after, slow, interval, err)
		}
	}

	if err := db.RedeemAgentSignIn(ctx, "a", "agt_1", now); !errors.Is(err, ErrAgentSignInState) {
		t.Fatalf("redeem pending = %v", err)
	}
	approve := AgentSignInDecision{Approve: true, DecidedBy: "u1", GrantedAbilities: []string{"read"}, LifetimeDays: 7}
	if err := db.DecideAgentSignIn(ctx, "a", approve, now); err != nil {
		t.Fatal(err)
	}
	if err := db.DecideAgentSignIn(ctx, "a", AgentSignInDecision{DecidedBy: "u2"}, now); !errors.Is(err, ErrAgentSignInState) {
		t.Fatalf("second decision = %v", err)
	}
	if err := db.RedeemAgentSignIn(ctx, "a", "agt_1", now); err != nil {
		t.Fatal(err)
	}
	if err := db.RedeemAgentSignIn(ctx, "a", "agt_2", now); !errors.Is(err, ErrAgentSignInState) {
		t.Fatalf("second redeem = %v", err)
	}

	late := now.Add(11 * time.Minute)
	if err := db.DecideAgentSignIn(ctx, "b", approve, late); !errors.Is(err, ErrAgentSignInState) {
		t.Fatalf("decide lapsed = %v", err)
	}
	if pending, err := db.ListPendingAgentSignIns(ctx, late); err != nil || len(pending) != 0 {
		t.Fatalf("lapsed pending = %+v, %v", pending, err)
	}

	for i, wantDead := range []bool{false, true} {
		dead, err := db.RecordAgentSignInFailedLookup(ctx, "d", 2)
		if err != nil || dead != wantDead {
			t.Fatalf("failed lookup %d = %v, %v", i, dead, err)
		}
	}
	if err := db.DecideAgentSignIn(ctx, "d", approve, now); !errors.Is(err, ErrAgentSignInState) {
		t.Fatalf("decide locked = %v", err)
	}

	if err := create("f", "ip1", now.Add(2*time.Hour)); err != nil {
		t.Fatalf("after the window = %v", err)
	}
	if _, err := db.AgentSignInByDeviceHash(ctx, "d-a"); !errors.Is(err, ErrAgentSignInNotFound) {
		t.Fatalf("lapsed row not pruned: %v", err)
	}
}
