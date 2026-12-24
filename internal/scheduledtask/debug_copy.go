package scheduledtask

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/glincker/levelrail/internal/docker"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// Labels that mark a debug copy. The container is the only record of a copy, so a
// restarted control plane still finds, limits and removes it.
const (
	DebugCopyIDLabel      = appspec.ReservedLabelPrefix + "debug-copy"
	DebugCopyAppLabel     = appspec.ReservedLabelPrefix + "debug-copy-app"
	DebugCopyDeployLabel  = appspec.ReservedLabelPrefix + "debug-copy-deploy"
	DebugCopyExpiresLabel = appspec.ReservedLabelPrefix + "debug-copy-expires"
	// RehearsalLabel marks a copy that runs a migration rehearsal: swept like the others, never listed or attachable.
	RehearsalLabel = appspec.ReservedLabelPrefix + "migration-rehearsal"
)

// ErrDebugCopyUnavailable means this runner cannot build container specs.
var ErrDebugCopyUnavailable = errors.New("scheduledtask: debug copies are not available on this control plane")

// DebugCopyRequest describes one debug copy. Service.Image is the version to open.
type DebugCopyRequest struct {
	ID         string
	DeployID   string
	Service    store.DesiredService
	TTLSeconds int
	ExpiresAt  int64
	Limits     docker.Resources
	// Isolated leaves out the app network, so building the spec never attaches the linked databases to it.
	Isolated bool
}

// DebugCopyPrefix starts the name of every debug copy container.
func (r *Runner) DebugCopyPrefix() string {
	if r.NamePrefix == "" {
		return "debug-"
	}
	return r.NamePrefix + "-debug-"
}

// debugCopyWait replaces the app's start command. It ends by itself at the time limit,
// so a copy stops even while no control plane is running.
func debugCopyWait(seconds int) []string {
	return []string{"/bin/sh", "-c", "trap 'exit 0' TERM INT; sleep " + strconv.Itoa(seconds) + " & wait $!"}
}

// DebugCopySpec builds the container of a debug copy: the app's image, env and network with
// a waiting command. It never gets ports, volumes, host paths, devices or added privileges.
func (r *Runner) DebugCopySpec(ctx context.Context, rt docker.Runtime, req DebugCopyRequest) (docker.ContainerSpec, error) {
	if r.Specs == nil {
		return docker.ContainerSpec{}, ErrDebugCopyUnavailable
	}
	svc := req.Service
	svc.Volumes, svc.BindMounts, svc.Files, svc.AdminDevices, svc.GrantedCaps = nil, nil, nil, nil, nil
	svc.Port, svc.HostPort, svc.PublishedPorts, svc.Domains = 0, nil, nil, nil
	if req.Isolated {
		svc.AppID = ""
	}
	limits := cappedResources(svc.Resources, req.Limits)
	svc.Resources = nil

	built, err := r.Specs.BuildJobSpec(ctx, &svc, rt, r.DebugCopyPrefix()+svc.Name+"-"+req.ID, debugCopyWait(req.TTLSeconds), &limits)
	if err != nil {
		return docker.ContainerSpec{}, fmt.Errorf("build debug copy of %q: %w", svc.Name, err)
	}
	s := built.Spec
	// Cleared again here, so a later change to job containers cannot widen a debug copy.
	s.Ports, s.Volumes, s.BindMounts, s.GPU, s.CapAdd, s.HardenedCapAdd = nil, nil, nil, nil, nil, nil
	s.ManagedRepoBind, s.PluginRunBind, s.NetworkMode, s.ReservedNetwork = "", false, "", false
	s.Devices, s.GrantedDevices, s.HostNetworkGranted, s.Files = nil, nil, false, nil
	s.NoNewPrivilegesOff, s.SecurityOpt, s.Sysctls, s.UsernsMode, s.RestartPolicy = false, nil, nil, "", ""

	if req.Isolated {
		s.Network, s.DNS, s.ExtraHosts = nil, nil, nil
	}

	labels := make(map[string]string, len(s.Labels)+5)
	for k, v := range s.Labels {
		labels[k] = v
	}
	labels[DebugCopyIDLabel], labels[DebugCopyAppLabel] = req.ID, svc.Name
	labels[DebugCopyExpiresLabel] = strconv.FormatInt(req.ExpiresAt, 10)
	// Tells a copy apart from those of an earlier app that had the same name.
	if svc.Incarnation != "" {
		labels[appspec.IncarnationLabelKey] = svc.Incarnation
	}
	if req.DeployID != "" {
		labels[DebugCopyDeployLabel] = req.DeployID
	}
	if svc.Runtime != nil && svc.Runtime.ReadOnly != nil {
		labels[docker.ReadOnlyRootfsLabelKey] = strconv.FormatBool(*svc.Runtime.ReadOnly)
	}
	s.Labels = labels
	return s, nil
}

// cappedResources keeps an app limit that is lower than the debug copy limit.
func cappedResources(app *store.ServiceResources, limit docker.Resources) docker.Resources {
	if app == nil {
		return limit
	}
	if app.MemoryBytes > 0 && (limit.MemoryBytes == 0 || app.MemoryBytes < limit.MemoryBytes) {
		limit.MemoryBytes = app.MemoryBytes
	}
	if app.NanoCPUs > 0 && (limit.NanoCPUs == 0 || app.NanoCPUs < limit.NanoCPUs) {
		limit.NanoCPUs = app.NanoCPUs
	}
	return limit
}
