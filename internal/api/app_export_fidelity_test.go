package api

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestExportInput_CarriesMountModeAndNamesDroppedContainers(t *testing.T) {
	t.Parallel()
	rt, _ := newTestRouter(t)
	out := rt.exportInput(context.Background(), "shop", []store.DesiredService{{
		Name: "shop-web", Image: "a:1", Replicas: 3,
		Volumes:        []store.ServiceVolume{{Name: "shop-web-data", ContainerPath: "/data", ReadOnly: true}},
		DependsOn:      []string{"shop-migrate"},
		Health:         &store.ServiceHealth{DependsOnCompleted: []string{"shop-migrate"}},
		Sidecars:       []spec.Sidecar{{Name: "s", Image: "s:1"}},
		InitContainers: []spec.InitContainer{{Name: "i", Command: []string{"true"}}},
	}})[0]
	if !out.Volumes[0].ReadOnly {
		t.Error("read-only volume lost")
	}
	if len(out.DependsOnCompleted) != 1 || out.DependsOnCompleted[0] != "migrate" {
		t.Errorf("completed deps = %v", out.DependsOnCompleted)
	}
	notes := strings.Join(out.Unsupported, "\n")
	for _, want := range []string{"init containers", "sidecar containers", "not 3"} {
		if !strings.Contains(notes, want) {
			t.Errorf("warnings are missing %q: %s", want, notes)
		}
	}
}
