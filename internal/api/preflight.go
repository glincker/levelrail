package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/gpu"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/preflight"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
	"github.com/glincker/levelrail/internal/willitfit"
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
	if !decodeReqLimit(w, r, &body, preflightBodyLimit) {
		return
	}
	if !rt.allowPreflight(w, r) {
		return
	}
	body.NodeID = rt.canonicalNodeID(body.NodeID)
	if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusBadRequest, "unknown node_id"), nodeRef(body.NodeID)) {
		return
	}
	if !rt.authorizePreflightScope(w, r, body.ProjectID, body.EnvironmentID) {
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
	env := rt.preflightEnv(req, nil, rt.portHolderVisible(r), rt.preflightHostDetails(r))
	// An environment alone still carries its project's rules.
	projectID := body.ProjectID
	if projectID == "" && body.EnvironmentID != "" && rt.environments != nil {
		if e, err := rt.environments.GetEnvironment(r.Context(), body.EnvironmentID); err == nil {
			projectID = e.ProjectID
		}
	}
	env.Policy = rt.policyForPreflight(r.Context(), projectID, body.EnvironmentID)
	writeJSON(w, http.StatusOK, preflight.Run(r.Context(), req, env))
}

// authorizePreflightScope refuses a project or environment the caller cannot
// read before its policy is loaded, since the report spells out the rules.
func (rt *Router) authorizePreflightScope(w http.ResponseWriter, r *http.Request, projectID, environmentID string) bool {
	const unknownProject, unknownEnvironment = "unknown project_id", "unknown environment_id"
	if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusBadRequest, unknownProject), projectRef(projectID)) ||
		!rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusBadRequest, unknownEnvironment), environmentRef(environmentID)) {
		return false
	}
	if projectID != "" {
		if rt.projects == nil {
			writeError(w, http.StatusBadRequest, unknownProject)
			return false
		}
		_, err := rt.projects.GetProject(r.Context(), projectID)
		if errors.Is(err, store.ErrProjectNotFound) {
			writeError(w, http.StatusBadRequest, unknownProject)
			return false
		}
		if err != nil {
			rt.internalError(w, "api: preflight: load project failed", err, slog.String("project_id", projectID))
			return false
		}
	}
	if environmentID == "" {
		return true
	}
	if rt.environments == nil {
		writeError(w, http.StatusBadRequest, unknownEnvironment)
		return false
	}
	env, err := rt.environments.GetEnvironment(r.Context(), environmentID)
	if err != nil && !errors.Is(err, store.ErrEnvironmentNotFound) {
		rt.internalError(w, "api: preflight: load environment failed", err, slog.String("environment_id", environmentID))
		return false
	}
	if err != nil || (projectID != "" && env.ProjectID != projectID) {
		writeError(w, http.StatusBadRequest, unknownEnvironment)
		return false
	}
	return true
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
	if !rt.allowPreflight(w, r) {
		return
	}
	req := rt.preflightRequestFor(ctx, svc)
	req.RequiredEnv = append(req.RequiredEnv, body.RequiredEnv...)
	env := rt.preflightEnv(req, svc, rt.portHolderVisible(r), rt.preflightHostDetails(r))
	env.Policy = rt.policyForPreflight(ctx, svc.ProjectID, svc.EnvironmentID)
	env.PolicyExceptions = rt.appExceptions(ctx, svc.Name)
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
	subj := deployPolicySubject(*svc)
	req.ReadOnlyRootfs, req.EgressMode = subj.ReadOnlyRootfs, subj.EgressMode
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
// control plane's own node. existing is the stored app being checked (nil for a
// new one), whose own ports do not count. visible says which holders may be named,
// hostDetails whether the caller may learn about the server itself.
func (rt *Router) preflightEnv(req preflight.Request, existing *store.DesiredService, visible func(portHolder) bool, hostDetails bool) preflight.Env {
	lim := preflight.LimitsFromEnv()
	env := preflight.Env{
		NodeBlocked: rt.nodeBlockReason,
		Limits:      lim,
		Image:       preflightImageInspector(),
		Git:         &preflight.SmartHTTPChecker{Client: gitprovider.NewGuardedClient()},
		LookupHost: func(ctx context.Context, host string) ([]string, error) {
			return net.DefaultResolver.LookupHost(ctx, host)
		},
		PublicIP: func(ctx context.Context) (string, error) {
			endpoint := rt.doctorPublicIPEndpoint
			if endpoint == "" {
				endpoint = defaultDoctorPublicIPEndpoint
			}
			return doctorFetchPublicIP(ctx, rt.doctorPublicIPClient(), endpoint)
		},
		HostPortHolder: func(ctx context.Context, nodeID string, port int) (string, bool, error) {
			return rt.hostPortHolder(ctx, nodeID, port, existing, visible, hostDetails)
		},
		GPUFit: func(ctx context.Context, nodeID string) error {
			p, err := rt.newGPUPlanner(ctx)
			if err != nil || p == nil {
				return fmt.Errorf("gpu inventory is unavailable")
			}
			p.redactHolders(ctx, visible)
			return p.fit(nodeID, gpu.Claim{Name: req.Name})
		},
	}
	env.HideHostNumbers = !hostDetails
	env.FitThresholds = rt.fitThresholds()
	env.ServerFit = func(ctx context.Context, nodeID string) (willitfit.Server, error) {
		return rt.preflightServerFit(ctx, nodeID, existing)
	}
	if rt.isLocalNode(req.NodeID) {
		if d, ok := rt.dockerPruner.(imageVolumeLister); ok && hostDetails {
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

// errPortHolderHidden is the same whether or not something listens, so a tenant cannot scan the server's ports.
var errPortHolderHidden = errors.New("listeners outside your apps are only shown to members of the default team")

// preflightHostDetails reports whether the caller may see the server's own listeners, image volumes and
// disk and memory figures. An unknown caller may not, nor one who sees only part of the apps.
func (rt *Router) preflightHostDetails(r *http.Request) bool {
	member, err := rt.callerIsInstanceMember(r)
	if err != nil {
		rt.logger.Warn("api: preflight: caller team check failed", slog.String("error", err.Error()))
		return false
	}
	if !member {
		return false
	}
	_, filtered, err := rt.callerAppAccess(r, AbilityRead)
	return err == nil && !filtered
}

// preflightsPerMinute caps one caller's preflight runs, each of which probes outbound hosts.
const preflightsPerMinute = 60

func (rt *Router) allowPreflight(w http.ResponseWriter, r *http.Request) bool {
	caller, ok := rt.probeCaller(w, r)
	if !ok {
		return false
	}
	rt.preflightLimitOnce.Do(func() { rt.preflightLimit = newAPIRateLimiter(preflightsPerMinute) })
	allowed, retry := rt.preflightLimit.allow(caller)
	if !allowed {
		writeRateLimited(w, retry)
	}
	return allowed
}

// probeCaller names who an outbound probe is counted against: the person behind
// a session or token, so minting tokens does not raise the limit.
func (rt *Router) probeCaller(w http.ResponseWriter, r *http.Request) (string, bool) {
	actorType, actorID, _, ok := rt.currentActor(r)
	if ok {
		human, err := rt.approvalHuman(r.Context(), actorType, actorID)
		if err == nil && human != "" {
			return store.PrincipalTypeUser + ":" + human, true
		}
		if err == nil {
			return actorType + ":" + actorID, true
		}
	}
	writeError(w, http.StatusUnauthorized, "cannot resolve the caller")
	return "", false
}

// hostPortHolder reads the same holders a save refuses (takenHostPorts). On a
// remote node only apps pinned or publishing there are known.
func (rt *Router) hostPortHolder(ctx context.Context, nodeID string, port int, existing *store.DesiredService, visible func(portHolder) bool, hostDetails bool) (string, bool, error) {
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return "", false, fmt.Errorf("list apps: %w", err)
	}
	self := ""
	if existing != nil {
		self = existing.Name
	}
	name := func(h portHolder) (string, bool, error) {
		if visible(h) {
			return h.describe(), true, nil
		}
		return h.describeUnnamed(), true, nil
	}
	if !rt.isLocalNode(nodeID) {
		for _, s := range svcs {
			if s.Name == self || s.NodeID != nodeID {
				continue
			}
			held := s.HostPort != nil && *s.HostPort == port
			for _, p := range s.PublishedPorts {
				held = held || p.HostPort == port && p.EffectiveProtocol() == store.PortProtocolTCP
			}
			if held {
				return name(portHolder{Port: port, Kind: holderKindApp, Holder: s.Name})
			}
		}
		return "", false, nil
	}
	h, taken := rt.takenHostPorts(ctx, self)[port]
	if label, reserved := rt.reservedPublishedPorts(ctx)[port]; reserved && (!taken || h.Kind == holderKindListener) {
		h, taken = portHolder{Port: port, Kind: holderKindControl, Holder: label}, true
	}
	if existing != nil && (!taken || h.Kind == holderKindListener) && slices.Contains(rt.selfHostPorts(ctx, existing), port) {
		return "", false, nil
	}
	if taken && h.Kind != holderKindListener {
		return name(h)
	}
	if !hostDetails {
		return "", false, errPortHolderHidden
	}
	if !taken {
		// The socket table is Linux only, so a new app's port is also dialed.
		if existing != nil {
			return "", false, nil
		}
		d := net.Dialer{Timeout: portDialTimeout}
		conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(port)))
		if err != nil {
			return "", false, nil
		}
		_ = conn.Close()
	}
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
