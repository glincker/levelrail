package ingress

import (
	"maps"
	"regexp"
	"slices"
	"sync"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// rootOwners maps each host of the live config to the app whose own backend answers "/".
var rootOwners struct {
	mu   sync.RWMutex
	apps map[string]string
}

// PublishRootOwners records, for a just applied config, which app "/" of each host reaches. A host that is
// redirected, held, asleep, forwarded elsewhere or not owned by an app is left out.
func PublishRootOwners(routes []ProxyRoute, owners map[string]string, redirects []RedirectRoute) {
	// ref: f849765fa096
	byHost := make(map[string]string, len(owners))
	for host, app := range owners {
		byHost[normalHost(host)] = app
	}
	out := map[string]string{}
	var elsewhere []string
	for _, r := range routes {
		for _, h := range r.Hosts {
			host := normalHost(h)
			switch {
			case r.BackendDial == "" || (r.Policy != nil && forwardsRoot(r.Policy.Policy.Forwarders)):
				elsewhere = append(elsewhere, host)
			case byHost[host] != "":
				out[host] = byHost[host]
			}
		}
	}
	for _, r := range redirects {
		for _, h := range r.Hosts {
			elsewhere = append(elsewhere, normalHost(h))
		}
	}
	maps.DeleteFunc(out, func(host, _ string) bool { return slices.Contains(elsewhere, host) })
	rootOwners.mu.Lock()
	rootOwners.apps = out
	rootOwners.mu.Unlock()
}

// forwardsRoot reports whether any forwarder rule can take a request for "/". Method and header
// conditions are ignored, so a rule that might match counts.
func forwardsRoot(fw *trafficpolicy.Forwarders) bool {
	if fw == nil {
		return false
	}
	return slices.ContainsFunc(fw.Rules, func(f trafficpolicy.Forwarder) bool {
		switch f.Match.Kind {
		case trafficpolicy.MatchExact:
			return f.Match.Path == "/"
		case trafficpolicy.MatchRegex:
			re, err := regexp.Compile(f.Match.Path)
			return err != nil || re.MatchString("/")
		default:
			return f.Match.Path == "" || f.Match.Path == "/"
		}
	})
}

// RootOwner returns the app that answers "/" on host; known is false when that is not certain.
func RootOwner(host string) (app string, known bool) {
	rootOwners.mu.RLock()
	defer rootOwners.mu.RUnlock()
	app, known = rootOwners.apps[normalHost(host)]
	return app, known
}
