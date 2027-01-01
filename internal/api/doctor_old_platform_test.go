package api

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/spec"
)

type oldPlatformRuntime struct {
	docker.Runtime
	fakeStats
	list []docker.ContainerState
}

func (f oldPlatformRuntime) ListByPrefix(context.Context, string) ([]docker.ContainerState, error) {
	return f.list, nil
}

func (f oldPlatformRuntime) Stats(ctx context.Context, id string) (docker.ContainerStats, error) {
	return f.fakeStats.Stats(ctx, id)
}

func TestDoctorCheckOldPlatform(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		list   []docker.ContainerState
		status string
		says   string
	}{
		{"leftover coolify", []docker.ContainerState{{ID: "a", Name: "coolify", Running: true}, {ID: "b", Name: "coolify-db", Running: true}},
			doctorStatusWarn, "(2 containers), using 300"},
		{"stopped coolify", []docker.ContainerState{{ID: "a", Name: "coolify"}}, doctorStatusOK, ""},
		{"an owned app with that name", []docker.ContainerState{{ID: "a", Name: "coolify-clone", Running: true, Labels: map[string]string{spec.InstanceLabelKey: "i"}}},
			doctorStatusOK, ""},
		{"unrelated containers", []docker.ContainerState{{ID: "a", Name: "web", Running: true}}, doctorStatusOK, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, _ := newDoctorTestRouter(t)
			fake := oldPlatformRuntime{fakeStats: fakeStats{"a": 100 << 20, "b": 200 << 20}, list: tt.list}
			rt.execRuntime = func(string) (docker.Runtime, error) { return fake, nil }
			c := rt.doctorCheckOldPlatform(t.Context())
			if c.Status != tt.status || !strings.Contains(c.Message, tt.says) {
				t.Errorf("check = %+v, want %s containing %q", c, tt.status, tt.says)
			}
		})
	}
}
