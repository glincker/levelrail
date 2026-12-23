package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	coreapi "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/link"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/version"
)

const (
	errCodeLinkPeerOffline = "link_peer_offline"
	errCodeLinkPeerRefused = "link_peer_refused"

	peerHealthHealthy  = "healthy"
	peerHealthDegraded = "degraded"
	peerHealthDown     = "down"
	peerHealthStopped  = "stopped"
)

type serverLinkConnection struct {
	Connected bool       `json:"connected"`
	Since     *time.Time `json:"since,omitempty"`
	Detail    string     `json:"detail,omitempty"`
}

type serverLinkPeerApp struct {
	Project string `json:"project"`
	Name    string `json:"name"`
	// Health is healthy, degraded, down, stopped or unknown.
	Health  string `json:"health"`
	Version string `json:"version,omitempty"`
	// LastDeployResult is running, succeeded, failed or unknown.
	LastDeployResult string     `json:"last_deploy_result,omitempty"`
	LastDeployAt     *time.Time `json:"last_deploy_at,omitempty"`
}

// serverLinkPeerStatus is what the other server says about itself: information, not proof.
type serverLinkPeerStatus struct {
	LinkID        string              `json:"link_id"`
	ServerVersion string              `json:"server_version,omitempty"`
	ObservedAt    *time.Time          `json:"observed_at,omitempty"`
	Apps          []serverLinkPeerApp `json:"apps"`
	Truncated     bool                `json:"truncated"`
}

func unixPtr(sec int64) *time.Time {
	// ref: 557efe98d3a5
	if sec == 0 {
		return nil
	}
	t := time.Unix(sec, 0).UTC()
	return &t
}

// handleGetServerLinkStatus handles GET /api/v1/server-links/{id}/status, asked live from the other server.
func (rt *Router) handleGetServerLinkStatus(w http.ResponseWriter, r *http.Request) {
	if !rt.linkingReady(w) || rt.linkLocked(w, r) {
		return
	}
	id := r.PathValue("id")
	st, err := rt.serverLinks.PeerStatus(r.Context(), id)
	switch {
	case errors.Is(err, link.ErrPeerOffline):
		writeCodedError(w, http.StatusServiceUnavailable, errCodeLinkPeerOffline, "the other server is not connected right now, try again when it is back")
		return
	case errors.Is(err, link.ErrPeerRefused):
		writeCodedError(w, http.StatusConflict, errCodeLinkPeerRefused, "the other server refused; its admin may have stopped this link")
		return
	case err != nil:
		rt.writeLinkError(w, "read the status of a linked server", err)
		return
	}
	out := serverLinkPeerStatus{LinkID: id, ServerVersion: st.ServerVersion, ObservedAt: unixPtr(st.ObservedAtUnix), Truncated: st.Truncated, Apps: []serverLinkPeerApp{}}
	for _, a := range st.Apps {
		out.Apps = append(out.Apps, serverLinkPeerApp{
			Project: a.Project, Name: a.Name, Health: a.Health, Version: a.Version,
			LastDeployResult: a.LastDeployResult, LastDeployAt: unixPtr(a.LastDeployAtUnix),
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// peerStatusSource builds what a peer may read: apps of the granted projects and nothing else. Server names
// stay out, because they are not part of a project and are often addresses.
func peerStatusSource(db *store.DB) link.StatusFunc {
	return func(ctx context.Context, projects []string) (coreapi.LinkStatus, error) {
		out := coreapi.LinkStatus{ObservedAtUnix: time.Now().Unix()}
		if len(projects) == 0 {
			return out, nil
		}
		out.ServerVersion = version.Version
		all, err := db.ListProjects(ctx)
		if err != nil {
			return coreapi.LinkStatus{}, err
		}
		names := map[string]string{}
		for _, p := range all {
			names[p.ID] = p.Name
		}
		var services []store.DesiredService
		for _, id := range projects {
			got, err := db.ListDesiredServicesByProject(ctx, id)
			if err != nil {
				return coreapi.LinkStatus{}, err
			}
			services = append(services, got...)
		}
		if out.Apps, err = peerApps(ctx, db, services, names); err != nil {
			return coreapi.LinkStatus{}, err
		}
		return out, nil
	}
}

func peerApps(ctx context.Context, db *store.DB, services []store.DesiredService, projects map[string]string) ([]coreapi.LinkAppStatus, error) {
	apps, controllers := make([]string, len(services)), make([]string, len(services))
	for i, s := range services {
		apps[i], controllers[i] = s.Name, applicationControllerName(s.Name)
	}
	conditions, err := db.GetConditionsForControllers(ctx, controllers)
	if err != nil {
		return nil, err
	}
	deploys, err := db.LatestDeploymentsFor(ctx, apps)
	if err != nil {
		return nil, err
	}
	rows, err := db.ListAppSleep(ctx)
	if err != nil {
		return nil, err
	}
	sleeping := map[string]bool{}
	for _, a := range rows {
		sleeping[a.ServiceName] = a.Sleeping
	}
	out := make([]coreapi.LinkAppStatus, 0, len(services))
	for i, s := range services {
		a := coreapi.LinkAppStatus{
			Project: projects[s.ProjectID], Name: s.Name, Version: imageTagOnly(s.Image),
			Health: peerHealth(conditions[controllers[i]], s.Suspended || sleeping[s.Name]),
		}
		if d, ok := deploys[s.Name]; ok {
			if a.LastDeployResult = peerDeployResult(d.Status); a.LastDeployResult != "" {
				a.LastDeployAtUnix = d.StartedAt.Unix()
			}
		}
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b coreapi.LinkAppStatus) int {
		return cmp.Or(cmp.Compare(a.Project, b.Project), cmp.Compare(a.Name, b.Name))
	})
	return out, nil
}

// peerHealth reduces conditions to one word: their reasons and messages can hold addresses and never leave.
func peerHealth(conditions []reconcile.Condition, stopped bool) string {
	sum := summarizeAppConditions(conditions)
	switch {
	case stopped, sum.Label == "Stopped", sum.Label == "Not deployed":
		return peerHealthStopped
	case sum.Variant == "success":
		return peerHealthHealthy
	case sum.Variant == "destructive" && readyTrue(conditions):
		return peerHealthDegraded
	case sum.Variant == "destructive":
		return peerHealthDown
	}
	return ""
}

func peerDeployResult(status string) string {
	switch status {
	case store.DeploymentBuilding:
		return "running"
	case store.DeploymentReady, store.DeploymentRolledBack:
		return "succeeded"
	case store.DeploymentFailed:
		return "failed"
	}
	return ""
}

// imageTagOnly drops the registry and repository, which can name an internal host.
func imageTagOnly(image string) string {
	image, _, _ = strings.Cut(image, "@")
	_, tag, _ := strings.Cut(image[strings.LastIndex(image, "/")+1:], ":")
	return tag
}
