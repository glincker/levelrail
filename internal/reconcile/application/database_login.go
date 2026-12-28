package application

import (
	"context"
	"fmt"
	"net/url"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// asLinkLogin swaps the owner credential for the app's own role. It never falls back to the owner.
func (c *Controller) asLinkLogin(ctx context.Context, ref store.DatabaseEnvRef, value string) (string, error) {
	// ref: 8000ae621c79
	switch ref.Field {
	case "username":
		return ref.Login, nil
	case "password", "url", "read_url", "direct_url":
	default:
		return value, nil
	}
	if c.secretResolver == nil {
		return "", fmt.Errorf("database %q: no secrets are configured for the login %q", ref.Database, ref.Login)
	}
	if err := secrets.AppNamespace(ref.Database); err != nil {
		return "", fmt.Errorf("database %q: %w", ref.Database, err)
	}
	password, err := c.secretResolver.Resolve(ctx, ref.Database, store.LinkRolePasswordKey(ref.Login))
	if err != nil {
		return "", fmt.Errorf("database %q: password of login %q: %w", ref.Database, ref.Login, err)
	}
	if ref.Field == "password" {
		return password, nil
	}
	u, err := url.Parse(value)
	if err != nil {
		return "", fmt.Errorf("database %q: connection url for login %q is not readable", ref.Database, ref.Login)
	}
	u.User = url.UserPassword(ref.Login, password)
	return u.String(), nil
}
