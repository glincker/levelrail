package api

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type envCodeInherited struct {
	Key    string `json:"key"`
	Source string `json:"source"`
}

// envCodeInheritedKeys maps each name a shared tier gives the app to the tier that wins,
// in the reconciler's order: organization, project, then environment. Values are never kept.
func (rt *Router) envCodeInheritedKeys(ctx context.Context, svc *store.DesiredService) (map[string]string, error) {
	// ref: 387db308f8d0
	out := map[string]string{}
	add := func(source string, plain map[string]string, secretKeys []string) {
		for k, v := range plain {
			if svc.Labels[spec.NoSharedDatabaseEnvLabel] != "" && source != envSourceEnvironment && spec.IsDatabaseEnv(k, v) {
				continue
			}
			out[k] = source
		}
		for _, k := range secretKeys {
			out[k] = source
		}
	}
	if svc.ProjectID != "" && svc.Labels[spec.NoSharedEnvLabel] == "" && rt.projects != nil {
		project, err := rt.projects.GetProject(ctx, svc.ProjectID)
		if err != nil && !errors.Is(err, store.ErrProjectNotFound) {
			return nil, fmt.Errorf("load project: %w", err)
		}
		if err == nil && project.OrgID != "" && rt.organizations != nil {
			vars, verr := rt.organizations.ListOrganizationEnvVars(ctx, project.OrgID)
			keys, kerr := rt.organizations.ListOrganizationSecretEnvKeys(ctx, project.OrgID)
			if err := errors.Join(verr, kerr); err != nil {
				return nil, fmt.Errorf("list organization env: %w", err)
			}
			add(envSourceOrganization, vars, keys)
		}
		if err == nil {
			vars, verr := rt.projects.ListProjectEnvVars(ctx, project.ID)
			keys, kerr := rt.projects.ListProjectSecretEnvKeys(ctx, project.ID)
			if err := errors.Join(verr, kerr); err != nil {
				return nil, fmt.Errorf("list project env: %w", err)
			}
			add(envSourceProject, vars, keys)
		}
	}
	if svc.EnvironmentID != "" && rt.environments != nil {
		vars, verr := rt.environments.ListEnvironmentEnvVars(ctx, svc.EnvironmentID)
		keys, kerr := rt.environments.ListEnvironmentSecretEnvKeys(ctx, svc.EnvironmentID)
		if err := errors.Join(verr, kerr); err != nil {
			return nil, fmt.Errorf("list environment env: %w", err)
		}
		add(envSourceEnvironment, vars, keys)
	}
	return out, nil
}

// envCodeApplyInherited moves names a shared tier provides from missing to inherited.
func envCodeApplyInherited(res *envCodeScanResponse, inherited map[string]string) {
	found := map[string]string{}
	res.Missing = slices.DeleteFunc(res.Missing, func(m envCodeMissing) bool {
		source, ok := inherited[m.Key]
		if ok {
			found[m.Key] = source
		}
		return ok
	})
	for _, k := range slices.Sorted(maps.Keys(found)) {
		res.Inherited = append(res.Inherited, envCodeInherited{Key: k, Source: found[k]})
	}
}
