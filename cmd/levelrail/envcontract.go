package main

import (
	"context"
	"errors"
	"log/slog"
	"os"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/envcontract"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// envContractHook adapts the gate to the deploy pipeline's hook.
type envContractHook struct{ gate envcontract.Gate }

func (h envContractHook) BeforeDeploy(ctx context.Context, app, attemptID string, env map[string]spec.EnvVar) error {
	overlay := envcontract.Env{}
	for k, v := range env {
		switch {
		case v.Secret || v.Vault != nil || v.SecretRef != nil:
			overlay[k] = envcontract.OpaqueEntry(true)
		case v.From != "":
			overlay[k] = envcontract.OpaqueEntry(false)
		default:
			overlay[k] = envcontract.PlainEntry(v.Value)
		}
	}
	return h.gate.Check(ctx, app, attemptID, overlay)
}

func envContractDeployOptions(db *store.DB, logger *slog.Logger) []deploy.Option {
	return []deploy.Option{deploy.WithEnvContract(newEnvContractHook(db, logger, os.LookupEnv))}
}

func newEnvContractHook(db *store.DB, logger *slog.Logger, lookup func(string) (string, bool)) envContractHook {
	settings := runtimesettings.New(db, lookup)
	gate := envcontract.Gate{
		Mode: func(ctx context.Context) string { return settings.String(ctx, runtimesettings.KeyEnvContractMode) },
		Rules: func(ctx context.Context, app string) ([]envcontract.Rule, error) {
			rows, err := db.ListEnvContract(ctx, app)
			out := make([]envcontract.Rule, 0, len(rows))
			for _, r := range rows {
				out = append(out, envcontract.Rule{Key: r.Key, Required: r.Required, Format: r.Format, Secret: r.Secret})
			}
			return out, err
		},
		Base: func(ctx context.Context, app string) (envcontract.Env, error) {
			svc, err := db.GetDesiredService(ctx, app)
			if errors.Is(err, store.ErrServiceNotFound) {
				return envcontract.Env{}, nil
			}
			if err != nil {
				return nil, err
			}
			// A declared secret counts only when a value is stored, as in the API check.
			keys, err := db.ListSecretKeys(ctx, app)
			if err != nil {
				return nil, err
			}
			return envcontract.FromParts(svc.Env, storedSecretNames(store.SecretEnvNames(svc.SecretEnv), keys), envOpaqueNames(svc)), nil
		},
		Record: func(ctx context.Context, app, _ string, v []envcontract.Violation) {
			keys := make([]string, 0, len(v))
			for _, x := range v {
				keys = append(keys, x.Key)
			}
			err := db.AddAppEvent(ctx, store.AppEvent{AppName: app, Kind: store.AppEventEnvContract, Keys: keys,
				Title: "Env contract not met at deploy", Detail: envcontract.Describe(v)})
			if err != nil {
				logger.Warn("env contract: record app event failed", slog.String("app", app), slog.String("error", err.Error()))
			}
		},
	}
	return envContractHook{gate: gate}
}

// storedSecretNames keeps the declared names that have a stored value.
func storedSecretNames(declared []string, keys []store.SecretKeyInfo) []string {
	have := make(map[string]bool, len(keys))
	for _, k := range keys {
		have[k.Key] = true
	}
	var out []string
	for _, n := range declared {
		if have[n] {
			out = append(out, n)
		}
	}
	return out
}

func envOpaqueNames(svc *store.DesiredService) []string {
	var out []string
	for k := range svc.DatabaseEnv {
		out = append(out, k)
	}
	for k := range svc.VaultEnv {
		out = append(out, k)
	}
	return out
}
