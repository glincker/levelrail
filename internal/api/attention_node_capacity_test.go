package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/nodecapacity"
)

func TestCapacityCause(t *testing.T) {
	metric := func(name string, level nodecapacity.Level) nodecapacity.MetricStatus {
		return nodecapacity.MetricStatus{Name: name, Level: level}
	}
	tests := []struct {
		name string
		st   nodecapacity.Status
		want string
	}{
		{"disk", nodecapacity.Status{Worst: nodecapacity.LevelCritical, Metrics: []nodecapacity.MetricStatus{
			metric(nodecapacity.MetricDisk, nodecapacity.LevelCritical), metric(nodecapacity.MetricMemory, nodecapacity.LevelWarn),
		}}, nodecapacity.MetricDisk},
		{"memory", nodecapacity.Status{Worst: nodecapacity.LevelWarn, Metrics: []nodecapacity.MetricStatus{
			metric(nodecapacity.MetricDisk, nodecapacity.LevelOK), metric(nodecapacity.MetricMemory, nodecapacity.LevelWarn),
		}}, nodecapacity.MetricMemory},
		{"no metrics", nodecapacity.Status{Worst: nodecapacity.LevelWarn}, ""},
	}
	for _, tt := range tests {
		if got := capacityCause(tt.st); got != tt.want {
			t.Errorf("%s: cause = %q, want %q", tt.name, got, tt.want)
		}
	}
}
