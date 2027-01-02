package api

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/glincker/levelrail/internal/store"
)

// promoteEnvChange is the env diff a protected promotion snapshots at
// request time, so approval applies what the requester saw.
type promoteEnvChange struct {
	Added   map[string]string `json:"added,omitempty"`
	Removed []string          `json:"removed,omitempty"`
	// Sensitive is the added keys the source marks sensitive, nil in a snapshot that did not record them.
	Sensitive []string `json:"sensitive"`
}

func (rt *Router) promoteEnvSnapshot(ctx context.Context, source, target store.DesiredService, include bool) (string, error) {
	if !include {
		return "", nil
	}
	d := buildPromoteDiff(source, target)
	c := promoteEnvChange{Added: make(map[string]string, len(d.EnvAdded)), Removed: d.EnvRemoved}
	for _, k := range d.EnvAdded {
		c.Added[k] = source.Env[k]
	}
	var err error
	if c.Sensitive, err = rt.sensitiveEnvKeys(ctx, source.Name, d.EnvAdded); err != nil {
		return "", err
	}
	b, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("marshal promote env snapshot: %w", err)
	}
	return string(b), nil
}

// applyPromoteEnvSnapshot applies a request-time env diff. Keys the target
// gained since the request keep their current value. It returns the keys it
// added and which of them were sensitive on the source at request time.
func applyPromoteEnvSnapshot(target *store.DesiredService, snapshot string) (added, sensitive []string, err error) {
	if snapshot == "" {
		return nil, nil, nil
	}
	var c promoteEnvChange
	if err := json.Unmarshal([]byte(snapshot), &c); err != nil {
		return nil, nil, fmt.Errorf("decode promote env snapshot: %w", err)
	}
	env := make(map[string]string, len(target.Env)+len(c.Added))
	for k, v := range target.Env {
		env[k] = v
	}
	for _, k := range c.Removed {
		delete(env, k)
	}
	for k, v := range c.Added {
		if _, exists := env[k]; !exists {
			env[k] = v
			added = append(added, k)
		}
	}
	target.Env = env
	if c.Sensitive == nil {
		return added, added, nil
	}
	return added, c.Sensitive, nil
}

// sensitiveEnvKeys returns the keys app marks sensitive, never nil without an error.
func (rt *Router) sensitiveEnvKeys(ctx context.Context, app string, keys []string) ([]string, error) {
	settings, err := rt.carriedEnvSettings(ctx, app)
	if err != nil {
		return nil, err
	}
	out := []string{}
	if settings == nil {
		return out, nil
	}
	for _, k := range keys {
		if settings.SensitiveOverrides[k] {
			out = append(out, k)
		}
	}
	return out, nil
}

// protectPromotedEnv flags the added keys on target that source marks sensitive, now or in sensitive.
// It runs before the values are saved, so they are never readable in between.
func (rt *Router) protectPromotedEnv(ctx context.Context, source, target string, added, sensitive []string) error {
	if len(added) == 0 {
		return nil
	}
	now, err := rt.sensitiveEnvKeys(ctx, source, added)
	if err != nil {
		return err
	}
	flags := map[string]bool{}
	for _, k := range added {
		if slices.Contains(now, k) || slices.Contains(sensitive, k) {
			flags[k] = true
		}
	}
	if len(flags) == 0 {
		return nil
	}
	// Held from read to save, so a concurrent settings change on target is not lost. Callers must not hold it.
	defer lockAppName(target)()
	return rt.mergeEnvSettings(ctx, target, &store.AppEnvSettings{SensitiveOverrides: flags})
}
