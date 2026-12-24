package api

import (
	"context"
	"log/slog"
	"strconv"

	"github.com/glincker/levelrail/internal/exposure"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// firewallSSHPorts is the saved SSH port list, else the ports read from the environment at start.
func (rt *Router) firewallSSHPorts(ctx context.Context) []int {
	// ref: f8158190d40b
	if saved := rt.savedSSHPorts(ctx); len(saved) > 0 {
		return saved
	}
	return rt.hostFirewallSSHPorts
}

func (rt *Router) savedSSHPorts(ctx context.Context) []int {
	items, _, err := rt.runtimeSettings.SavedList(ctx, runtimesettings.KeyFirewallSSHPorts)
	if err != nil {
		// The ports known at start stay protected; dropping them could lock SSH out.
		rt.logger.Warn("api: saved SSH ports unreadable", slog.String("error", err.Error()))
		return rt.hostFirewallSSHPorts
	}
	var ports []int
	for _, it := range items {
		if p, err := strconv.Atoi(it); err == nil {
			ports = append(ports, p)
		}
	}
	return ports
}

// attachSSHPortSource makes the exposure lockout guard protect the saved ports too.
func (rt *Router) attachSSHPortSource() {
	exposure.SetLiveProtected(func() []int { return rt.savedSSHPorts(context.Background()) })
}
