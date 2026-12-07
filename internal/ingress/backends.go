package ingress

import (
	"net"
	"strings"
	"sync"
)

// applied maps each host of the live config to its backend dial; "" means the
// host answers with a hold or wake page instead of a backend.
var applied struct {
	mu    sync.RWMutex
	hosts map[string]string
}

// PublishBackends records which backend each host of a just applied config reaches.
func PublishBackends(routes []ProxyRoute, holds []HoldRoute, wakes []WakeRoute) {
	// ref: 5b57ae2bd5a1
	m := make(map[string]string, len(routes)+len(holds)+len(wakes))
	for _, w := range wakes {
		for _, h := range w.Hosts {
			m[normalHost(h)] = ""
		}
	}
	for _, hr := range holds {
		for _, h := range hr.Hosts {
			m[normalHost(h)] = ""
		}
	}
	for _, r := range routes {
		for _, h := range r.Hosts {
			m[normalHost(h)] = r.BackendDial
		}
	}
	applied.mu.Lock()
	applied.hosts = m
	applied.mu.Unlock()
}

// BackendFor returns the live backend dial for host; known is false when the
// host is not routed by a plain proxy, hold or wake route (a load balancer, say).
func BackendFor(host string) (dial string, known bool) {
	applied.mu.RLock()
	defer applied.mu.RUnlock()
	dial, known = applied.hosts[normalHost(host)]
	return dial, known
}

func normalHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if hp, _, err := net.SplitHostPort(h); err == nil {
		return hp
	}
	return h
}

// AppliedAfter reports whether a pass that began after mark has applied its config.
func AppliedAfter(mark uint64) bool {
	passes.mu.Lock()
	defer passes.mu.Unlock()
	return passes.applied > mark
}
