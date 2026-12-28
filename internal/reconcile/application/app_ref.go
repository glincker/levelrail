package application

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strconv"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func hasAppRefs(env map[string]string) bool {
	// ref: c76809387d2f
	for _, v := range env {
		if spec.AppRefPattern.MatchString(v) {
			return true
		}
	}
	return false
}

// AppRefValue is what consumer gets for target's url or internal_url. It stays inside one project.
// autoHost gives the generated hostname used when the target has no domain of its own; nil means none.
func AppRefValue(consumer, target *store.DesiredService, field string, autoHost func(app string) (string, bool)) (string, error) {
	if target.ProjectID != consumer.ProjectID {
		return "", fmt.Errorf("app %q is in another project", target.Name)
	}
	// Apps outside every project share nothing, unless they are parts of one app.
	if target.ProjectID == "" && target.Name != consumer.Name && (target.AppID == "" || target.AppID != consumer.AppID) {
		return "", fmt.Errorf("app %q is in no project, put both apps in one project first", target.Name)
	}
	if field == spec.AppRefInternalURL {
		// Only apps of one group share a network, so no other name would resolve.
		if target.AppID == "" || target.AppID != consumer.AppID {
			return "", fmt.Errorf("app %q is not on the same private network, use its url", target.Name)
		}
		return "http://" + net.JoinHostPort(serviceAlias(target), strconv.Itoa(target.Port)), nil
	}
	if len(target.Domains) > 0 {
		return "https://" + target.Domains[0], nil
	}
	if autoHost != nil {
		if host, ok := autoHost(target.Name); ok && host != "" {
			return "https://" + host, nil
		}
	}
	return "", fmt.Errorf("app %q has no domain yet", target.Name)
}

// expandAppRefs replaces references in plain values of env: the app's own and the shared ones it inherits.
// desired is not changed. A reference in a shared value that cannot resolve stays as written, so one
// project variable never blocks every app; in the app's own value it fails the deploy.
func (c *Controller) expandAppRefs(ctx context.Context, desired *store.DesiredService, env map[string]string, shared ...map[string]string) error {
	for key, value := range env {
		if !spec.AppRefPattern.MatchString(value) {
			continue
		}
		own := desired.Env[key] == value
		if !own && !slices.ContainsFunc(shared, func(m map[string]string) bool { return m[key] == value }) {
			continue
		}
		expanded, err := c.expandAppRefValue(ctx, desired, value)
		switch {
		case err == nil:
			env[key] = expanded
		case own:
			return fmt.Errorf("env var %q: %w", key, err)
		default:
			slog.Warn("application: shared env var keeps its app reference", slog.String("app", desired.Name), slog.String("key", key), slog.String("error", err.Error()))
		}
	}
	return nil
}

func (c *Controller) expandAppRefValue(ctx context.Context, desired *store.DesiredService, raw string) (string, error) {
	var auto func(string) (string, bool)
	if c.autoHost != nil {
		auto = func(app string) (string, bool) { return c.autoHost(ctx, app) }
	}
	var failed error
	out := spec.AppRefPattern.ReplaceAllStringFunc(raw, func(token string) string {
		m := spec.AppRefPattern.FindStringSubmatch(token)
		target, err := c.store.GetDesiredService(ctx, m[1])
		if err != nil {
			failed = fmt.Errorf("app %q: %w", m[1], err)
			return token
		}
		value, err := AppRefValue(desired, target, m[2], auto)
		if err != nil {
			failed = err
			return token
		}
		return value
	})
	return out, failed
}
