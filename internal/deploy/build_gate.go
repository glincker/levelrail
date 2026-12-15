package deploy

import (
	"context"
	"log/slog"

	"github.com/glincker/levelrail/internal/build"
)

// BuildGate vets an image a remote builder produced before it becomes desired state.
type BuildGate interface {
	CheckBuild(ctx context.Context, app, attemptID, recordID, digest, tier, nodeID string) error
}

// WithBuildGate refuses images from builders the environment disallows or whose signed record fails.
func WithBuildGate(g BuildGate) Option {
	return func(p *Pipeline) { p.buildGate = g }
}

// WithLocalBuildRecorder signs a record for each image the control plane builds itself.
func WithLocalBuildRecorder(f build.RecordSigner) Option {
	return func(p *Pipeline) { p.localRecorder = f }
}

// recordLocalBuild is best effort: without a record the image just falls back to the cosign check.
func (p *Pipeline) recordLocalBuild(ctx context.Context, app, tag, digest string, res *build.Result) {
	if p.localRecorder == nil || res.BuilderNodeID != "" || res.RecordID != "" || digest == "" {
		return
	}
	if _, err := p.localRecorder(ctx, build.RecordInput{App: app, Ref: tag, Tag: tag, Digest: digest, BuilderTrust: build.TrustServer}); err != nil {
		p.logger.Warn("deploy: local build record skipped", slog.String("service", app), slog.String("error", err.Error()))
	}
}
