package api

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/store"
)

// composeEnvEdits is the plain env a member holds that its compose file does not say. A value that
// comes from a ${VAR} is left to the variables, and one naming the source stack's hosts is not copied.
func composeEnvEdits(appID string, m store.DesiredService, base map[string]string) (carry map[string]string, pointsBack []string) {
	// ref: 952b02161393
	carry = map[string]string{}
	for _, k := range slices.Sorted(maps.Keys(m.Env)) {
		v := m.Env[k]
		written, inFile := base[k]
		if strings.HasPrefix(k, "SERVICE_") || storedAsSecretRef(m, k) || inFile && (written == v || strings.Contains(written, "$")) {
			continue
		}
		if strings.Contains(v, appID+"-") {
			pointsBack = append(pointsBack, k)
			continue
		}
		carry[k] = v
	}
	return carry, pointsBack
}

func composeBaseEnv(revision string) (map[string]compose.Environment, error) {
	file, err := compose.Parse([]byte(revision))
	if err != nil {
		return nil, fmt.Errorf("parse the source compose file: %w", err)
	}
	out := make(map[string]compose.Environment, len(file.Services))
	for key, svc := range file.Services {
		out[key] = svc.Environment
	}
	return out, nil
}

// composeCloneEnvironment is m's environment when the copy may join it: a protected one is not joined unapproved.
func (rt *Router) composeCloneEnvironment(ctx context.Context, m store.DesiredService) (id, name string, protected bool) {
	if m.EnvironmentID == "" || rt.environments == nil {
		return "", "", false
	}
	env, err := rt.environments.GetEnvironment(ctx, m.EnvironmentID)
	if err != nil || env.ProjectID != m.ProjectID {
		return "", "", false
	}
	return env.ID, env.Name, env.Protected
}

// composeCloneCarryNotes says in the preview what is carried beyond the compose file.
func (rt *Router) composeCloneCarryNotes(ctx context.Context, appID string, src composeCloneSource, copySecrets bool) []string {
	base, err := composeBaseEnv(src.rev.Compose)
	if err != nil {
		return nil
	}
	var notes []string
	for _, m := range src.members {
		carry, pointsBack := composeEnvEdits(appID, m, base[strings.TrimPrefix(m.Name, appID+"-")])
		if keys := strings.Join(slices.Sorted(maps.Keys(carry)), ", "); keys != "" {
			if copySecrets {
				notes = append(notes, m.Name+": edited plain variables are carried: "+keys)
			} else {
				notes = append(notes, m.Name+": edited plain variables are not carried without copy secrets: "+keys)
			}
		}
		if len(pointsBack) > 0 {
			notes = append(notes, m.Name+": not carried because they point at this stack: "+strings.Join(pointsBack, ", "))
		}
		switch _, name, protected := rt.composeCloneEnvironment(ctx, m); {
		case protected:
			notes = append(notes, m.Name+": the environment "+name+" is protected, the copy is not placed in it")
		case name != "":
			notes = append(notes, m.Name+": the copy is placed in the environment "+name)
		}
	}
	return notes
}

// carryComposeCloneSettings puts the copy of m in m's project and environment, then applies its env edits.
func (rt *Router) carryComposeCloneSettings(ctx context.Context, appID string, m store.DesiredService, clone *store.DesiredService, base map[string]string, copySecrets bool) error {
	if envID, _, protected := rt.composeCloneEnvironment(ctx, m); envID != "" && !protected {
		if err := rt.apps.UpdateServiceProject(ctx, clone.Name, m.ProjectID); err != nil {
			return fmt.Errorf("set project: %w", err)
		}
		if err := rt.environments.SetServiceEnvironment(ctx, clone.Name, envID); err != nil {
			return fmt.Errorf("set environment: %w", err)
		}
		clone.ProjectID, clone.EnvironmentID = m.ProjectID, envID
	}
	if !copySecrets {
		return nil
	}
	carry, _ := composeEnvEdits(appID, m, base)
	if len(carry) == 0 {
		return nil
	}
	withCarry := func(fresh store.DesiredService) store.DesiredService {
		env := maps.Clone(fresh.Env)
		if env == nil {
			env = map[string]string{}
		}
		maps.Copy(env, carry)
		fresh.Env = env
		return fresh
	}
	saved, err := rt.saveOwned(ctx, withCarry(*clone), withCarry)
	if err != nil {
		return fmt.Errorf("save env: %w", err)
	}
	*clone = saved
	return nil
}
