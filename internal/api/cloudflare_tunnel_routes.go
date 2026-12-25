package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/reconcile/cloudflaretunnel"
)

const (
	tunnelWarnWildcardDepth = "wildcard_depth"
	tunnelWarnHTTPSByIP     = "https_ip"
)

type cloudflareTunnelLoggedRoute struct {
	Hostname  string   `json:"hostname"`
	Service   string   `json:"service"`
	Path      string   `json:"path,omitempty"`
	Error     string   `json:"error,omitempty"`
	Suggested string   `json:"suggested,omitempty"`
	Warnings  []string `json:"warnings,omitempty"`
}

type cloudflareTunnelRoutes struct {
	Routes []cloudflareTunnelLoggedRoute `json:"routes"`
}

func tunnelRouteWarnings(r cloudflaretunnel.Route) []string {
	var out []string
	// The free certificate covers the apex and one level, so *.sub.example.com is left out.
	if strings.HasPrefix(r.Hostname, "*.") && strings.Count(r.Hostname, ".") >= 3 {
		out = append(out, tunnelWarnWildcardDepth)
	}
	if u, err := url.Parse(r.Service); err == nil && u.Scheme == "https" && net.ParseIP(u.Hostname()) != nil {
		out = append(out, tunnelWarnHTTPSByIP)
	}
	return out
}

// suggestedService is the value to use for a failing route: apps go through the ingress, the rest to the dashboard.
func (rt *Router) suggestedService(ctx context.Context, r cloudflaretunnel.Route) string {
	services := rt.tunnelServiceURLs()
	if strings.HasPrefix(r.Service, "https://") || services.Dashboard == "" {
		return services.Apps
	}
	if owner, err := rt.attachDomainOwner(ctx, r.Hostname); err == nil && owner != "" {
		return services.Apps
	}
	return services.Dashboard
}

// loggedTunnelRoutes reads the routes the running connector last logged.
func (rt *Router) loggedTunnelRoutes(ctx context.Context) ([]cloudflaretunnel.Route, error) {
	if rt.execRuntime == nil {
		return nil, cloudflaretunnel.ErrLogsUnsupported
	}
	runtime, err := rt.execRuntime("")
	if err != nil {
		return nil, fmt.Errorf("tunnel runtime: %w", err)
	}
	logs, _, err := cloudflaretunnel.Logs(ctx, runtime, rt.brand.ShortName, 0)
	if err != nil {
		return nil, err
	}
	return cloudflaretunnel.Routes(logs, time.Now()), nil
}

func (rt *Router) handleCloudflareTunnelRoutes(w http.ResponseWriter, r *http.Request) {
	routes, err := rt.loggedTunnelRoutes(r.Context())
	if errors.Is(err, cloudflaretunnel.ErrLogsUnsupported) {
		writeError(w, http.StatusNotImplemented, "container logs are not available on this control plane")
		return
	}
	if err != nil {
		rt.internalError(w, "api: cloudflare tunnel routes", err)
		return
	}
	out := cloudflareTunnelRoutes{Routes: []cloudflareTunnelLoggedRoute{}}
	for _, route := range routes {
		item := cloudflareTunnelLoggedRoute{Hostname: route.Hostname, Service: route.Service, Path: route.Path,
			Error: route.Error, Warnings: tunnelRouteWarnings(route)}
		if route.Error != "" {
			item.Suggested = rt.suggestedService(r.Context(), route)
		}
		out.Routes = append(out.Routes, item)
	}
	writeJSON(w, http.StatusOK, out)
}
