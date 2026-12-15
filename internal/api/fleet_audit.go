package api

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// fleetPortRow is one host port bound by an app.
type fleetPortRow struct {
	App       string `json:"app"`
	Node      string `json:"node,omitempty"`
	HostPort  int    `json:"host_port"`
	Container int    `json:"container_port"`
	Protocol  string `json:"protocol"`
	Conflict  bool   `json:"conflict"`
}

type fleetAuditResource struct {
	HostPorts     []fleetPortRow `json:"host_ports"`
	NoMemoryLimit []string       `json:"no_memory_limit"`
	NoHealthCheck []string       `json:"no_health_check"`
	FloatingTag   []string       `json:"floating_image_tag"`
	// SingleReplica apps have one copy, so a node loss takes them down.
	SingleReplica []string `json:"single_replica"`
}

// buildFleetAudit reads only the desired state, so it is safe to call on any install.
func buildFleetAudit(svcs []store.DesiredService) fleetAuditResource {
	// ref: 696bf16ed2bf
	out := fleetAuditResource{HostPorts: []fleetPortRow{}, NoMemoryLimit: []string{}, NoHealthCheck: []string{}, FloatingTag: []string{}, SingleReplica: []string{}}
	owners := map[string]map[string]bool{}
	add := func(app, node string, host, ctr int, proto string) {
		if proto == "" {
			proto = "tcp"
		}
		key := fmt.Sprintf("%s/%d/%s", node, host, proto)
		if owners[key] == nil {
			owners[key] = map[string]bool{}
		}
		owners[key][app] = true
		out.HostPorts = append(out.HostPorts, fleetPortRow{App: app, Node: node, HostPort: host, Container: ctr, Protocol: proto})
	}
	for _, s := range svcs {
		if s.HostPort != nil {
			add(s.Name, s.NodeID, *s.HostPort, s.Port, "tcp")
		}
		for _, p := range s.PublishedPorts {
			add(s.Name, s.NodeID, p.HostPort, p.ContainerPort, strings.ToLower(p.Protocol))
		}
		if s.Resources == nil || s.Resources.MemoryBytes == 0 {
			out.NoMemoryLimit = append(out.NoMemoryLimit, s.Name)
		}
		if s.Health == nil || (s.Health.Readiness == nil && s.Health.Liveness == nil) {
			out.NoHealthCheck = append(out.NoHealthCheck, s.Name)
		}
		if s.Replicas <= 1 {
			out.SingleReplica = append(out.SingleReplica, s.Name)
		}
		if floatingImageTag(s.Image) {
			out.FloatingTag = append(out.FloatingTag, s.Name)
		}
	}
	for i := range out.HostPorts {
		r := &out.HostPorts[i]
		r.Conflict = len(owners[fmt.Sprintf("%s/%d/%s", r.Node, r.HostPort, r.Protocol)]) > 1
	}
	sort.Slice(out.HostPorts, func(i, j int) bool {
		a, b := out.HostPorts[i], out.HostPorts[j]
		if a.HostPort != b.HostPort {
			return a.HostPort < b.HostPort
		}
		return a.App < b.App
	})
	sort.Strings(out.NoMemoryLimit)
	sort.Strings(out.NoHealthCheck)
	sort.Strings(out.FloatingTag)
	sort.Strings(out.SingleReplica)
	return out
}

// floatingImageTag is true for an image that moves under you: no tag or latest.
func floatingImageTag(image string) bool {
	if image == "" || strings.Contains(image, "@sha256:") {
		return false
	}
	name := image[strings.LastIndex(image, "/")+1:]
	tag, hasTag := strings.CutPrefix(name[strings.IndexByte(name+":", ':'):], ":")
	return !hasTag || tag == "latest"
}

// handleGetFleetAudit handles GET /api/v1/fleet-audit: port map with conflicts and the apps missing limits, probes or a pinned tag.
func (rt *Router) handleGetFleetAudit(w http.ResponseWriter, r *http.Request) {
	svcs, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: fleet audit", err)
		return
	}
	canRead, _, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: fleet audit: resolve caller", err)
		return
	}
	// A scoped caller must not learn app names or ports outside its reach.
	visible := svcs[:0:0]
	for _, s := range svcs {
		if canRead(s.Name) {
			visible = append(visible, s)
		}
	}
	writeJSON(w, http.StatusOK, buildFleetAudit(visible))
}
