package api

import (
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/janitor"
)

func TestReclaimPlanChangesNamesOnlyRemovals(t *testing.T) {
	got := reclaimPlanChanges(janitor.Report{Stages: []janitor.StageResult{
		{Stage: janitor.StageContainers, Items: []janitor.Item{{Name: "old-web-1", SizeBytes: 3, Action: janitor.ActionWouldRemove}}},
		{Stage: janitor.StageVolumes, Items: []janitor.Item{
			{Name: "held", Action: janitor.ActionWouldQuarantine},
			{Name: "kept", Action: janitor.ActionKept},
			{Name: "gone", Action: janitor.ActionWouldRemove},
		}},
	}})
	want := []fixit.Change{{Label: "Stopped container: old-web-1", Bytes: 3}, {Label: "Volume: gone"}}
	if !slices.Equal(got, want) {
		t.Errorf("changes = %+v, want %+v", got, want)
	}
}
