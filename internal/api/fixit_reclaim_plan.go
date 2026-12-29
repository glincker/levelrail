package api

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/janitor"
)

// janitorReclaimPlan names everything the disk fix's janitor pass would remove.
func (rt *Router) janitorReclaimPlan(ctx context.Context) ([]fixit.Change, error) {
	// ref: e957f91cf97f
	rep, err := rt.janitor.Run(ctx, janitor.Options{Trigger: janitor.TriggerDiskFix, Force: true, DryRun: true})
	if err != nil {
		return nil, fmt.Errorf("cleanup preview: %w", err)
	}
	return reclaimPlanChanges(rep), nil
}

var reclaimStageLabels = map[janitor.Stage]string{
	janitor.StageContainers: "Stopped container",
	janitor.StageImages:     "Dangling image",
	janitor.StageBuildCache: "Build cache",
	janitor.StageVolumes:    "Volume",
	janitor.StageAttempts:   "Deploy history of",
	janitor.StageTokens:     "API tokens",
}

func reclaimPlanChanges(rep janitor.Report) []fixit.Change {
	out := []fixit.Change{}
	for _, s := range rep.Stages {
		for _, it := range s.Items {
			if it.Action != janitor.ActionWouldRemove {
				continue
			}
			label := reclaimStageLabels[s.Stage]
			if label == "" {
				label = string(s.Stage)
			}
			out = append(out, fixit.Change{Label: label + ": " + it.Name, Detail: it.Detail, Bytes: it.SizeBytes})
		}
	}
	return out
}
