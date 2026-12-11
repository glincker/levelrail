package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

type fakeVolSvcs struct{ svcs []store.DesiredService }

func (f fakeVolSvcs) ListDesiredServices(context.Context) ([]store.DesiredService, error) {
	return f.svcs, nil
}

type fakeVolWriter struct{ got []telemetry.Sample }

func (f *fakeVolWriter) WriteSamples(_ context.Context, s []telemetry.Sample) error {
	f.got = append(f.got, s...)
	return nil
}

func TestVolumeUsageSamplesEveryNode(t *testing.T) {
	w := &fakeVolWriter{}
	v := &volumeUsage{
		node: func(_ context.Context, nodeID string) (volumeNode, error) {
			switch nodeID {
			case "n2":
				return volumeNode{total: 200, free: 20, volumes: []docker.NamedVolume{{Name: "app-far-data", SizeBytes: 70}}}, nil
			case "off":
				return volumeNode{}, errors.New("not connected")
			}
			return volumeNode{total: 200, free: 100, volumes: []docker.NamedVolume{{Name: "app-web-data", SizeBytes: 50}, {Name: "app-web-nosize", SizeBytes: -1}}}, nil
		},
		services: fakeVolSvcs{svcs: []store.DesiredService{
			{Name: "web", Volumes: []store.ServiceVolume{{Name: "app-web-data"}, {Name: "app-web-nosize"}}},
			{Name: "far", NodeID: "n2", Volumes: []store.ServiceVolume{{Name: "app-far-data"}}},
			{Name: "gone", NodeID: "off", Volumes: []store.ServiceVolume{{Name: "app-gone-data"}}},
		}},
		writer: w,
	}
	err := v.sample(context.Background(), time.Unix(0, 0))
	if err == nil || !strings.Contains(err.Error(), "off") {
		t.Fatalf("want the unreachable node reported, got %v", err)
	}
	got := map[string]float64{}
	for _, s := range w.got {
		got[s.ResourceID+" "+s.Metric] = s.Value
	}
	// History is keyed by the logical name the API takes.
	if len(got) != 6 || got["volume:web/data volume_used_bytes"] != 50 || got["volume:far/data volume_used_bytes"] != 70 || got["volume:far/data volume_free_bytes"] != 20 {
		t.Fatalf("unexpected samples: %v", got)
	}
}
