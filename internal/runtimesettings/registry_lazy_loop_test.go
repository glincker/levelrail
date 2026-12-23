package runtimesettings

import (
	"encoding/json"
	"testing"
	"time"
)

func TestLazyLoopWakeSetting(t *testing.T) {
	ctx := t.Context()
	svc := New(newFakeStore(), envOf(nil))
	if got := svc.LazyLoopWake(ctx); got != 15*time.Second {
		t.Fatalf("default = %s", got)
	}
	for _, bad := range []string{`"500ms"`, `"11m"`} {
		if _, err := svc.Set(ctx, KeyLazyLoopWakeInterval, json.RawMessage(bad), "t"); err == nil {
			t.Errorf("%s accepted outside the range", bad)
		}
	}
	if _, err := svc.Set(ctx, KeyLazyLoopWakeInterval, json.RawMessage(`"3s"`), "t"); err != nil {
		t.Fatal(err)
	}
	if got := svc.LazyLoopWake(ctx); got != 3*time.Second {
		t.Fatalf("saved value not read live: %s", got)
	}
	for env, want := range map[string]time.Duration{"1ns": time.Second, "99h": 10 * time.Minute, "30s": 30 * time.Second} {
		seeded := New(newFakeStore(), envOf(map[string]string{"APP_LAZY_LOOP_WAKE_INTERVAL": env}))
		if got := seeded.LazyLoopWake(ctx); got != want {
			t.Errorf("env %s gives %s, want %s", env, got, want)
		}
	}
	var none *Service
	if none.LazyLoopWake(ctx) != 15*time.Second {
		t.Error("nil service must fall back to the default")
	}
}

func TestLazyLoopWakeSeesWritesOnSameService(t *testing.T) {
	ctx := t.Context()
	svc := New(newFakeStore(), envOf(nil))
	_ = svc.LazyLoopWake(ctx)
	if _, err := svc.Set(ctx, KeyLazyLoopWakeInterval, json.RawMessage(`"45s"`), "t"); err != nil {
		t.Fatal(err)
	}
	if got := svc.LazyLoopWake(ctx); got != 45*time.Second {
		t.Fatalf("write not seen by the loop getter: %s", got)
	}
}
