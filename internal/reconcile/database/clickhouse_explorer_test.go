package database

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/store"
)

func TestController_Reconcile_ClickHouse_ExplorerUser(t *testing.T) {
	tests := []struct {
		name, user, password string
		wantExec             bool
	}{
		{"created once ready", "main", "reader-test-value", true},
		{"no secret storage", "main", "", false},
		{"admin has the reserved name", "levelrail-explorer", "reader-test-value", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt := newFakeRuntime()
			desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineClickHouse, Version: "24.8"}
			c := New("main", &fakeStore{db: desired}, rt,
				WithClickHouseCredentials(&ClickHouseCredentials{Username: tt.user, Password: "admin-test-value"}),
				WithClickHouseExplorer(tt.password, explorerTestSettings))
			if _, err := c.Reconcile(context.Background()); err != nil {
				t.Fatalf("Reconcile() error = %v", err)
			}
			if got := rt.execWithInputCalls > 0; got != tt.wantExec {
				t.Errorf("exec calls = %d, want any = %v", rt.execWithInputCalls, tt.wantExec)
			}
			for _, v := range rt.lastCreateSpec.Env {
				if tt.password != "" && v == tt.password {
					t.Error("explorer password must not be in the container env")
				}
			}
		})
	}
}

func explorerTestSettings(context.Context) (dbviewer.Limits, time.Duration) {
	return dbviewer.Limits{Timeout: time.Second, MaxRows: 1, MaxBytes: 1, MaxMemoryBytes: 1}, time.Minute
}

func TestController_ClickHouseExplorer_CachesCheck(t *testing.T) {
	rt := newFakeRuntime()
	shared := NewSharedState()
	now := time.Unix(1000, 0)
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineClickHouse, Version: "24.8"}
	// The controller is rebuilt every pass, as in the running control plane.
	pass := func(password string) int {
		t.Helper()
		before := rt.execWithInputCalls
		c := New("main", &fakeStore{db: desired}, rt, WithSharedState(shared),
			WithClickHouseCredentials(&ClickHouseCredentials{Username: "main", Password: "admin-test-value"}),
			WithClickHouseExplorer(password, explorerTestSettings))
		c.now = func() time.Time { return now }
		if _, err := c.Reconcile(context.Background()); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
		return rt.execWithInputCalls - before
	}
	if pass("first-value") == 0 {
		t.Fatal("first pass must check")
	}
	if n := pass("first-value"); n != 0 {
		t.Fatalf("cached pass ran %d execs", n)
	}
	if pass("second-value") == 0 {
		t.Fatal("a new password must check at once")
	}
	now = now.Add(2 * time.Minute)
	if pass("second-value") == 0 {
		t.Fatal("must check again after the interval")
	}
	shared.Retain(nil)
	if pass("second-value") == 0 {
		t.Fatal("a forgotten database must check again")
	}
}
