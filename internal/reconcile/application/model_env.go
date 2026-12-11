package application

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

// ModelAttachmentStore lists the models attached to an app. *store.DB satisfies it.
type ModelAttachmentStore interface {
	ListAppModelAttachments(ctx context.Context, appName string) ([]store.AppModelAttachment, error)
	GetModel(ctx context.Context, name string) (*store.Model, error)
}

// WithModelAttachments injects each attached model's address, name and key at container create.
func WithModelAttachments(s ModelAttachmentStore, baseURL func(store.Model) string) Option {
	// ref: 16461f97f6b6
	return func(ctrl *Controller) { ctrl.modelAttachments, ctrl.modelBaseURL = s, baseURL }
}

func (c *Controller) resolveModelEnv(ctx context.Context) (map[string]string, error) {
	list, err := c.modelAttachments.ListAppModelAttachments(ctx, c.serviceName)
	if err != nil {
		return nil, fmt.Errorf("list attached models: %w", err)
	}
	if len(list) == 0 {
		return nil, nil
	}
	if c.secretResolver == nil {
		return nil, &secretResolveError{err: errors.New("attached models need secrets, which are not configured")}
	}
	if err := c.refuseReservedSecretOwner(); err != nil {
		return nil, err
	}
	env := map[string]string{}
	for _, a := range list {
		m, err := c.modelAttachments.GetModel(ctx, a.ModelName)
		if err != nil {
			return nil, fmt.Errorf("attached model %q: %w", a.ModelName, err)
		}
		url := c.modelBaseURL(*m)
		if url == "" {
			return nil, fmt.Errorf("attached model %q has no reachable address", a.ModelName)
		}
		key, err := c.secretResolver.Resolve(ctx, c.serviceName, a.SecretKey())
		if err != nil {
			return nil, &secretResolveError{err: fmt.Errorf("resolve key of attached model %q: %w", a.ModelName, err)}
		}
		secretmask.Label(secretmask.RefNamespace(c.serviceName), a.SecretKey(), key)
		env[a.EnvPrefix+"_BASE_URL"] = url
		env[a.EnvPrefix+"_NAME"] = m.ModelRef
		env[a.EnvPrefix+"_API_KEY"] = key
	}
	return env, nil
}
