package api

import (
	"context"
	"strings"

	"github.com/glincker/levelrail/internal/build"
)

// buildDriverView is one driver a runner offers with what it can do.
type buildDriverView struct {
	Name         string                   `json:"name"`
	Capabilities build.DriverCapabilities `json:"capabilities"`
}

// driverCapabilitiesFor states the capabilities of a known driver without a live client, so a node view needs no round trip.
func driverCapabilitiesFor(name string) build.DriverCapabilities {
	switch strings.ToLower(name) {
	case BuildDriverBuildah:
		return build.DriverCapabilities{StageEvents: true, PerStageCache: true, Cancel: true, Rootless: true, Platforms: []string{"linux/amd64", "linux/arm64"}}
	case BuildDriverKo:
		return build.DriverCapabilities{StageEvents: true, Cancel: true, Rootless: true, Platforms: []string{"linux/amd64", "linux/arm64"}}
	}
	return build.InfoForDriver(name).Capabilities
}

// runnerDriverViews lists what a runner offers; no advertised driver means buildkit, and the control plane runs the selected engine.
func runnerDriverViews(n build.NodeInfo, effective string) []buildDriverView {
	names := n.Drivers
	if n.Local {
		names = []string{effective}
	}
	if len(names) == 0 {
		names = []string{build.DriverBuildKit}
	}
	out := make([]buildDriverView, 0, len(names))
	for _, name := range names {
		out = append(out, buildDriverView{Name: strings.ToLower(name), Capabilities: driverCapabilitiesFor(name)})
	}
	return out
}

// effectiveBuildDriver is the engine build.driver selects, buildkit when unset.
func (rt *Router) effectiveBuildDriver(ctx context.Context) string {
	if rs := rt.RuntimeSettings(); rs != nil {
		if d := strings.ToLower(strings.TrimSpace(rs.String(ctx, KeyBuildDriver))); d != "" {
			return d
		}
	}
	return build.DriverBuildKit
}

// buildDriverPick says which node the placement picks for a build of the effective driver, and why.
func (rt *Router) buildDriverPick(ctx context.Context, nodes []build.NodeInfo, driver string, policy build.Policy) (nodeID, reason string) {
	if rs := rt.RuntimeSettings(); rs != nil {
		policy = placementPolicy(ctx, rs, policy)
		policy.Strategy = build.ParseStrategy(rs.String(ctx, KeyBuildRunnerStrategy))
	}
	d := build.ChooseBuildNode(nodes, build.Query{Driver: driver}, policy)
	return d.Node, d.Reason
}

// driverSkipReason is why a runner is skipped for the effective driver alone, empty when it offers it.
func driverSkipReason(n build.NodeInfo, driver string) string {
	if n.Local || n.OffersDriver(driver) {
		return ""
	}
	return build.SkipReasonDriverMissing + " " + driver
}
