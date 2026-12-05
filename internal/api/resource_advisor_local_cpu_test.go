package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/resourceadvisor"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestResourceAdvisor_HostStealWithMeshOff(t *testing.T) {
	rt, db, tdb := newTestRouterWithTelemetry(t)
	rt.hostMemory = fixedHostMemory
	cookie := loginTestSession(t, rt, db)
	now := time.Now()
	busy, steal := 50.0, 60.0
	var samples []telemetry.Sample
	for at := now.Add(-2 * time.Hour); !at.After(now); at = at.Add(time.Minute) {
		samples = append(samples, telemetry.HostCPUSamples(telemetry.LocalNodeResourceID(""), at, telemetry.HostCPU{BusyPercent: &busy, StealPercent: &steal}, 2)...)
	}
	if err := tdb.WriteSamples(context.Background(), samples); err != nil {
		t.Fatal(err)
	}
	for _, f := range getAdvisorFindings(t, rt, cookie, "") {
		if f.Kind == resourceadvisor.KindHostCPUSteal {
			return
		}
	}
	t.Fatal("no host CPU steal finding on a single server with mesh off")
}
