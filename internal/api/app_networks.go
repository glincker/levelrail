package api

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	appNetworkApplied = "applied"
	appNetworkPending = "pending"
	appNetworkBlocked = "blocked"
	appNetworkUnknown = "unknown"
	// networkRefusedReason is the condition the reconciler sets when it cannot give a service its networks.
	networkRefusedReason = "EnsureNetworkFailed"
)

type appNetworkAttachment struct {
	Container string   `json:"container"`
	IP        string   `json:"ip"`
	Aliases   []string `json:"aliases"`
	// Detached marks a container still running off this network while a change to it is blocked.
	Detached bool `json:"detached,omitempty"`
}

type appNetworkResource struct {
	Name        string                 `json:"name"`
	DockerName  string                 `json:"docker_name"`
	Subnet      string                 `json:"subnet,omitempty"`
	Gateway     string                 `json:"gateway,omitempty"`
	IPv4Address string                 `json:"ipv4_address,omitempty"`
	Aliases     []string               `json:"aliases"`
	Status      string                 `json:"status"`
	Attachments []appNetworkAttachment `json:"attachments"`
}

type appNetworksResource struct {
	Networks      []appNetworkResource `json:"networks"`
	BlockedReason string               `json:"blocked_reason,omitempty"`
}

// handleListAppNetworks handles GET /api/v1/apps/{name}/networks: the compose
// networks the service declares and what its running containers are on.
func (rt *Router) handleListAppNetworks(w http.ResponseWriter, r *http.Request) {
	// ref: d87c41d477f6
	svc, ok := rt.loadExecApp(w, r, r.PathValue("name"))
	if !ok {
		return
	}
	out := appNetworksResource{Networks: []appNetworkResource{}}
	if svc.Runtime == nil || len(svc.Runtime.Networks) == 0 {
		writeJSON(w, http.StatusOK, out)
		return
	}
	conditions, err := rt.deploys.GetConditions(r.Context(), applicationControllerName(svc.Name))
	if err != nil {
		rt.internalError(w, "api: list app networks: conditions failed", err)
		return
	}
	for _, c := range conditions {
		if c.Reason == networkRefusedReason && c.Status == reconcile.ConditionFalse {
			out.BlockedReason = secretmask.Mask(c.Message)
		}
	}

	containers, readable := rt.declaredNetworkContainers(r.Context(), svc, out.BlockedReason != "")
	prefix := ""
	if rt.brand != nil {
		prefix = rt.brand.ShortName
	}
	for _, n := range svc.Runtime.Networks {
		dockerName, err := userNetworkDockerName(r.Context(), prefix, svc.AppID, n)
		if err != nil {
			rt.internalError(w, "api: list app networks: network name failed", err)
			return
		}
		res := appNetworkResource{
			Name: n.Name, DockerName: dockerName, Subnet: n.Subnet, Gateway: n.Gateway, IPv4Address: n.IPv4Address,
			Aliases: append([]string{}, n.Aliases...), Attachments: []appNetworkAttachment{},
		}
		for _, c := range containers {
			i := slices.IndexFunc(c.Networks, func(a appContainerNetwork) bool { return a.Name == dockerName })
			if i >= 0 {
				res.Attachments = append(res.Attachments, appNetworkAttachment{Container: c.Name, IP: c.Networks[i].IP, Aliases: c.Networks[i].Aliases})
			} else if out.BlockedReason != "" {
				res.Attachments = append(res.Attachments, appNetworkAttachment{Container: c.Name, Aliases: []string{}, Detached: true})
			}
		}
		switch {
		case out.BlockedReason != "":
			res.Status = appNetworkBlocked
		case !readable:
			res.Status = appNetworkUnknown
		case len(containers) > 0 && len(res.Attachments) == len(containers):
			res.Status = appNetworkApplied
		default:
			res.Status = appNetworkPending
		}
		out.Networks = append(out.Networks, res)
	}
	writeJSON(w, http.StatusOK, out)
}

// userNetworkDockerName asks the reconciler what it calls a declared network,
// so the naming rule lives in one place.
func userNetworkDockerName(ctx context.Context, prefix, appID string, n spec.ServiceNetwork) (string, error) {
	one := store.DesiredService{AppID: appID, Runtime: &spec.RuntimeOptions{Networks: []spec.ServiceNetwork{n}}}
	names, err := application.KeptUserNetworks(ctx, nil, prefix, []store.DesiredService{one}, nil)
	for name := range names {
		return name, nil
	}
	return "", err
}

// declaredNetworkContainers reads the running containers of the current release,
// or of any release when blocked, since the previous one keeps serving. readable is false when the app's node cannot be asked.
func (rt *Router) declaredNetworkContainers(parent context.Context, svc *store.DesiredService, blocked bool) ([]appContainerResource, bool) {
	lister, err := rt.exposureLister(svc.NodeID)
	if err != nil || lister == nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(parent, dockerInspectTimeout)
	defer cancel()
	states, err := lister.ListByPrefix(ctx, svc.Name+"-")
	if err != nil {
		rt.logger.Warn("api: list app networks: containers unreadable", "name", svc.Name, "error", err.Error())
		return nil, false
	}
	current := application.ContainerName(svc.Name, application.NameImage(*svc), svc.RestartNonce)
	running := make([]docker.ContainerState, 0, len(states))
	for _, s := range states {
		serving := s.Name == current || strings.HasPrefix(s.Name, current+"-r")
		if blocked {
			serving = application.OwnsContainer(svc.Name, s.Name)
		}
		if s.Running && serving {
			running = append(running, s)
		}
	}
	slices.SortFunc(running, func(a, b docker.ContainerState) int { return strings.Compare(a.Name, b.Name) })
	details, _ := rt.liveContainerDetails(ctx, lister, svc, running)
	out := make([]appContainerResource, 0, len(running))
	for _, s := range running {
		var d *docker.ContainerDetail
		if v, ok := details[s.ID]; ok {
			d = &v
		}
		out = append(out, buildAppContainer(ctx, lister, svc, s, "", d))
	}
	return out, true
}
