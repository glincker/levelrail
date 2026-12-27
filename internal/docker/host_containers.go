package docker

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	dockernetwork "github.com/moby/moby/api/types/network"
	dockerclient "github.com/moby/moby/client"
)

// Mirrors of the spec label names: importing spec here would hand it to every docker dependent.
const (
	hostReservedLabelPrefix = "platform-reserved."
	hostInstanceLabelKey    = hostReservedLabelPrefix + "instance"
)

// Who a host container belongs to, judged only from its labels.
const (
	ManagedNo            = ""
	ManagedThisInstance  = "this_instance"
	ManagedOtherInstance = "other_instance"
	ManagedPlatform      = "platform"
)

// Compose labels read from a container. No other label value leaves this package.
const (
	composeProjectLabel = "com.docker.compose.project"
	composeServiceLabel = "com.docker.compose.service"
	composeDirLabel     = "com.docker.compose.project.working_dir"
	composeFilesLabel   = "com.docker.compose.project.config_files"
)

// HostEnvName is an environment variable name. The value is never kept.
type HostEnvName struct {
	Name   string
	Secret bool
}

// HostPort is a container port; HostPort 0 means exposed but not published.
type HostPort struct {
	ContainerPort int
	Protocol      string
	HostIP        string
	HostPort      int
}

// HostMount is one mount of a host container.
type HostMount struct {
	Type     string
	Name     string
	Source   string
	Target   string
	ReadOnly bool
}

// HostContainer is an allowlisted, read-only view of any container on the daemon.
// It carries no env value, command or free label value, so nothing secret can leak.
type HostContainer struct {
	ID                string
	Name              string
	Image             string
	State             string
	ManagedBy         string
	Ports             []HostPort
	Mounts            []HostMount
	Networks          []string
	NetworkMode       string
	RestartPolicy     string
	RestartMaxRetries int
	ComposeProject    string
	ComposeService    string
	ComposeWorkingDir string
	ComposeFiles      string
	OtherPlatform     string
	Env               []HostEnvName
	Privileged        bool
	CapAdd            []string
	Devices           int
	PidMode           string
	HasHealthcheck    bool
	AutoRemove        bool
}

// HostContainerInspector is optional, discovered by type assertion like ContainerDetailInspector.
type HostContainerInspector interface {
	InspectHostContainers(ctx context.Context, secret func(name, value string) bool) ([]HostContainer, error)
}

// UndecodableContainersError comes with a list that lacks the named containers. Callers that
// decide what is safe must treat it as a failure.
type UndecodableContainersError struct {
	IDs []string
	Err error
}

func (e *UndecodableContainersError) Error() string {
	return fmt.Sprintf("docker: %d container(s) could not be read (%s): %v", len(e.IDs), strings.Join(e.IDs, ", "), e.Err)
}

func (e *UndecodableContainersError) Unwrap() error { return e.Err }

var _ HostContainerInspector = (*Client)(nil)

// InspectHostContainers lists and inspects every container, managed or not. It only reads.
// With an UndecodableContainersError the returned list holds every other container.
func (c *Client) InspectHostContainers(ctx context.Context, secret func(name, value string) bool) ([]HostContainer, error) {
	// ref: ff5369937218
	summaries, err := c.containerList(ctx, dockerclient.ContainerListOptions{All: true})
	if err != nil {
		return nil, fmt.Errorf("docker: list host containers: %w", err)
	}
	instance := ""
	if c.hasInstanceLabel() {
		instance = c.instanceLabelValue
	}
	out := make([]HostContainer, 0, len(summaries))
	var skipped *UndecodableContainersError
	for _, s := range withoutHolders(summaries) {
		resp, err := c.containerInspect(ctx, s.ID)
		if err != nil {
			if cerrdefs.IsNotFound(err) {
				continue
			}
			err = fmt.Errorf("docker: inspect host container %s: %w", s.ID, err)
			// The engine still answers for it, so only the typed decode failed.
			if _, rawErr := c.containerBasics(ctx, s.ID); rawErr != nil {
				return nil, err
			}
			if skipped == nil {
				skipped = &UndecodableContainersError{}
			}
			skipped.IDs, skipped.Err = append(skipped.IDs, s.ID), errors.Join(skipped.Err, err)
			continue
		}
		out = append(out, hostFromInspect(ctx, resp, instance, secret))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if skipped != nil {
		return out, skipped
	}
	return out, nil
}

func hostFromInspect(ctx context.Context, resp container.InspectResponse, instance string, secret func(name, value string) bool) HostContainer {
	var h HostContainer
	ports := map[HostPort]bool{}
	published := map[dockernetwork.Port]bool{}
	addPort := func(p HostPort) { ports[p] = true }
	if resp.Config != nil {
		l := resp.Config.Labels
		h.Image = requestedImage(ctx, resp.Config.Labels, resp.Config.Image)
		h.ManagedBy = managedBy(l, instance)
		h.ComposeProject, h.ComposeService = l[composeProjectLabel], l[composeServiceLabel]
		h.ComposeWorkingDir, h.ComposeFiles = l[composeDirLabel], l[composeFilesLabel]
		h.OtherPlatform = otherPlatform(l)
		h.Env = envNames(resp.Config.Env, secret)
		hc := resp.Config.Healthcheck
		h.HasHealthcheck = hc != nil && len(hc.Test) > 0 && hc.Test[0] != "NONE"
	}
	h.ID = resp.ID
	h.Name = strings.TrimPrefix(resp.Name, "/")
	if resp.State != nil {
		h.State = string(resp.State.Status)
	}
	if hc := resp.HostConfig; hc != nil {
		h.NetworkMode = string(hc.NetworkMode)
		h.RestartPolicy = string(hc.RestartPolicy.Name)
		h.RestartMaxRetries = hc.RestartPolicy.MaximumRetryCount
		h.Privileged, h.AutoRemove = hc.Privileged, hc.AutoRemove
		h.CapAdd = append(h.CapAdd, hc.CapAdd...)
		h.Devices = len(hc.Devices)
		h.PidMode = string(hc.PidMode)
		for port, bindings := range hc.PortBindings {
			for _, b := range bindings {
				public, _ := strconv.Atoi(b.HostPort)
				addPort(HostPort{ContainerPort: int(port.Num()), Protocol: string(port.Proto()), HostIP: addrString(b.HostIP), HostPort: public})
				published[port] = true
			}
		}
	}
	if resp.NetworkSettings != nil {
		for name := range resp.NetworkSettings.Networks {
			h.Networks = append(h.Networks, name)
		}
		// Only fills in ports the configured bindings leave to Docker (publish all, random port).
		for port, bindings := range resp.NetworkSettings.Ports {
			for _, b := range bindings {
				public, err := strconv.Atoi(b.HostPort)
				if err != nil || public == 0 {
					continue
				}
				p := HostPort{ContainerPort: int(port.Num()), Protocol: string(port.Proto()), HostIP: addrString(b.HostIP), HostPort: public}
				if !published[port] {
					addPort(p)
				}
			}
		}
	}
	if resp.Config != nil {
		for port := range resp.Config.ExposedPorts {
			seen := false
			for p := range ports {
				seen = seen || (p.ContainerPort == int(port.Num()) && p.Protocol == string(port.Proto()))
			}
			if !seen {
				addPort(HostPort{ContainerPort: int(port.Num()), Protocol: string(port.Proto())})
			}
		}
	}
	for p := range ports {
		h.Ports = append(h.Ports, p)
	}
	sort.Slice(h.Ports, func(i, j int) bool {
		a, b := h.Ports[i], h.Ports[j]
		if a.ContainerPort != b.ContainerPort {
			return a.ContainerPort < b.ContainerPort
		}
		if a.HostPort != b.HostPort {
			return a.HostPort < b.HostPort
		}
		return a.Protocol+a.HostIP < b.Protocol+b.HostIP
	})
	for _, m := range resp.Mounts {
		h.Mounts = append(h.Mounts, HostMount{Type: string(m.Type), Name: m.Name, Source: m.Source, Target: m.Destination, ReadOnly: !m.RW})
	}
	sort.Slice(h.Mounts, func(i, j int) bool { return h.Mounts[i].Target < h.Mounts[j].Target })
	sort.Strings(h.Networks)
	return h
}

func envNames(env []string, secret func(name, value string) bool) []HostEnvName {
	out := make([]HostEnvName, 0, len(env))
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		if name == "" {
			continue
		}
		out = append(out, HostEnvName{Name: name, Secret: secret == nil || secret(name, value)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func managedBy(labels map[string]string, instance string) string {
	if v := labels[hostInstanceLabelKey]; v != "" {
		if v == instance {
			return ManagedThisInstance
		}
		return ManagedOtherInstance
	}
	for k := range labels {
		if k == ImageBuiltLabel {
			continue
		}
		if strings.HasPrefix(k, hostReservedLabelPrefix) || strings.HasPrefix(k, "levelrail.") {
			return ManagedPlatform
		}
	}
	return ManagedNo
}

// LevelrailOwned reports whether labels show a Levelrail instance created the
// container, apps and platform helpers (proxies, plugins, builders) alike.
func LevelrailOwned(labels map[string]string) bool {
	return managedBy(labels, "") != ManagedNo
}

// otherPlatform names a different deploy tool whose labels show it still drives the container.
func otherPlatform(labels map[string]string) string {
	prefixes := map[string]string{
		"coolify.": "coolify", "com.dokploy.": "dokploy", "com.dokku.": "dokku", "caprover": "caprover",
		"com.docker.swarm.": "swarm", "io.kubernetes.": "kubernetes", "io.portainer.": "portainer",
	}
	found := ""
	for k := range labels {
		for p, name := range prefixes {
			if strings.HasPrefix(k, p) && (found == "" || name < found) {
				found = name
			}
		}
	}
	return found
}

// HostLabelNames returns the mirrored label names, so a test can compare them with spec.
func HostLabelNames() (reserved, instance string) {
	return hostReservedLabelPrefix, hostInstanceLabelKey
}
