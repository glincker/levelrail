package api

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// errEmailProviderInUse marks a provider change that attached apps would not survive.
var errEmailProviderInUse = errors.New("provider is attached to apps")

type emailProviderUsers interface {
	ListAppsUsingEmailProvider(ctx context.Context, providerID string) ([]string, error)
}

func (rt *Router) appsUsingProvider(ctx context.Context, id string) ([]string, error) {
	// ref: 17676d704126
	users, ok := rt.emailProviders.(emailProviderUsers)
	if !ok {
		return nil, nil
	}
	apps, err := users.ListAppsUsingEmailProvider(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list apps using email provider: %w", err)
	}
	return apps, nil
}

// storedEmailSecret reads a provider's credential, preferring a value about to be written.
func (rt *Router) storedEmailSecret(ctx context.Context, p store.EmailProvider, incoming map[string]string) func(string) (string, error) {
	return func(key string) (string, error) {
		if v := incoming[key]; v != "" {
			return v, nil
		}
		v, err := rt.emailSecrets.Resolve(ctx, store.EmailProviderSecretsKey(p.Role, p.ID), key)
		if errors.Is(err, secrets.ErrValueNotFound) {
			return "", nil
		}
		return v, err
	}
}

// refuseBreakingAttached refuses turning a working provider into one attached apps cannot use.
func (rt *Router) refuseBreakingAttached(ctx context.Context, old, next store.EmailProvider, incoming map[string]string) error {
	apps, err := rt.appsUsingProvider(ctx, old.ID)
	if err != nil || len(apps) == 0 || rt.emailSecrets == nil {
		return err
	}
	before, err := appSMTPFor(old, rt.storedEmailSecret(ctx, old, nil))
	if err != nil {
		return nil // already unusable, so the change cannot make it worse
	}
	after, err := appSMTPFor(next, rt.storedEmailSecret(ctx, next, incoming))
	if err == nil && before.Password != "" && after.Password == "" {
		err = fmt.Errorf("%w: the credential would be dropped", errAppSMTPIncomplete)
	}
	if err != nil {
		return fmt.Errorf("%w (%s); detach it first: %s", errEmailProviderInUse, strings.Join(apps, ", "), err.Error())
	}
	return nil
}

// refuseDroppingAttached refuses removing a provider that apps still use.
func (rt *Router) refuseDroppingAttached(ctx context.Context, id string) error {
	apps, err := rt.appsUsingProvider(ctx, id)
	if err != nil || len(apps) == 0 {
		return err
	}
	return fmt.Errorf("%w (%s); detach it first", errEmailProviderInUse, strings.Join(apps, ", "))
}
