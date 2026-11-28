package api

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/store"
)

const envContractSeedTimeout = 10 * time.Second

type envContractSeeder interface {
	MergeEnvContract(ctx context.Context, app string, rules []store.EnvContractRule) error
}

// envContractSeedRules turns every required compose reference (${VAR:?}) into a
// required rule on the member service, without touching rules already declared.
func envContractSeedRules(stack string, file *compose.File, source string) map[string][]store.EnvContractRule {
	out := map[string][]store.EnvContractRule{}
	for svcKey, keys := range compose.RequiredEnvKeys(file) {
		for _, k := range keys {
			out[stack+"-"+svcKey] = append(out[stack+"-"+svcKey], store.EnvContractRule{Key: k, Required: true, Source: source})
		}
	}
	return out
}

// seedEnvContract runs after a compose deploy was accepted and never fails it.
func (rt *Router) seedEnvContract(ctx context.Context, seeds map[string][]store.EnvContractRule) {
	seeder, ok := rt.apps.(envContractSeeder)
	if !ok || len(seeds) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), envContractSeedTimeout)
	defer cancel()
	for svc, rules := range seeds {
		if err := seeder.MergeEnvContract(ctx, svc, rules); err != nil {
			rt.logger.Warn("api: seed env contract failed", slog.String("service", svc), slog.String("error", err.Error()))
		}
	}
}

func envContractSeedSource(templateID string) string {
	if templateID != "" {
		return store.EnvContractSourceTemplate
	}
	return store.EnvContractSourceImport
}
