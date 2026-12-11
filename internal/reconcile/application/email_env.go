package application

import (
	"context"

	"github.com/glincker/levelrail/internal/secretmask"
)

const smtpPasswordEnv = "SMTP_PASSWORD" //nolint:gosec // an env var name, not a credential

// AppEmailEnv returns the SMTP_* env of an app's attached sending provider, nil when none is attached.
type AppEmailEnv func(ctx context.Context, appName string) (map[string]string, error)

// WithAppEmailEnv injects the attached provider's SMTP_* env at container create.
func WithAppEmailEnv(lookup AppEmailEnv) Option {
	// ref: e1b77617dcab
	return func(ctrl *Controller) { ctrl.appEmailEnv = lookup }
}

func (c *Controller) resolveEmailEnv(ctx context.Context) (map[string]string, error) {
	env, err := c.appEmailEnv(ctx, c.serviceName)
	if err != nil {
		return nil, &secretResolveError{err: err}
	}
	if len(env) == 0 {
		return nil, nil
	}
	if err := c.refuseReservedSecretOwner(); err != nil {
		return nil, err
	}
	if password := env[smtpPasswordEnv]; password != "" {
		secretmask.Label(secretmask.RefNamespace(c.serviceName), smtpPasswordEnv, password)
	}
	return env, nil
}
