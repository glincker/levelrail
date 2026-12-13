package experimental

// Toggleable reports whether f applies the moment it is switched, with no
// restart (the mcp-http gate is checked per request). Every other feature is saved at once but wired at startup.
func Toggleable(f Feature) bool {
	return f == ResourceAdvisor || f == AIChat || f == CLIConsole || f == MobileAPI || f == SAMLSCIM || f == GitPush || f == IaC || f == Canvas || f == TrafficAnalytics || f == MacOSAgent || f == MCPHTTP || f == DynamoDB || f == Mail
}

// defaultOn lists live toggles that are on until Settings switches them off.
// A feature joins it only after its proof is recorded; a stored choice always wins.
var defaultOn = map[Feature]bool{GitPush: true, IaC: true}

// DefaultOn reports whether f is on until a Settings choice says otherwise.
func DefaultOn(f Feature) bool { return defaultOn[f] && Toggleable(f) }

// ToggleableList returns every feature Settings may switch, sorted.
func ToggleableList() []Feature {
	out := []Feature{}
	for _, f := range All() {
		if Toggleable(f) {
			out = append(out, f)
		}
	}
	return out
}

// EnvSeedsOnly reports whether the environment only sets f's default, so a Settings choice wins.
func EnvSeedsOnly(f Feature) bool { return f == Mail }

// dropEnvDefault forgets the env value once a choice exists; mu must be held.
func dropEnvDefault(f Feature) {
	if EnvSeedsOnly(f) {
		load()
		delete(enabled, f)
	}
}

// SetRuntime records the Settings choice for a feature. A live feature applies
// now; a startup-wired one only records the choice (see Pending). It never
// turns off a feature the environment enables.
func SetRuntime(f Feature, on bool) {
	mu.Lock()
	defer mu.Unlock()
	dropEnvDefault(f)
	desired[f] = on
	chosen[f] = true
	if Toggleable(f) {
		runtime[f] = on
	}
}

// ApplyAtBoot records the stored choice for f and makes it the active state,
// before startup wiring reads Enabled.
func ApplyAtBoot(f Feature, on bool) {
	mu.Lock()
	defer mu.Unlock()
	dropEnvDefault(f)
	desired[f] = on
	chosen[f] = true
	runtime[f] = on
}

// Pending reports whether f is saved in a state a restart has yet to apply.
func Pending(f Feature) bool {
	mu.Lock()
	defer mu.Unlock()
	load()
	if Toggleable(f) {
		return false
	}
	return (desired[f] || enabled[f]) != (enabled[f] || runtime[f])
}

// EnabledByEnv reports whether the environment alone switches f on.
func EnabledByEnv(f Feature) bool {
	mu.Lock()
	defer mu.Unlock()
	load()
	return enabled[f]
}

// ApplyRemote makes the server's Settings switches the active state for this
// process, so a CLI or MCP session follows the control plane, not its own env.
func ApplyRemote(on map[Feature]bool) {
	mu.Lock()
	defer mu.Unlock()
	for _, f := range All() {
		dropEnvDefault(f)
		chosen[f] = true
		runtime[f] = on[f]
	}
}
