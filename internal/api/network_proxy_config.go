package api

// GET /api/v1/network/proxy/config: a read-only view of the routes the
// embedded Caddy ingress serves and the ports apps publish on the host,
// built from the desired services alone. Env, secrets and auth hashes are
// never read, so nothing here needs redacting after the fact.

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

type proxyConfigRoute struct {
	Domain    string `json:"domain"`
	App       string `json:"app"`
	NodeID    string `json:"node_id"`
	NodeName  string `json:"node_name,omitempty"`
	Upstream  string `json:"upstream"`
	TLSStatus string `json:"tls_status,omitempty"`
	TLSSource string `json:"tls_source,omitempty"`
	Snippet   string `json:"snippet"`
}

type proxyConfigPort struct {
	App           string `json:"app"`
	NodeID        string `json:"node_id"`
	NodeName      string `json:"node_name,omitempty"`
	Kind          string `json:"kind"`
	ContainerPort int    `json:"container_port"`
	HostPort      int    `json:"host_port"`
	Protocol      string `json:"protocol"`
	Bind          string `json:"bind"`
}

type proxyConfigResponse struct {
	Routes []proxyConfigRoute `json:"routes"`
	Ports  []proxyConfigPort  `json:"ports"`
}

// buildProxyConfig filters services by app and node, then lists their routes and ports.
func buildProxyConfig(services []store.DesiredService, app, node string, nodeNames map[string]string, certs map[string]proxyCertInfo) proxyConfigResponse {
	out := proxyConfigResponse{Routes: []proxyConfigRoute{}, Ports: []proxyConfigPort{}}
	for _, svc := range services {
		if (app != "" && svc.Name != app) || (node != "" && svc.NodeID != node) {
			continue
		}
		for _, domain := range svc.Domains {
			upstream := fmt.Sprintf("%s:%d", svc.Name, svc.Port)
			route := proxyConfigRoute{
				Domain:   domain,
				App:      svc.Name,
				NodeID:   svc.NodeID,
				NodeName: nodeNames[svc.NodeID],
				Upstream: upstream,
				Snippet:  fmt.Sprintf("%s {\n\treverse_proxy %s\n}", domain, upstream),
			}
			if c, ok := certs[strings.ToLower(domain)]; ok {
				route.TLSStatus, route.TLSSource = c.Status, c.Source
			}
			out.Routes = append(out.Routes, route)
		}
		if svc.Port > 0 {
			p := proxyConfigPort{App: svc.Name, NodeID: svc.NodeID, NodeName: nodeNames[svc.NodeID], Kind: "routed", ContainerPort: svc.Port, Protocol: "tcp", Bind: svc.BindAddress}
			if svc.HostPort != nil {
				p.HostPort = *svc.HostPort
			}
			out.Ports = append(out.Ports, p)
		}
		for _, pp := range svc.PublishedPorts {
			proto := pp.EffectiveProtocol()
			bind := pp.Bind
			if bind == "" {
				bind = svc.BindAddress
			}
			out.Ports = append(out.Ports, proxyConfigPort{App: svc.Name, NodeID: svc.NodeID, NodeName: nodeNames[svc.NodeID], Kind: "published", ContainerPort: pp.ContainerPort, HostPort: pp.HostPort, Protocol: proto, Bind: bind})
		}
	}
	sort.Slice(out.Routes, func(i, j int) bool {
		if out.Routes[i].Domain != out.Routes[j].Domain {
			return out.Routes[i].Domain < out.Routes[j].Domain
		}
		return out.Routes[i].App < out.Routes[j].App
	})
	sort.Slice(out.Ports, func(i, j int) bool {
		a, b := out.Ports[i], out.Ports[j]
		if a.App != b.App {
			return a.App < b.App
		}
		if a.ContainerPort != b.ContainerPort {
			return a.ContainerPort < b.ContainerPort
		}
		return a.Protocol < b.Protocol
	})
	return out
}

// handleGetNetworkProxyConfig returns the generated proxy routes and published ports for an app or node, read only.
func (rt *Router) handleGetNetworkProxyConfig(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		rt.internalError(w, "api: get proxy config: list services failed", err)
		return
	}
	v, verr := rt.strictViewFor(r)
	if verr != nil {
		rt.internalError(w, "api: get proxy config: resolve caller", verr)
		return
	}
	if v != nil {
		kept := services[:0:0]
		for _, svc := range services {
			if v.canApp(svc.Name) {
				kept = append(kept, svc)
			}
		}
		services = kept
	}
	certs, err := rt.proxyCertsByDomain(ctx)
	if err != nil {
		rt.internalError(w, "api: get proxy config: list certificates failed", err)
		return
	}
	q := r.URL.Query()
	writeJSON(w, http.StatusOK, buildProxyConfig(services, strings.TrimSpace(q.Get("app")), strings.TrimSpace(q.Get("node")), rt.doctorNodeNames(ctx), certs))
}
