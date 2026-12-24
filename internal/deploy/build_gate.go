package deploy

import (
	"context"
	"fmt"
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

// GateRecorder is the optional part of AttemptRecorder that marks an attempt a gate has not passed.
type GateRecorder interface {
	SetDeployAttemptGateBlocked(ctx context.Context, id string, blocked bool) error
}

func (p *Pipeline) setGateBlocked(ctx context.Context, req Request, blocked bool) error {
	r, ok := p.attempts.(GateRecorder)
	if !ok || req.AttemptID == "" {
		return nil
	}
	if err := r.SetDeployAttemptGateBlocked(ctx, req.AttemptID, blocked); err != nil {
		return fmt.Errorf("deploy: service %q: record gate state: %w", req.ServiceName, err)
	}
	return nil
}

// gated marks the attempt before check runs and clears it only on a pass, so a
// crash or cancel in the middle leaves the image marked as not vetted.
func (p *Pipeline) gated(ctx context.Context, req Request, check func() error) error {
	if err := p.setGateBlocked(ctx, req, true); err != nil {
		return err
	}
	if err := check(); err != nil {
		return fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	return p.setGateBlocked(ctx, req, false)
}

// vetBuild runs the build gate and the supply chain gate on a finished build.
func (p *Pipeline) vetBuild(ctx context.Context, req Request, res *build.Result) error {
	if p.buildGate == nil && p.supplyChain == nil {
		return nil
	}
	return p.gated(ctx, req, func() error {
		if p.buildGate != nil {
			if err := p.buildGate.CheckBuild(ctx, req.ServiceName, req.AttemptID, res.RecordID, res.Digest, res.BuilderTrust, res.BuilderNodeID); err != nil {
				return err
			}
		}
		if p.supplyChain != nil {
			return p.supplyChain.AfterBuild(ctx, req.ServiceName, req.AttemptID, res.Attestations)
		}
		return nil
	})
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
