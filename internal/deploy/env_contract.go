package deploy

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/spec"
)

// EnvContractHook checks the app's declared env contract before anything is
// built. A non-nil error stops the deploy and the previous release keeps serving.
type EnvContractHook interface {
	BeforeDeploy(ctx context.Context, app, attemptID string, env map[string]spec.EnvVar) error
}

// WithEnvContract enables the deploy-time env contract gate.
func WithEnvContract(h EnvContractHook) Option {
	return func(p *Pipeline) { p.envContract = h }
}

func (p *Pipeline) checkEnvContract(ctx context.Context, req Request) error {
	if p.envContract == nil {
		return nil
	}
	if err := p.envContract.BeforeDeploy(ctx, req.ServiceName, req.AttemptID, req.Service.Env); err != nil {
		return fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	return nil
}
