package main

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
)

func TestDemandRingClearDropsOnlyThatArch(t *testing.T) {
	now := time.Now()
	r := &demandRing{maxAge: func(context.Context) time.Duration { return time.Hour }, nowFunc: func() time.Time { return now }}
	r.record(build.Demand{App: "a", Arch: "linux/arm64", At: now})
	r.record(build.Demand{App: "b", Arch: "linux/amd64", At: now})
	r.ClearElasticDemand("linux/arm64")
	got := r.ElasticDemands(context.Background())
	if len(got) != 1 || got[0].Arch != "linux/amd64" {
		t.Fatalf("demands %+v, want only the amd64 one left", got)
	}
}
