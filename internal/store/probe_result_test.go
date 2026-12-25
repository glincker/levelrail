package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestProbeResultsTrimmedAndSelfHealSingleField(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "nginx", Port: 80}); err != nil {
		t.Fatal(err)
	}
	base := time.Unix(1000, 0).UTC()
	for i := range 4 {
		p := ProbeResult{App: "web", Kind: "liveness", Target: "web-1", Outcome: "fail", At: base.Add(time.Duration(i) * time.Second)}
		if err := db.SaveProbeResult(ctx, p, 2); err != nil {
			t.Fatal(err)
		}
		p.RestartSkipped = true
		if err := db.SaveProbeResult(ctx, p, 2); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.ListProbeResults(ctx, 10)
	if err != nil || len(got) != 2 || !got[1].RestartSkipped || !got[1].At.Equal(base.Add(3*time.Second)) {
		t.Fatalf("probe results = %+v, %v", got, err)
	}

	if err := db.UpdateServiceHealth(ctx, "web", &ServiceHealth{Readiness: &ServiceProbe{Path: "/ready"}}); err != nil {
		t.Fatal(err)
	}
	for _, override := range []string{SelfHealOff, ""} {
		if err := db.SetServiceSelfHealOverride(ctx, "web", override); err != nil {
			t.Fatal(err)
		}
		svc, err := db.GetDesiredService(ctx, "web")
		if err != nil || svc.Health.SelfHealOverride != override || svc.Health.Readiness == nil || svc.Health.Readiness.Path != "/ready" {
			t.Fatalf("after %q: %+v, %v", override, svc.Health, err)
		}
	}
	if err := db.UpdateServiceHealth(ctx, "web", nil); err != nil {
		t.Fatal(err)
	}
	for _, override := range []string{SelfHealOff, ""} {
		if err := db.SetServiceSelfHealOverride(ctx, "web", override); err != nil {
			t.Fatal(err)
		}
	}
	if svc, err := db.GetDesiredService(ctx, "web"); err != nil || svc.Health != nil {
		t.Fatalf("cleared switch must leave no health: %+v, %v", svc.Health, err)
	}
}

func TestUpdateServiceHealthIf(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	mine := &ServiceHealth{Readiness: &ServiceProbe{Path: "/mine"}}
	if _, err := db.UpdateServiceHealthIf(ctx, "web", nil, mine); !errors.Is(err, ErrServiceNotFound) {
		t.Fatalf("missing app error = %v, want ErrServiceNotFound", err)
	}
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "web:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	theirs := &ServiceHealth{Readiness: &ServiceProbe{Path: "/theirs"}}
	if ok, err := db.UpdateServiceHealthIf(ctx, "web", nil, theirs); err != nil || !ok {
		t.Fatalf("matching write = %v, %v, want true", ok, err)
	}
	if ok, err := db.UpdateServiceHealthIf(ctx, "web", nil, mine); err != nil || ok {
		t.Fatalf("stale write = %v, %v, want false", ok, err)
	}
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil || svc.Health == nil || svc.Health.Readiness.Path != "/theirs" {
		t.Fatalf("health = %+v (err %v), want the first write kept", svc.Health, err)
	}
}
