package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestKeepSavedLimits(t *testing.T) {
	previous := []store.DesiredService{
		{Name: "a-web", Resources: &store.ServiceResources{MemoryBytes: 512, NanoCPUs: 2}},
		{Name: "a-db", Resources: &store.ServiceResources{MemoryBytes: 512, NanoCPUs: 2}},
	}
	services := []store.DesiredService{
		{Name: "a-web"},
		{Name: "a-db", Resources: &store.ServiceResources{MemoryBytes: 1024}},
		{Name: "a-new"},
	}
	keepSavedLimits(services, previous, false)
	if r := services[0].Resources; r == nil || r.MemoryBytes != 512 || r.NanoCPUs != 2 {
		t.Errorf("omitted limits = %+v, want the saved ones", r)
	}
	if r := services[1].Resources; r.MemoryBytes != 1024 || r.NanoCPUs != 2 {
		t.Errorf("file limit = %+v, want the file's memory and the saved CPU", r)
	}
	if services[2].Resources != nil {
		t.Errorf("new service got limits: %+v", services[2].Resources)
	}
}
