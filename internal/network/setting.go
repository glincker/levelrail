package network

import "strings"

// EnvMeshEnabled pins the mesh on or off and wins over the saved setting.
const EnvMeshEnabled = "APP_MESH_ENABLED"

// Sources of the effective mesh setting.
const (
	SettingSourceEnv      = "env"
	SettingSourceSettings = "settings"
	SettingSourceDefault  = "default"
	SettingSourceProfile  = "profile"
)

// ParseEnabled reads a mesh env value; known is false for a value that is neither true nor false.
func ParseEnabled(v string) (on, known bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true, true
	case "", "0", "false", "no", "off":
		return false, true
	}
	return false, false
}

// ResolveEnabled picks whether the mesh should run: env pins, else the saved
// choice, else off. An unrecognised env value means off.
func ResolveEnabled(lookup func(string) (string, bool), saved, savedSet bool) (enabled bool, source string) {
	return ResolveEnabledWithProfile(lookup, saved, savedSet, false)
}

// ResolveEnabledWithProfile is ResolveEnabled with the server profile's mesh
// default in place of a bare off: env, then saved, then the profile.
func ResolveEnabledWithProfile(lookup func(string) (string, bool), saved, savedSet, profileDefault bool) (enabled bool, source string) {
	if v, ok := lookup(EnvMeshEnabled); ok && strings.TrimSpace(v) != "" {
		on, _ := ParseEnabled(v)
		return on, SettingSourceEnv
	}
	if savedSet {
		return saved, SettingSourceSettings
	}
	if profileDefault {
		return true, SettingSourceProfile
	}
	return false, SettingSourceDefault
}
