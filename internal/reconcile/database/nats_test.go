package database

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

func TestNATSStartScriptRefusesNoPassword(t *testing.T) {
	for _, tls := range []bool{false, true} {
		s := natsStartScript(tls)
		for _, want := range []string{"NATS_PASSWORD", "authorization", "exit 1", "127.0.0.1:8222"} {
			if !strings.Contains(s, want) {
				t.Errorf("tls=%v: script lacks %q", tls, want)
			}
		}
		if got := strings.Contains(s, "tls {"); got != tls {
			t.Errorf("tls=%v: tls block = %v", tls, got)
		}
	}
}

func TestController_Reconcile_NATS_BlockedWithoutCredentials(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "events", Engine: store.EngineNATS, Version: "2.15-alpine"}
	res, err := New("events", &fakeStore{db: desired}, rt).Reconcile(context.Background())
	if err == nil && conditionOf(t, res).Status == reconcile.ConditionTrue {
		t.Fatalf("started without a password: %+v", res)
	}
	if rt.createCalls != 0 {
		t.Fatalf("creates = %d", rt.createCalls)
	}
}

func TestNATSAddressingAndVersions(t *testing.T) {
	if p, ok := ContainerPort(store.EngineNATS); !ok || p != 4222 {
		t.Fatalf("ContainerPort = %d, %v", p, ok)
	}
	for field, want := range map[string]bool{"url": true, "password": true, "username": true, "database": false} {
		if got := SupportsField(store.EngineNATS, field); got != want {
			t.Errorf("SupportsField(nats, %s) = %v, want %v", field, got, want)
		}
	}
	if ValidateEngineVersion(store.EngineNATS, "2.15-alpine") != nil || ValidateEngineVersion(store.EngineNATS, "latest") == nil {
		t.Error("nats needs a pinned alpine tag")
	}
}
