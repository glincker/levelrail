package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/gpu"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/preflight"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
	"github.com/glincker/levelrail/kit/diskspace"
	"github.com/glincker/levelrail/kit/netguard"
)

const (
	preflightBodyLimit = 1 << 20
	dockerRootDir      = "/var/lib/docker"
	portDialTimeout    = time.Second
)

// imageVolumeLister is satisfied by *docker.Client, wired as the pruner.
type imageVolumeLister interface {
	LocalImageVolumes(ctx context.Context, ref string) ([]string, error)
}

var (
	preflightImagesOnce sync.Once
	preflightImages     *preflight.RegistryInspector
)

func preflightImageInspector() *preflight.RegistryInspector {
	preflightImagesOnce.Do(func() {
		preflightImages = &preflight.RegistryInspector{Client: netguard.DefaultTrust.Wrap(netguard.NewClient()), TTL: preflight.LimitsFromEnv().ImageCacheTTL}
	})
	return preflightImages
}

type preflightRequestBody struct {
	Name        string   `json:"name"`
	NodeID      string   `json:"node_id"`
	Image       string   `json:"image"`
	Port        int      `json:"port"`
	HostPort    int      `json:"host_port"`
	Domains     []string `json:"domains"`
	MemoryBytes int64    `json:"memory_bytes"`
	RequiredEnv []string `json:"required_env"`
	EnvKeys     []string `json:"env_keys"`
	BindMounts  []string `json:"bind_mounts"`
	VolumePaths []string `json:"volume_paths"`
	GPU         bool     `json:"gpu"`
	GitURL      string   `json:"git_url"`
	GitBranch   string   `json:"git_branch"`
	// The fields below feed deploy policy rules; ProjectID and EnvironmentID
	// pick which scopes' rules apply.
	ProjectID     string            `json:"project_id"`
	EnvironmentID string            `json:"environment_id"`
	NanoCPUs      int64             `json:"nano_cpus"`
	Replicas      int               `json:"replicas"`
	HasReadiness  bool              `json:"has_readiness"`
	Privileged    bool              `json:"privileged"`
	Labels        map[string]string `json:"labels"`
}

// handlePreflightNew handles POST /api/v1/preflight: checks for an app that
// does not exist yet, described entirely by the request body.
func (rt *Router) handlePreflightNew(w http.ResponseWriter, r *http.Request) {
	var body preflightRequestBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, preflightBodyLimit)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	body.NodeID = rt.canonicalNodeID(body.NodeID)
	if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusBadRequest, "unknown node_id"), nodeRef(body.NodeID)) {
		return
	}
	req := preflight.Request{
		Name: body.Name, NodeID: body.NodeID, Image: body.Image, Port: body.Port, HostPort: body.HostPort,
		Domains: body.Domains, MemoryBytes: body.MemoryBytes, RequiredEnv: body.RequiredEnv, EnvKeys: body.EnvKeys,
		BindMounts: body.BindMounts, VolumePaths: body.VolumePaths, GPU: body.GPU, GitURL: body.GitURL, GitBranch: body.GitBranch,
		IsLocalNode: rt.isLocalNode(body.NodeID),
		NanoCPUs:    body.NanoCPUs, Replicas: body.Replicas, HasReadiness: body.HasReadiness,
		Privileged: body.Privileged, Labels: body.Labels,
	}
	req.MeshUsable, req.MeshReason = rt.preflightMesh(r.Context(), body.NodeID)
	env := rt.preflightEnv(req, false)
	env.Policy = rt.policyForPreflight(r.Context(), body.ProjectID, body.EnvironmentID)
	writeJSON(w, http.StatusOK, preflight.Run(r.Context(), req, env))
}

// handlePreflightApp handles POST /api/v1/apps/{name}/preflight: checks an
// existing app's stored configuration. An optional body may pass
// required_env, since the required set is not stored.
func (rt *Router) handlePreflightApp(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ctx := r.Context()

	svc, err := rt.apps.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: preflight app: load app failed", err, slog.String("name", name))
		return
	}
	var body preflightRequestBody
	if r.ContentLength != 0 {
		if derr := json.NewDecoder(http.MaxBytesReader(w, r.Body, preflightBodyLimit)).Decode(&body); derr != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	req := rt.preflightRequestFor(ctx, svc)
	req.RequiredEnv = append(req.RequiredEnv, body.RequiredEnv...)
	env := rt.preflightEnv(req, true)
	env.Policy = rt.policyForPreflight(ctx, svc.ProjectID, svc.EnvironmentID)
	writeJSON(w, http.StatusOK, preflight.Run(ctx, req, env))
}

// policyForPreflight loads the effective guardrails. A load failure leaves
// the policy checks out rather than failing the whole preflight report.
func (rt *Router) policyForPreflight(ctx context.Context, projectID, environmentID string) policy.Set {
	set, err := rt.effectivePolicy(ctx, projectID, environmentID)
	if err != nil {
		rt.logger.Error("api: preflight: load deploy policy failed", slog.String("error", err.Error()))
		return nil
	}
	return set
}

func (rt *Router) preflightRequestFor(ctx context.Context, svc *store.DesiredService) preflight.Request {
	req := preflight.Request{
		Name: svc.Name, NodeID: svc.NodeID, Image: svc.Image, Port: svc.Port,
		Domains: svc.Domains, EnvKeys: configuredEnvKeys(svc),
		IsLocalNode: rt.isLocalNode(svc.NodeID),
		Replicas:    svc.Replicas, Labels: svc.Labels,
	}
	req.HasReadiness = svc.Health != nil && svc.Health.Readiness != nil
	req.MeshUsable, req.MeshReason = rt.preflightMesh(ctx, svc.NodeID)
	if svc.HostPort != nil {
		req.HostPort = *svc.HostPort
	}
	for k, v := range svc.Env {
		if v == "" {
			req.RequiredEnv = append(req.RequiredEnv, k)
		}
	}
	if svc.Resources != nil {
		req.MemoryBytes = svc.Resources.MemoryBytes
		req.NanoCPUs = svc.Resources.NanoCPUs
		req.GPU = svc.Resources.GPU != nil
	}
	for _, bm := range svc.BindMounts {
		req.BindMounts = append(req.BindMounts, bm.HostPath)
		req.VolumePaths = append(req.VolumePaths, bm.ContainerPath)
	}
	for _, v := range svc.Volumes {
		req.VolumePaths = append(req.VolumePaths, v.ContainerPath)
	}
	if rt.gitSources != nil {
		if gs, err := rt.gitSources.GetGitSource(ctx, svc.Name); err == nil && gs != nil {
			req.GitURL, req.GitBranch = gs.RepoURL, gs.Branch
		}
	}
	return req
}

// preflightEnv wires the probes. Disk and memory are only known for this
// control plane's own node. When existing is true the app's own container may
// legitimately hold its pinned host port, so only other apps count.
func (rt *Router) preflightEnv(req preflight.Request, existing bool) preflight.Env {
	lim := preflight.LimitsFromEnv()
	env := preflight.Env{
		Limits: lim,
		Image:  preflightImageInspector(),
		Git:    &preflight.SmartHTTPChecker{Client: gitprovider.NewGuardedClient()},
		LookupHost: func(ctx context.Context, host string) ([]string, error) {
			return net.DefaultResolver.LookupHost(ctx, host)
		},
		PublicIP: func(ctx context.Context) (string, error) {
			endpoint := rt.doctorPublicIPEndpoint
			if endpoint == "" {
				endpoint = defaultDoctorPublicIPEndpoint
			}
			return doctorFetchPublicIP(ctx, rt.doctorHTTPClientOrDefault(), endpoint)
		},
		HostPortHolder: func(ctx context.Context, nodeID string, port int) (string, bool, error) {
			return rt.hostPortHolder(ctx, req.Name, nodeID, port, existing)
		},
		GPUFit: func(ctx context.Context, nodeID string) error {
			p, err := rt.newGPUPlanner(ctx)
			if err != nil || p == nil {
				return fmt.Errorf("gpu inventory is unavailable")
			}
			return p.fit(nodeID, gpu.Claim{Name: req.Name})
		},
	}
	if rt.isLocalNode(req.NodeID) {
		if d, ok := rt.dockerPruner.(imageVolumeLister); ok {
			env.ImageVolumes = d.LocalImageVolumes
		}
		env.FreeDisk = func(_ context.Context, _ string) (int64, error) {
			free, err := diskspace.Free(dockerRootDir)
			if err != nil {
				return diskspace.Free("/")
			}
			return free, nil
		}
		env.Memory = func(_ context.Context, _ string) (int64, int64, error) { return telemetry.HostMemoryBytes() }
	}
	return env
}

func (rt *Router) hostPortHolder(ctx context.Context, self, nodeID string, port int, existing bool) (string, bool, error) {
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return "", false, fmt.Errorf("list apps: %w", err)
	}
	for _, s := range svcs {
		if s.Name != self && s.HostPort != nil && *s.HostPort == port && s.NodeID == nodeID {
			return "app " + s.Name, true, nil
		}
	}
	if existing || !rt.isLocalNode(nodeID) {
		return "", false, nil
	}
	d := net.Dialer{Timeout: portDialTimeout}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(port)))
	if err != nil {
		return "", false, nil
	}
	_ = conn.Close()
	return "a process on this host", true, nil
}

// preflightMesh reports whether the control plane can reach nodeID over the
// WireGuard mesh, and why not when it cannot.
func (rt *Router) preflightMesh(ctx context.Context, nodeID string) (usable bool, reason string) {
	if rt.isLocalNode(nodeID) {
		return true, ""
	}
	if rt.meshPaths == nil {
		return false, "mesh networking is off on this control plane (set APP_MESH_ENABLED=1 and restart it)"
	}
	path, err := rt.meshPaths.Path(ctx, nodeID)
	if err != nil {
		return false, "the mesh path could not be read: " + err.Error()
	}
	return path.Local || path.Usable, path.Reason
}
