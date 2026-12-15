package apiclient

import (
	"fmt"
	"strings"
)

// Each action route is spelled out in full so a path search finds it; a path built from the action name would hide it.
func actionTemplate(kind, action string) string {
	// ref: 65298b1f5ea8
	switch kind + " " + action {
	case "compose start":
		return "/api/v1/apps/%s/compose/services/%s/start"
	case "compose stop":
		return "/api/v1/apps/%s/compose/services/%s/stop"
	case "compose restart":
		return "/api/v1/apps/%s/compose/services/%s/restart"
	case "queue pause":
		return "/api/v1/builds/queue/pause"
	case "queue resume":
		return "/api/v1/builds/queue/resume"
	case "queue drain":
		return "/api/v1/builds/queue/drain"
	case "finding dismiss":
		return "/api/v1/resource-advisor/findings/%s/dismiss"
	case "finding snooze":
		return "/api/v1/resource-advisor/findings/%s/snooze"
	case "finding restore":
		return "/api/v1/resource-advisor/findings/%s/restore"
	case "rollout pause":
		return "/api/v1/agent-update/rollout/pause"
	case "rollout resume":
		return "/api/v1/agent-update/rollout/resume"
	case "rollout abort":
		return "/api/v1/agent-update/rollout/abort"
	}
	return ""
}

// actionPath fills the escaped ids into the route registered for the kind and action.
func actionPath(kind, action string, ids ...string) (string, error) {
	tmpl := actionTemplate(kind, action)
	if tmpl == "" {
		return "", fmt.Errorf("unknown action %q", action)
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = PathEscape(id)
	}
	if n := strings.Count(tmpl, "%s"); n != len(ids) {
		return "", fmt.Errorf("action %q needs %d ids", action, n)
	}
	return fmt.Sprintf(tmpl, args...), nil
}
