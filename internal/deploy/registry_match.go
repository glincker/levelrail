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
func (p *Pipeline) pullCredentialID(ctx context.Context, desired store.DesiredService) (string, error) {
	if desired.RegistryCredentialID != "" || p.matchCredentialByHost == nil || !p.matchCredentialByHost(ctx) {
		return desired.RegistryCredentialID, nil
	}
	if !store.RegistryHostMatchAllowed(ctx, p.store, desired.ProjectID) {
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
