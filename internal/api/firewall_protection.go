package api

import (
	"context"
	"net/http"
	"os"
	"runtime"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/demo"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/edgefw"
	"github.com/glincker/levelrail/internal/hostfw"
	"github.com/glincker/levelrail/internal/localmode"
)

// What the ingress sees as the visitor's address.
const (
	clientAddrsReal         = "real"
	clientAddrsLoopback     = "loopback"
	clientAddrsTrustedProxy = "trusted_proxy"
	clientAddrsProxy        = "proxy_hidden"
	clientAddrsDocker       = "docker_hidden"
)

// Replaced in tests.
var (
	protectionGOOS        = runtime.GOOS
	protectionInContainer = demo.InContainer
)

type protectionHostFirewall struct {
	// Supported is false off Linux, where the operating system's own firewall is not read or changed.
	Supported bool           `json:"supported"`
	Backend   hostfw.Backend `json:"backend,omitempty"`
	Active    bool           `json:"active"`
	Managed   bool           `json:"managed"`
}

type protectionResource struct {
	OS            string `json:"os"`
	InContainer   bool   `json:"in_container"`
	LocalInstance bool   `json:"local_instance"`
	ManagedVM     bool   `json:"managed_vm"`
	// WebFirewall counts what is switched on; the firewall itself always runs in front of the domains.
	RulesEnabled    int                    `json:"rules_enabled"`
	BotProtection   bool                   `json:"bot_protection"`
	AutoBans        bool                   `json:"auto_bans"`
	AttackMode      bool                   `json:"attack_mode"`
	HostFirewall    protectionHostFirewall `json:"host_firewall"`
	ClientAddresses string                 `json:"client_addresses"`
	// OpenPorts counts app ports reachable beyond this machine, which skip the web firewall.
	OpenPorts int `json:"open_ports"`
}

// clientAddresses says whether address rules can tell visitors apart on this install.
func (rt *Router) clientAddresses(ctx context.Context) string {
	if localmode.Enabled(os.Getenv) {
		return clientAddrsLoopback
	}
	if len(trustedProxyPrefixes()) > 0 {
		return clientAddrsTrustedProxy
	}
	if s, err := rt.ingressSettings.GetIngressSettings(ctx); err == nil && s.TLSTerminatedUpstream {
		return clientAddrsProxy
	}
	if protectionInContainer() && vmBackedEngine(rt.detectRuntimeInfo(ctx).Kind) {
		return clientAddrsDocker
	}
	return clientAddrsReal
}

// vmBackedEngine is true for engines that run containers in a VM and relay published ports into it.
func vmBackedEngine(k docker.RuntimeKind) bool {
	return slices.Contains([]docker.RuntimeKind{docker.RuntimeKindDockerDesktop, docker.RuntimeKindColima, docker.RuntimeKindLima,
		docker.RuntimeKindOrbStack, docker.RuntimeKindRancherDesktop}, k)
}

// handleFirewallProtection handles GET /api/v1/firewall/protection: what guards this install, read only.
func (rt *Router) handleFirewallProtection(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rules, err := rt.edgeFW.loadRules(ctx)
	if err != nil {
		rt.internalError(w, "api: firewall protection failed", err)
		return
	}
	st := rt.edgeFW.engine.CurrentSettings()
	res := protectionResource{OS: protectionGOOS, InContainer: protectionInContainer(), LocalInstance: localmode.Enabled(os.Getenv),
		BotProtection: st.BotMode != edgefw.ModeOff || st.AIBotMode != edgefw.ModeOff, AutoBans: st.BansEnabled,
		AttackMode: st.AttackActive(time.Now()), ClientAddresses: rt.clientAddresses(ctx)}
	res.ManagedVM, _ = managedVM()
	for _, rule := range rules {
		if rule.Enabled {
			res.RulesEnabled++
		}
	}
	// A container sees its own network namespace, so its firewall tools say nothing about the host.
	if protectionGOOS == "linux" && !res.InContainer {
		h := rt.hostFirewallStatus(ctx)
		res.HostFirewall = protectionHostFirewall{Supported: true, Backend: h.Backend, Active: h.Active, Managed: h.Managed}
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		rt.internalError(w, "api: firewall protection failed", err)
		return
	}
	chain := rt.reachChain(ctx)
	for i := range svcs {
		ports, perr := rt.reachPorts(ctx, &svcs[i], chain)
		if perr != nil {
			rt.internalError(w, "api: firewall protection failed", perr)
			return
		}
		for _, p := range ports {
			if p.SkipsFirewall {
				res.OpenPorts++
			}
		}
	}
	writeJSON(w, http.StatusOK, res)
}
