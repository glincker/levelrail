package api

import (
	"log/slog"
	"net"
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/nas/discover"
)

// Why a scan cannot see the local network.
const (
	nasLimitedContainer = "container_network"
	nasLimitedNoSubnet  = "no_private_network"
)

var nasLimitedMessages = map[string]string{
	nasLimitedContainer: "the server runs in a container that only sees the Docker network, so it cannot scan your network. Enter the address by hand, or run the container with host networking",
	nasLimitedNoSubnet:  "this server has no private network attached, so there is nothing to scan. Enter the address by hand",
}

// nasInContainer and nasScan are replaced in tests.
var (
	nasInContainer = dockerguard.RunningInContainer
	nasScan        = discover.Scan
)

type nasDiscoverHost struct {
	IP       string   `json:"ip"`
	Name     string   `json:"name,omitempty"`
	Vendor   string   `json:"vendor,omitempty"`
	Services []string `json:"services"`
}

type nasDiscoverResource struct {
	Subnets       []string          `json:"subnets"`
	LimitedReason string            `json:"limited_reason,omitempty"`
	Message       string            `json:"message,omitempty"`
	Hosts         []nasDiscoverHost `json:"hosts"`
	Truncated     bool              `json:"truncated,omitempty"`
	Incomplete    bool              `json:"incomplete,omitempty"`
}

// nasScanScope returns the server's own private interface addresses, or why scanning them is pointless.
// A request can never name a network, so a scan cannot be aimed elsewhere.
func nasScanScope() (ifaces []*net.IPNet, limited string) {
	// ref: e0b8c305e8c2
	byIface := hostInterfaceNets()
	// A bridge networked container sees no docker0; one on the host network does.
	if _, hostNet := byIface["docker0"]; nasInContainer() && !hostNet {
		return nil, nasLimitedContainer
	}
	names := make([]string, 0, len(byIface))
	for name := range byIface {
		if !lanSkipInterface(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		for _, ipn := range byIface[name] {
			if _, _, ok := privateSubnet(ipn); ok {
				ifaces = append(ifaces, ipn)
			}
		}
	}
	if len(ifaces) == 0 {
		return nil, nasLimitedNoSubnet
	}
	return ifaces, ""
}

func newNASDiscoverResource(ifaces []*net.IPNet, limited string) nasDiscoverResource {
	return nasDiscoverResource{
		Subnets: discover.Subnets(ifaces), Hosts: []nasDiscoverHost{},
		LimitedReason: limited, Message: nasLimitedMessages[limited],
	}
}

// handleNASDiscoverPlan reports which private subnets a network scan would cover.
func (rt *Router) handleNASDiscoverPlan(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, newNASDiscoverResource(nasScanScope()))
}

// handleNASDiscover scans those subnets for NAS and Docker hosts, one scan at a time, storing nothing.
func (rt *Router) handleNASDiscover(w http.ResponseWriter, r *http.Request) {
	ifaces, limited := nasScanScope()
	out := newNASDiscoverResource(ifaces, limited)
	if limited != "" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	if !rt.nasScanBusy.CompareAndSwap(false, true) {
		writeError(w, http.StatusConflict, "a network scan is already running")
		return
	}
	defer rt.nasScanBusy.Store(false)

	limits := rt.runtimeSettings.NASDiscoverLimits(r.Context())
	res := nasScan(r.Context(), discover.Options{
		Interfaces: ifaces, Dial: discover.DialFunc(rt.doctorDialContextOrDefault()),
		Timeout: limits.Timeout, DialTimeout: limits.DialTimeout, MDNSWindow: limits.MDNSWindow,
		Workers: limits.Workers, MaxHosts: limits.MaxHosts,
	})
	for _, h := range res.Hosts {
		out.Hosts = append(out.Hosts, nasDiscoverHost{IP: h.IP, Name: h.Name, Vendor: h.Vendor, Services: h.Services})
	}
	out.Truncated, out.Incomplete = res.Truncated, res.Incomplete
	rt.logger.Info("api: network scan", slog.Any("subnets", out.Subnets), slog.Int("hosts", len(out.Hosts)))
	writeJSON(w, http.StatusOK, out)
}
