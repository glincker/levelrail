package application

import (
	"context"
	"fmt"
	"net"
	"strconv"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func hasAppRefs(env map[string]string) bool {
	for _, v := range env {
		if spec.AppRefPattern.MatchString(v) {
			return true
		}
	}
	return false
}

// AppRefValue is what consumer gets for target's url or internal_url. It stays inside one project.
func AppRefValue(consumer, target *store.DesiredService, field string) (string, error) {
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
	if len(target.Domains) == 0 {
		return "", fmt.Errorf("app %q has no domain yet", target.Name)
	}
	return "https://" + target.Domains[0], nil
}

// expandAppRefs replaces references in the app's own plain values inside env; desired is not changed.
func (c *Controller) expandAppRefs(ctx context.Context, desired *store.DesiredService, env map[string]string) error {
	for key, raw := range desired.Env {
		if env[key] != raw || !spec.AppRefPattern.MatchString(raw) {
			continue
		}
		var failed error
		env[key] = spec.AppRefPattern.ReplaceAllStringFunc(raw, func(token string) string {
			m := spec.AppRefPattern.FindStringSubmatch(token)
			target, err := c.store.GetDesiredService(ctx, m[1])
			if err != nil {
				failed = fmt.Errorf("app %q: %w", m[1], err)
				return token
			}
			value, err := AppRefValue(desired, target, m[2])
			if err != nil {
				failed = err
				return token
			}
			return value
		})
		if failed != nil {
			return fmt.Errorf("env var %q: %w", key, failed)
		}
	}
	return nil
}
