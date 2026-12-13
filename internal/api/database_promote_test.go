package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestPromotePreflightLagGate(t *testing.T) {
	d := &store.DesiredDatabase{Name: "db", Engine: store.EnginePostgres}
	on := func(c store.DatabaseCopy) store.DatabaseCopy { return c }
	for _, tc := range []struct {
		lag   int64
		ready bool
	}{{5, true}, {31, false}} {
		lag := tc.lag
		copies := []store.DatabaseCopy{{NodeID: "n1", Role: store.DatabaseCopyReplica, State: store.DatabaseCopyStreaming, LagSeconds: &lag}}
		res, _ := promotePreflight(d, copies, "n1", string(store.FenceHolderStopped), 30, nil, on)
		if res.Ready != tc.ready {
			t.Fatalf("lag %d: ready=%v want %v", tc.lag, res.Ready, tc.ready)
		}
	}
}
