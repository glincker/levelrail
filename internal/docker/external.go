package docker

import (
	"context"
	"errors"
	"fmt"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
)

// ErrExternalContainer refuses a change to a container that belongs to an external app.
var ErrExternalContainer = errors.New("docker: container belongs to an external app and is not changed")

// ExternalApp names containers the control plane shows but never owns: a whole
// compose project, or one container when Project is empty.
type ExternalApp struct {
	Project   string
	Container string
}

// Matches reports whether a container is part of the external app. A container
// Levelrail created never is, whatever its other labels say.
func (e ExternalApp) Matches(name string, labels map[string]string) bool {
	if LevelrailOwned(labels) {
		return false
	}
	if e.Project != "" {
		return labels[composeProjectLabel] == e.Project
	}
	return e.Container != "" && strings.TrimPrefix(name, "/") == e.Container
}

// ComposeService is the compose service a container was started for, empty without one.
func ComposeService(labels map[string]string) string { return labels[composeServiceLabel] }

// ExternalAppSource lists the external apps recorded right now.
type ExternalAppSource func(ctx context.Context) ([]ExternalApp, error)

// SetExternalApps makes the client refuse to change external containers and hides them
// from prefix lookups. Call it before any controller starts.
func (c *Client) SetExternalApps(src ExternalAppSource) { c.external = src }

type externalAccessKey struct{}

// WithExternalAccess marks an operator's own start or stop of an external app. Removal is never allowed.
func WithExternalAccess(ctx context.Context) context.Context {
	return context.WithValue(ctx, externalAccessKey{}, true)
}

func (c *Client) isExternal(ctx context.Context, name string, labels map[string]string) (bool, error) {
	// Our own containers skip the lookup, so the hot path costs nothing.
	if c.external == nil || LevelrailOwned(labels) {
		return false, nil
	}
	apps, err := c.external(ctx)
	if err != nil {
		return false, fmt.Errorf("docker: list external apps: %w", err)
	}
	for _, a := range apps {
		if a.Matches(name, labels) {
			return true, nil
		}
	}
	return false, nil
}

// guardExternal fails closed: when ownership cannot be read, the container is left alone.
func (c *Client) guardExternal(ctx context.Context, id string) error {
	if c.external == nil {
		return nil
	}
	resp, err := c.containerInspect(ctx, id)
	if cerrdefs.IsNotFound(err) {
		return nil
	}
	var labels map[string]string
	if resp.Config != nil {
		labels = resp.Config.Labels
	}
	name := resp.Name
	if err != nil {
		// Name and labels decide ownership, so a field the SDK cannot decode must not block the change.
		basics, rawErr := c.containerBasics(ctx, id)
		if rawErr != nil {
			return fmt.Errorf("docker: inspect container %s before a change: %w", id, err)
		}
		name, labels = basics.Name, basics.Config.Labels
	}
	external, err := c.isExternal(ctx, name, labels)
	if err != nil {
		return err
	}
	if external {
		return fmt.Errorf("%w: %s", ErrExternalContainer, strings.TrimPrefix(name, "/"))
	}
	return nil
}

// guardExternalRun is guardExternal for a start or stop, which the operator may ask for.
func (c *Client) guardExternalRun(ctx context.Context, id string) error {
	if allowed, _ := ctx.Value(externalAccessKey{}).(bool); allowed {
		return nil
	}
	return c.guardExternal(ctx, id)
}

func (c *Client) withoutExternal(ctx context.Context, in []container.Summary) ([]container.Summary, error) {
	if c.external == nil {
		return in, nil
	}
	out := make([]container.Summary, 0, len(in))
	for _, s := range in {
		external, err := c.isExternal(ctx, containerSummaryName(s), s.Labels)
		if err != nil {
			return nil, err
		}
		if !external {
			out = append(out, s)
		}
	}
	return out, nil
}
