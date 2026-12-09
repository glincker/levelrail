package deploy

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type baseImageStore interface {
	ReplaceBaseImages(ctx context.Context, app string, rows []store.BaseImage) error
}

// recordBaseImages remembers what this build was made from. A reused image
// ran no build, so its earlier record stays. It never fails a deploy.
func (p *Pipeline) recordBaseImages(ctx context.Context, req Request, image string) {
	// ref: a8cd67566ae6
	st, ok := p.store.(baseImageStore)
	if !ok || req.baseImages == nil {
		return
	}
	now := time.Now()
	bases := req.baseImages.Bases()
	rows := make([]store.BaseImage, 0, len(bases))
	for _, b := range bases {
		rows = append(rows, store.BaseImage{
			Ref: b.Ref, Digest: b.Digest, Image: image,
			AttemptID: req.AttemptID, CommitSHA: req.CommitSHA, RecordedAt: now,
		})
	}
	if err := st.ReplaceBaseImages(ctx, req.ServiceName, rows); err != nil && p.logger != nil {
		p.logger.Warn("deploy: record base images failed", slog.String("service", req.ServiceName), slog.String("error", err.Error()))
	}
}
