package api

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/netscan"
)

// addedDeviceHosts returns the host part of every added network device.
func (rt *Router) addedDeviceHosts(ctx context.Context) map[string]bool {
	// ref: 08772c29a98d
	out := map[string]bool{}
	if rt.networkDevices == nil {
		return out
	}
	devices, err := rt.networkDevices.ListNetworkDevices(ctx)
	if err != nil {
		rt.logger.Warn("api: network scan: list devices failed")
		return out
	}
	for _, d := range devices {
		host := d.Address
		if h, _, err := net.SplitHostPort(d.Address); err == nil {
			host = h
		}
		out[host] = true
	}
	return out
}

// localNetworks is swapped by tests.
var localNetworks = netscan.LocalNetworks

type networkScanRequest struct {
	CIDR string `json:"cidr,omitempty"`
}

type networkScanHost struct {
	netscan.Host
	Name string `json:"name,omitempty"`
	// Added is true when a network device already uses this address.
	Added bool `json:"added"`
}

type networkScanResponse struct {
	Ranges []string          `json:"ranges"`
	Hosts  []networkScanHost `json:"hosts"`
	// Partial is true when the time limit ended the scan early.
	Partial bool `json:"partial"`
}

// handleScanNetworkDevices probes only private ranges this server is on. Closing the request cancels it.
func (rt *Router) handleScanNetworkDevices(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[networkScanRequest](w, r, 1024, decodeAllowEmpty())
	if !ok {
		return
	}
	local, err := localNetworks()
	if err != nil {
		rt.internalError(w, "api: network scan: list networks", err)
		return
	}
	ranges, err := netscan.Ranges(local, strings.TrimSpace(req.CIDR))
	if err != nil {
		writeError(w, http.StatusBadRequest, "only private ranges of this server's own networks, /22 or smaller, can be scanned")
		return
	}
	cfg := rt.runtimeSettings.NetworkScan(r.Context())
	ctx, cancel := context.WithTimeout(r.Context(), cfg.MaxTime)
	defer cancel()
	// A scan may outlast the server's default write deadline.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(2 * cfg.MaxTime))
	skip := make([]netip.Addr, 0, len(local))
	for _, n := range local {
		skip = append(skip, n.Address.Addr())
	}
	hosts := netscan.Scan(ctx, ranges, skip, netscan.Options{
		Ports: cfg.Ports, Workers: cfg.Workers, Timeout: cfg.Timeout, Dial: rt.networkDeviceDialer(cfg.Timeout),
	})
	if r.Context().Err() != nil {
		return
	}
	out := networkScanResponse{Ranges: []string{}, Hosts: []networkScanHost{}, Partial: ctx.Err() != nil}
	for _, p := range ranges {
		out.Ranges = append(out.Ranges, p.String())
	}
	added := rt.addedDeviceHosts(r.Context())
	for _, h := range hosts {
		item := networkScanHost{Host: h, Added: added[h.Address]}
		nctx, ncancel := context.WithTimeout(r.Context(), cfg.Timeout)
		if names, err := net.DefaultResolver.LookupAddr(nctx, h.Address); err == nil && len(names) > 0 {
			item.Name = strings.TrimSuffix(names[0], ".")
		}
		ncancel()
		out.Hosts = append(out.Hosts, item)
	}
	writeJSON(w, http.StatusOK, out)
}
