package main

import (
	"path/filepath"
	"strings"
)

// The agent's own settings, the only ones a service install copies: a
// developer terminal often also holds control plane secrets under APP_*.
var (
	serviceEnvNames = map[string]bool{
		"APP_CONTROL_PLANE_ADDR": true, "APP_CA_FINGERPRINT": true, "APP_ALLOW_UNPINNED_ENROLL": true,
		"APP_DATA_DIR": true, "APP_LOG_LEVEL": true, "APP_DOCKER_BOOT_TIMEOUT": true, "APP_DOCKER_GUARD": true,
		"APP_BRAND_FILE": true, "APP_BRAND_SHORT_NAME": true, "APP_REMOTE_LOG_POLL": true,
	}
	serviceEnvPrefixes = []string{"APP_AGENT_", "APP_NODE_", "APP_DOCKER_GUARD_", "APP_INGRESS_TUNNEL_", "APP_MESH_"}
	// Paths resolve against System32 inside a service, so relative ones are made absolute.
	serviceEnvPaths = map[string]bool{
		"APP_AGENT_IDENTITY_FILE": true, "APP_DATA_DIR": true, "APP_MESH_KEY_FILE": true,
		"APP_AGENT_STORAGE_DIR": true, "APP_BRAND_FILE": true, "APP_DOCKER_GUARD_SOCKET": true,
	}
)

// serviceEnvironment picks the agent settings a service install copies from
// the installing terminal. Tokens and secrets never go to the registry.
func serviceEnvironment(environ []string, abs func(string) (string, error)) []string {
	var out []string
	for _, kv := range environ {
		name, value, ok := strings.Cut(kv, "=")
		if !ok || !serviceEnvAllowed(name) {
			continue
		}
		if serviceEnvPaths[name] && value != "" && !filepath.IsAbs(value) {
			if a, err := abs(value); err == nil {
				value = a
			}
		}
		out = append(out, name+"="+value)
	}
	return out
}

func serviceEnvAllowed(name string) bool {
	for _, secret := range []string{"TOKEN", "SECRET", "PASSWORD"} {
		if strings.Contains(name, secret) {
			return false
		}
	}
	if serviceEnvNames[name] {
		return true
	}
	for _, p := range serviceEnvPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func hasEnv(env []string, name string) bool {
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == name && v != "" {
			return true
		}
	}
	return false
}
