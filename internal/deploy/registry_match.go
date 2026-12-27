package deploy

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// WithRegistryCredentialHostMatch lets an image deploy with no named credential use one saved for
// the image's registry host. enabled is read per deploy; without it matching stays off.
func WithRegistryCredentialHostMatch(enabled func(context.Context) bool) Option {
	// ref: 73dc4b910484
	return func(p *Pipeline) { p.matchCredentialByHost = enabled }
}

// pullCredentialID is the credential for digest lookup. A host match is never written to desired,
// so the image scan still runs and turning the setting off takes effect.
func (p *Pipeline) pullCredentialID(ctx context.Context, desired store.DesiredService, projectID string) (string, error) {
	if desired.RegistryCredentialID != "" || p.matchCredentialByHost == nil || !p.matchCredentialByHost(ctx) {
		return desired.RegistryCredentialID, nil
	}
	if projectID == projectUnresolved || !store.RegistryHostMatchAllowed(ctx, lookup(p.store), projectID) {
		return "", nil
	}
	cred, err := p.store.GetRegistryCredentialByHost(ctx, docker.RegistryHost(desired.Image))
	if errors.Is(err, store.ErrRegistryCredentialNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("find registry credential for %q: %w", desired.Image, err)
	}
	return cred.ID, nil
}

// projectUnresolved marks a failed project lookup so pullCredentialID uses no host match.
const projectUnresolved = "\x00unresolved"

// requestProjectID is the project whose team scopes host matching. The saved row wins, since the
// request's project can be a caller default for an app with no recorded project. A preview takes
// the parent's project from the request, since its own row may be stale.
func (p *Pipeline) requestProjectID(ctx context.Context, req Request, name string) string {
	if req.Preview && req.ProjectID != "" {
		return req.ProjectID
	}
	if g, ok := p.store.(interface {
		GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
	}); ok {
		row, err := g.GetDesiredService(ctx, name)
		switch {
		case err != nil && !errors.Is(err, store.ErrServiceNotFound):
			return projectUnresolved
		case err == nil && row != nil && row.ProjectID != "":
			return row.ProjectID
		}
	}
	if req.Stored != nil && req.Stored.ProjectID != "" {
		return req.Stored.ProjectID
	}
	return req.ProjectID
}

// appProjectID is the recorded project of the app a multi-service deploy joined, else the caller's.
func (p *Pipeline) appProjectID(ctx context.Context, appName, fallback string) (string, error) {
	app, err := p.apps.GetAppByName(ctx, appName)
	if err != nil && !errors.Is(err, store.ErrAppNotFound) {
		return "", fmt.Errorf("look up the app's project: %w", err)
	}
	if err == nil && app.ProjectID != "" {
		return app.ProjectID, nil
	}
	return fallback, nil
}

// lookup is nil when the store cannot resolve teams, which fails closed for a project app.
func lookup(v any) store.ProjectOrgLookup {
	l, _ := v.(store.ProjectOrgLookup)
	return l
}
