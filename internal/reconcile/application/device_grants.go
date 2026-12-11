package application

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/store"
)

// DeviceGrantLister reads the admin device grants. *store.DB satisfies this.
type DeviceGrantLister interface {
	ListDeviceGrants(ctx context.Context, app string) ([]store.DeviceGrant, error)
}

// WithDeviceGrants attaches admin granted devices to apps on this server; nil attaches none.
func WithDeviceGrants(grants DeviceGrantLister, localNodeID string, view dockerguard.DeviceFS) Option {
	// ref: bf3fdd3bd074
	return func(ctrl *Controller) {
		ctrl.deviceGrants, ctrl.deviceNode, ctrl.deviceFS = grants, localNodeID, view
	}
}

// withDeviceGrants returns desired carrying the devices granted to it where it runs now.
// Only apps placed wholly on this server get one: nothing verifies a device on another node.
func (c *Controller) withDeviceGrants(ctx context.Context, desired *store.DesiredService) (*store.DesiredService, error) {
	cp := *desired
	cp.AdminDevices = nil
	if c.deviceGrants == nil {
		return &cp, nil
	}
	grants, err := c.deviceGrants.ListDeviceGrants(ctx, desired.Name)
	if err != nil {
		return nil, fmt.Errorf("list device grants: %w", err)
	}
	c.deviceSkips = nil
	local := SameNode(desired.NodeID, "", c.deviceNode) && len(desired.ReplicaNodes) == 0
	for _, g := range grants {
		if !local || !SameNode(g.NodeID, desired.NodeID, c.deviceNode) {
			slog.Warn("reconcile: device grant not applied, app is not on the granted node", slog.String("service", desired.Name), slog.String("device", g.Path))
			continue
		}
		// An unplugged device is left out, which also recreates the app with it once it is back.
		if _, err := c.deviceFS.Resolve(g.Path); err != nil {
			c.deviceSkips = append(c.deviceSkips, err.Error())
			continue
		}
		cp.AdminDevices = append(cp.AdminDevices, g.Path)
	}
	slices.Sort(cp.AdminDevices)
	return &cp, nil
}

// applyDeviceGrants verifies each granted node again and maps it into the container.
func (c *Controller) applyDeviceGrants(desired *store.DesiredService, spec *docker.ContainerSpec) error {
	for _, p := range desired.AdminDevices {
		host, err := c.deviceFS.Resolve(p)
		if err != nil {
			c.deviceSkips = append(c.deviceSkips, err.Error())
			continue
		}
		if slices.ContainsFunc(spec.Devices, func(d string) bool { s, _, _ := strings.Cut(d, ":"); return s == host || s == p }) {
			continue
		}
		mapping := host + ":" + p
		spec.Devices = append(spec.Devices, mapping)
		spec.GrantedDevices = append(spec.GrantedDevices, mapping)
	}
	return nil
}

// MappedAdminDevices returns the allowlisted device nodes each of app's containers maps,
// keyed by container ID. It is empty for a runtime that cannot inspect devices.
func MappedAdminDevices(ctx context.Context, rt docker.Runtime, app string, containers []docker.ContainerState) (map[string][]string, error) {
	insp, ok := rt.(docker.DeviceInspector)
	out := map[string][]string{}
	if !ok {
		return out, nil
	}
	for _, cs := range containers {
		if !ownsContainer(app, cs.Name) && !strings.HasPrefix(cs.Name, app+processSep) {
			continue
		}
		devices, err := insp.InspectDevices(ctx, cs.ID)
		if err != nil {
			return nil, fmt.Errorf("inspect devices of %s: %w", cs.Name, err)
		}
		for _, d := range devices {
			if dockerguard.AppDeviceClass(d) != "" {
				out[cs.ID] = append(out[cs.ID], d)
			}
		}
	}
	return out, nil
}

// TemplateDevicePaths returns the in-container paths a template grant maps.
func TemplateDevicePaths(caps []string) []string {
	var out []string
	for _, d := range dockerguard.DevicesFromCaps(caps) {
		parts := strings.SplitN(d, ":", 3)
		out = append(out, parts[min(1, len(parts)-1)])
	}
	return out
}

// dropRevokedDevices removes every container still mapping a device nobody grants now.
// It runs before anything that can end a pass early, so a revoke never waits on a deploy.
func (c *Controller) dropRevokedDevices(ctx context.Context, desired *store.DesiredService) error {
	if c.deviceGrants == nil {
		return nil
	}
	if _, ok := c.runtime.(docker.DeviceInspector); !ok {
		return nil
	}
	grants, err := c.deviceGrants.ListDeviceGrants(ctx, desired.Name)
	if err != nil {
		// withDeviceGrants reports the failed read.
		slog.Warn("reconcile: revoked device check skipped", slog.String("service", desired.Name), slog.String("error", err.Error()))
		return nil
	}
	allowed := map[string]bool{}
	if SameNode(desired.NodeID, "", c.deviceNode) && len(desired.ReplicaNodes) == 0 {
		for _, g := range grants {
			if SameNode(g.NodeID, desired.NodeID, c.deviceNode) {
				allowed[g.Path] = true
			}
		}
	}
	if c.devicesOn(ctx) {
		for _, p := range TemplateDevicePaths(desired.GrantedCaps) {
			allowed[p] = true
		}
	}
	listed, err := c.listPrefix(ctx, c.serviceName)
	if err != nil {
		return fmt.Errorf("list containers: %w", err)
	}
	var owned []docker.ContainerState
	for _, cs := range listed {
		if c.ownsInstance(cs) {
			owned = append(owned, cs)
		}
	}
	mapped, err := MappedAdminDevices(ctx, c.runtime, c.serviceName, owned)
	if err != nil {
		return err
	}
	var revoked []docker.ContainerState
	for _, cs := range owned {
		if slices.ContainsFunc(mapped[cs.ID], func(d string) bool { return !allowed[d] }) {
			revoked = append(revoked, cs)
		}
	}
	return c.removeContainers(ctx, revoked)
}
