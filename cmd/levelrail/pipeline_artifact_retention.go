package main

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/cleanup"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

// artifactRetention gives the cleanup center the artifact index and the archive store.
type artifactRetention struct {
	db    *store.DB
	files *pipeline.ArtifactStore
}

func (a artifactRetention) Artifacts(ctx context.Context) ([]cleanup.ArtifactRef, error) {
	// ref: 092e69533620
	rows, err := a.db.ListRetainableArtifacts(ctx)
	if err != nil {
		return nil, fmt.Errorf("list artifacts: %w", err)
	}
	out := make([]cleanup.ArtifactRef, 0, len(rows))
	for _, r := range rows {
		out = append(out, cleanup.ArtifactRef{ID: r.ID, RunID: r.RunID, ProjectID: r.ProjectID, StoragePath: r.StoragePath, Size: r.SizeBytes, CreatedAt: r.CreatedAt})
	}
	return out, nil
}

func (a artifactRetention) Limits(ctx context.Context) (map[string]cleanup.ArtifactLimit, error) {
	rows, err := a.db.ListProjectArtifactRetention(ctx)
	if err != nil {
		return nil, fmt.Errorf("list project limits: %w", err)
	}
	out := make(map[string]cleanup.ArtifactLimit, len(rows))
	for id, r := range rows {
		out[id] = cleanup.ArtifactLimit{KeepRuns: r.KeepRuns, KeepDays: r.KeepDays}
	}
	return out, nil
}

// Remove deletes the archive first, so a failed file delete leaves the index row for the next pass.
func (a artifactRetention) Remove(ctx context.Context, ref cleanup.ArtifactRef) error {
	if err := a.files.Remove(ref.StoragePath); err != nil {
		return fmt.Errorf("remove archive: %w", err)
	}
	return a.db.DeletePipelineArtifact(ctx, ref.ID)
}
