package docker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	dockerclient "github.com/moby/moby/client"
	"github.com/moby/moby/client/pkg/versions"
)

// UpgradeHelperLabel marks the short lived container that replaces the control plane's own.
const UpgradeHelperLabel = "io.levelrail.upgrade-helper"

// OriginalImageLabel keeps the image reference the operator chose across upgrades.
const OriginalImageLabel = "io.levelrail.original-image"

// ErrUpgradeHelperRunning protects a helper that is still working.
var ErrUpgradeHelperRunning = errors.New("docker: an upgrade helper is still running")

const (
	composeImageLabel   = "com.docker.compose.image"
	swarmServiceLabel   = "com.docker.swarm.service.id"
	kubernetesPodLabel  = "io.kubernetes.pod.uid"
	helperNameSuffix    = "-upgrade-helper"
	helperCleanupBudget = 15 * time.Second
	isolatedOutputLimit = 64 << 10
	// endpointMACAPI is the first API version that accepts a MAC address per network.
	endpointMACAPI = "1.44"
)

// SelfContainer is the control plane's own container as the engine reports it,
// with the defaults of the image it was created from. It may hold secrets in
// its environment, so it is never logged or written to disk.
type SelfContainer struct {
	inspect  container.InspectResponse
	defaults container.Config
	hostName string
	// mac is the address the operator fixed for the container, not a generated one.
	mac network.HardwareAddr
	// ImageBytes is the size of the image it runs.
	ImageBytes int64
}

// InspectSelfContainer reads the live configuration of container id.
func (c *Client) InspectSelfContainer(ctx context.Context, id string) (*SelfContainer, error) {
	// ref: dee40d6e5aef
	resp, err := c.containerInspect(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("docker: inspect own container: %w", err)
	}
	if resp.ID == "" || resp.Config == nil || resp.HostConfig == nil {
		return nil, errors.New("docker: the engine returned an incomplete container description")
	}
	s := &SelfContainer{inspect: resp}
	img, err := c.cli.ImageInspect(ctx, resp.Image)
	if err != nil {
		return nil, fmt.Errorf("docker: inspect own image: %w", err)
	}
	s.ImageBytes = img.Size
	if d := img.Config; d != nil {
		s.defaults = container.Config{
			User: d.User, Env: d.Env, Cmd: d.Cmd, Entrypoint: d.Entrypoint, WorkingDir: d.WorkingDir,
			Labels: d.Labels, StopSignal: d.StopSignal, Volumes: d.Volumes, Healthcheck: d.Healthcheck, Shell: d.Shell,
			ExposedPorts: network.PortSet{},
		}
		for p := range d.ExposedPorts {
			if port, perr := network.ParsePort(p); perr == nil {
				s.defaults.ExposedPorts[port] = struct{}{}
			}
		}
	}
	if info, err := c.daemonInfo(ctx); err == nil {
		s.hostName = info.Name
	}
	s.mac = c.fixedMAC(ctx, id)
	return s, nil
}

// fixedMAC reads the container-wide MAC address, which newer API versions and the SDK types
// no longer carry. A failed read is logged: the replacement would get a generated address.
func (c *Client) fixedMAC(ctx context.Context, id string) network.HardwareAddr {
	basics, err := c.containerBasics(ctx, id)
	if err != nil {
		slog.Warn("docker: could not check for a fixed MAC address, a replacement may get a new one", slog.String("container", id), slog.String("error", err.Error()))
		return nil
	}
	if basics.Config.MacAddress == "" {
		return nil
	}
	mac, err := net.ParseMAC(basics.Config.MacAddress)
	if err != nil {
		slog.Warn("docker: the fixed MAC address cannot be kept", slog.String("container", id), slog.String("error", err.Error()))
		return nil
	}
	return network.HardwareAddr(mac)
}

// placeMAC sets the fixed MAC address on the endpoint used at create, or warns when it is lost.
func (s *SelfContainer) placeMAC(primary map[string]*network.EndpointSettings, apiVersion string) {
	if len(s.mac) == 0 {
		return
	}
	if len(primary) != 1 || versions.LessThan(apiVersion, endpointMACAPI) {
		slog.Warn("docker: the replacement container loses its fixed MAC address", slog.String("container", s.Name()), slog.String("mac", s.mac.String()), slog.String("api", apiVersion))
		return
	}
	for _, ep := range primary {
		ep.MacAddress = slices.Clone(s.mac)
	}
}

// ID is the full container id.
func (s *SelfContainer) ID() string { return s.inspect.ID }

// Name is the container name without the leading slash.
func (s *SelfContainer) Name() string { return strings.TrimPrefix(s.inspect.Name, "/") }

// ImageRef is the image reference the container was created with.
// After an upgrade that is the reference the container had before it, because
// the operator's compose file still says so.
func (s *SelfContainer) ImageRef() string {
	if ref := s.inspect.Config.Labels[OriginalImageLabel]; ref != "" {
		return ref
	}
	return s.inspect.Config.Image
}

// RestartPolicy returns the policy name and retry count.
func (s *SelfContainer) RestartPolicy() (string, int) {
	p := s.inspect.HostConfig.RestartPolicy
	return string(p.Name), p.MaximumRetryCount
}

// ReplaceBlocker says why this container cannot be replaced in place, or "".
func (s *SelfContainer) ReplaceBlocker(dataDir string) string {
	_, why := s.Blocker(dataDir)
	return why
}

// Blocker is ReplaceBlocker plus a stable code the dashboard can translate.
func (s *SelfContainer) Blocker(dataDir string) (code, why string) {
	labels := s.inspect.Config.Labels
	switch {
	case labels[swarmServiceLabel] != "":
		return "swarm", "this container belongs to a Swarm service, so update the service image instead"
	case labels[kubernetesPodLabel] != "":
		return "kubernetes", "this container is managed by Kubernetes, so update the workload image instead"
	case s.inspect.HostConfig.AutoRemove:
		return "auto_remove", "this container was started with --rm, so Docker deletes it when it stops and there is nothing to roll back to"
	case strings.HasPrefix(string(s.inspect.HostConfig.NetworkMode), "container:"):
		return "shared_network", "this container shares another container's network, which cannot be recreated safely"
	}
	if s.dataMount(dataDir) == nil {
		return "data_not_on_volume", "the data directory " + dataDir + " is not on a writable volume or bind mount, so replacing the container would lose it"
	}
	return "", ""
}

// Manager names the tool that started the container, or "".
func (s *SelfContainer) Manager() string {
	labels := s.inspect.Config.Labels
	switch {
	case labels["com.docker.compose.project"] != "":
		return "compose"
	case labels["net.unraid.docker.managed"] != "":
		return "unraid"
	}
	return ""
}

var synologyVolume = regexp.MustCompile(`^/volume\d+/`)

// Host names the NAS the engine runs on when its mount sources show one, or "".
func (s *SelfContainer) Host() string {
	for _, m := range s.inspect.Mounts {
		if synologyVolume.MatchString(m.Source) {
			return "synology"
		}
	}
	return ""
}

// MountsUnder lists the first path element of every mount nested in dir.
func (s *SelfContainer) MountsUnder(dir string) []string {
	var out []string
	for _, m := range s.inspect.Mounts {
		if rel, ok := strings.CutPrefix(path.Clean(m.Destination), path.Clean(dir)+"/"); ok {
			first, _, _ := strings.Cut(rel, "/")
			out = append(out, first)
		}
	}
	return out
}

// Entrypoint is the program the container's image starts.
func (s *SelfContainer) Entrypoint() string {
	if len(s.defaults.Entrypoint) == 0 {
		return ""
	}
	return s.defaults.Entrypoint[0]
}

func (s *SelfContainer) dataMount(dataDir string) *container.MountPoint {
	want := path.Clean(dataDir)
	var best *container.MountPoint
	for i := range s.inspect.Mounts {
		m := &s.inspect.Mounts[i]
		dst := path.Clean(m.Destination)
		if m.Type == "tmpfs" || !m.RW || (want != dst && !strings.HasPrefix(want, strings.TrimSuffix(dst, "/")+"/")) {
			continue
		}
		if best == nil || len(dst) > len(best.Destination) {
			best = m
		}
	}
	return best
}

// hostConfig copies the live host configuration and pins anonymous volumes by
// name, since a new container would otherwise get empty ones.
func (s *SelfContainer) hostConfig() *container.HostConfig {
	h := *s.inspect.HostConfig
	h.ContainerIDFile = ""
	h.Binds = slices.Clone(h.Binds)
	covered := map[string]bool{}
	for _, b := range h.Binds {
		if parts := strings.Split(b, ":"); len(parts) > 1 {
			covered[path.Clean(parts[1])] = true
		}
	}
	for _, m := range h.Mounts {
		if m.Source != "" || m.Type != "volume" {
			covered[path.Clean(m.Target)] = true
		}
	}
	h.Mounts = slices.Clone(h.Mounts)
	for _, m := range s.inspect.Mounts {
		if m.Type != "volume" || m.Name == "" || covered[path.Clean(m.Destination)] {
			continue
		}
		named := false
		for i := range h.Mounts {
			if path.Clean(h.Mounts[i].Target) == path.Clean(m.Destination) {
				h.Mounts[i].Source, named = m.Name, true
			}
		}
		if named {
			continue
		}
		b := m.Name + ":" + m.Destination
		if !m.RW {
			b += ":ro"
		}
		h.Binds = append(h.Binds, b)
	}
	return &h
}

// replacementConfig is the live configuration minus what the old image
// supplied, so the new image's own defaults apply and operator values stay.
func (s *SelfContainer) replacementConfig(imageRef, imageID string) *container.Config {
	old, def := s.inspect.Config, s.defaults
	cfg := *old
	cfg.Image = imageRef
	cfg.Env = slices.DeleteFunc(slices.Clone(old.Env), func(e string) bool { return slices.Contains(def.Env, e) })
	if slices.Equal(old.Entrypoint, def.Entrypoint) {
		cfg.Entrypoint = nil
		if slices.Equal(old.Cmd, def.Cmd) {
			cfg.Cmd = nil
		}
	}
	if old.User == def.User {
		cfg.User = ""
	}
	if old.WorkingDir == def.WorkingDir {
		cfg.WorkingDir = ""
	}
	if old.StopSignal == def.StopSignal {
		cfg.StopSignal = ""
	}
	if reflect.DeepEqual(old.Healthcheck, def.Healthcheck) {
		cfg.Healthcheck = nil
	}
	cfg.Labels = maps.Clone(old.Labels)
	maps.DeleteFunc(cfg.Labels, func(k, v string) bool { d, ok := def.Labels[k]; return ok && d == v })
	if _, ok := cfg.Labels[composeImageLabel]; ok && imageID != "" {
		// Compose recreates a container whose recorded image differs from the local one.
		cfg.Labels[composeImageLabel] = imageID
	}
	if cfg.Labels == nil {
		cfg.Labels = map[string]string{}
	}
	cfg.Labels[OriginalImageLabel] = s.ImageRef()
	cfg.Volumes = maps.Clone(old.Volumes)
	maps.DeleteFunc(cfg.Volumes, func(k string, _ struct{}) bool { _, ok := def.Volumes[k]; return ok })
	cfg.ExposedPorts = maps.Clone(old.ExposedPorts)
	maps.DeleteFunc(cfg.ExposedPorts, func(p network.Port, _ struct{}) bool { _, ok := def.ExposedPorts[p]; return ok })
	if s.generatedHostname() {
		cfg.Hostname, cfg.Domainname = "", ""
	}
	return &cfg
}

// generatedHostname is true when Docker chose the hostname, not the operator.
func (s *SelfContainer) generatedHostname() bool {
	h := s.inspect.Config.Hostname
	if s.inspect.HostConfig.NetworkMode.IsHost() || s.inspect.HostConfig.UTSMode.IsHost() {
		return h == "" || s.hostName == "" || h == s.hostName || strings.HasPrefix(s.hostName, h+".")
	}
	return h == "" || strings.HasPrefix(s.inspect.ID, h)
}

// networks returns the endpoint for container create and the ones to connect
// after it: engines before API 1.44 accept only one network at create.
func (s *SelfContainer) networks() (primary map[string]*network.EndpointSettings, extra map[string]*network.EndpointSettings) {
	primary, extra = map[string]*network.EndpointSettings{}, map[string]*network.EndpointSettings{}
	mode := s.inspect.HostConfig.NetworkMode
	if s.inspect.NetworkSettings == nil || mode.IsHost() || mode.IsNone() {
		return primary, extra
	}
	short := s.inspect.ID
	if len(short) > 12 {
		short = short[:12]
	}
	for name, ep := range s.inspect.NetworkSettings.Networks {
		if ep == nil {
			continue
		}
		out := &network.EndpointSettings{
			Links: slices.Clone(ep.Links), DriverOpts: maps.Clone(ep.DriverOpts), GwPriority: ep.GwPriority,
			Aliases: slices.DeleteFunc(slices.Clone(ep.Aliases), func(a string) bool { return a == short }),
		}
		if ep.IPAMConfig != nil {
			out.IPAMConfig = ep.IPAMConfig.Copy()
		}
		isDefault := (mode.IsDefault() || mode.IsBridge() || mode == "") && name == network.NetworkBridge
		if isDefault || string(mode) == name || (ep.NetworkID != "" && string(mode) == ep.NetworkID) {
			primary[name] = out
			continue
		}
		extra[name] = out
	}
	return primary, extra
}

// CreateReplacement creates, without starting, a container named name from
// imageRef with the configuration of s. imageRef must still name imageID, the
// image that was verified.
func (c *Client) CreateReplacement(ctx context.Context, s *SelfContainer, name, imageRef, imageID, restart string, retries int) (string, error) {
	img, err := c.cli.ImageInspect(ctx, imageRef)
	if err != nil {
		return "", fmt.Errorf("docker: inspect new image: %w", err)
	}
	if img.ID != imageID {
		return "", fmt.Errorf("docker: %q no longer names the verified image", imageRef)
	}
	primary, extra := s.networks()
	s.placeMAC(primary, c.cli.ClientVersion())
	host := s.hostConfig()
	// The old container lost its policy when it was stopped for the swap.
	host.RestartPolicy = container.RestartPolicy{Name: container.RestartPolicyMode(restart), MaximumRetryCount: retries}
	resp, err := c.cli.ContainerCreate(ctx, dockerclient.ContainerCreateOptions{
		Config: s.replacementConfig(imageRef, img.ID), HostConfig: host,
		NetworkingConfig: &network.NetworkingConfig{EndpointsConfig: primary}, Name: name,
	})
	if err != nil {
		return "", fmt.Errorf("docker: create replacement container: %w", err)
	}
	for _, n := range slices.Sorted(maps.Keys(extra)) {
		if _, err := c.cli.NetworkConnect(ctx, n, dockerclient.NetworkConnectOptions{Container: resp.ID, EndpointConfig: extra[n]}); err != nil {
			_ = c.Remove(context.WithoutCancel(ctx), resp.ID, true)
			return "", fmt.Errorf("docker: connect replacement container to network %q: %w", n, err)
		}
	}
	return resp.ID, nil
}

// StartUpgradeHelper runs args with imageRef's own entrypoint in a detached
// container that shares the user, mounts and network of s. It restarts until it
// removes itself, so a crash or a reboot in the middle still ends in a rollback.
func (c *Client) StartUpgradeHelper(ctx context.Context, s *SelfContainer, imageRef, attemptID string, args, env []string) error {
	name := s.Name() + helperNameSuffix
	if prev, err := c.containerInspect(ctx, name); err == nil {
		if prev.Config == nil || prev.Config.Labels[UpgradeHelperLabel] == "" {
			return fmt.Errorf("docker: a container named %q exists and is not an upgrade helper", name)
		}
		if prev.State != nil && prev.State.Running {
			return ErrUpgradeHelperRunning
		}
		if err := c.Remove(ctx, prev.ID, false); err != nil {
			return err
		}
	}
	full := s.hostConfig()
	host := &container.HostConfig{
		Binds: full.Binds, Mounts: full.Mounts, VolumesFrom: full.VolumesFrom, VolumeDriver: full.VolumeDriver, NetworkMode: full.NetworkMode,
		GroupAdd: full.GroupAdd, SecurityOpt: full.SecurityOpt, UsernsMode: full.UsernsMode, Privileged: full.Privileged,
		CapAdd: full.CapAdd, CapDrop: full.CapDrop, ExtraHosts: full.ExtraHosts, LogConfig: full.LogConfig,
		RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyAlways},
	}
	cfg := &container.Config{
		Image: imageRef, Cmd: args, Env: env, User: s.inspect.Config.User,
		Labels:      map[string]string{UpgradeHelperLabel: attemptID},
		Healthcheck: &container.HealthConfig{Test: []string{"NONE"}},
	}
	resp, err := c.cli.ContainerCreate(ctx, dockerclient.ContainerCreateOptions{Config: cfg, HostConfig: host, Name: name})
	if err != nil {
		return fmt.Errorf("docker: create upgrade helper: %w", err)
	}
	if _, err := c.cli.ContainerStart(ctx, resp.ID, dockerclient.ContainerStartOptions{}); err != nil {
		_ = c.Remove(context.WithoutCancel(ctx), resp.ID, true)
		return fmt.Errorf("docker: start upgrade helper: %w", err)
	}
	return nil
}

// RemoveLostUpgradeHelper removes a helper that stopped or keeps exiting, never
// one that is working. A looping helper may need a second call.
func (c *Client) RemoveLostUpgradeHelper(ctx context.Context, name string) error {
	resp, err := c.containerInspect(ctx, name+helperNameSuffix)
	if cerrdefs.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("docker: inspect upgrade helper: %w", err)
	}
	if resp.Config == nil || resp.Config.Labels[UpgradeHelperLabel] == "" {
		return nil
	}
	if resp.State != nil && resp.State.Running && !resp.State.Restarting {
		// It may have lost its policy to an earlier call and recovered since.
		return errors.Join(ErrUpgradeHelperRunning, c.SetRestartPolicy(ctx, resp.ID, string(container.RestartPolicyAlways), 0))
	}
	// Without its policy the loop ends at the next exit; the engine itself
	// refuses to remove it without force while it runs.
	if err := c.SetRestartPolicy(ctx, resp.ID, "", 0); err != nil {
		return err
	}
	return c.Remove(ctx, resp.ID, false)
}

// RemoveUpgradeHelper removes the helper of the container called name. The
// helper calls it on itself as its last act.
func (c *Client) RemoveUpgradeHelper(ctx context.Context, name string) error {
	resp, err := c.containerInspect(ctx, name+helperNameSuffix)
	if cerrdefs.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("docker: inspect upgrade helper: %w", err)
	}
	if resp.Config == nil || resp.Config.Labels[UpgradeHelperLabel] == "" {
		return nil
	}
	return c.Remove(ctx, resp.ID, true)
}

// LookupContainer returns the full id of a container id or name, "" when absent.
func (c *Client) LookupContainer(ctx context.Context, ref string) (string, error) {
	resp, err := c.containerInspect(ctx, ref)
	if cerrdefs.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("docker: inspect container: %w", err)
	}
	return resp.ID, nil
}

// RenameContainer gives container id a new name; the name it already has is fine.
func (c *Client) RenameContainer(ctx context.Context, id, name string) error {
	resp, err := c.containerInspect(ctx, id)
	if err != nil {
		return fmt.Errorf("docker: inspect container: %w", err)
	}
	if strings.TrimPrefix(resp.Name, "/") == name {
		return nil
	}
	if _, err := c.cli.ContainerRename(ctx, id, dockerclient.ContainerRenameOptions{NewName: name}); err != nil {
		return fmt.Errorf("docker: rename container to %q: %w", name, err)
	}
	return nil
}

// SetRestartPolicy changes only the restart policy of container id.
func (c *Client) SetRestartPolicy(ctx context.Context, id, name string, retries int) error {
	if name == "" {
		name = string(container.RestartPolicyDisabled)
	}
	_, err := c.cli.ContainerUpdate(ctx, id, dockerclient.ContainerUpdateOptions{
		RestartPolicy: &container.RestartPolicy{Name: container.RestartPolicyMode(name), MaximumRetryCount: retries},
	})
	if err != nil {
		return fmt.Errorf("docker: update restart policy: %w", err)
	}
	return nil
}

// PullWithProgress pulls ref and reports the bytes received so far.
func (c *Client) PullWithProgress(ctx context.Context, ref string, report func(done, total int64)) error {
	return c.pullImage(ctx, ref, nil, func(e PullEvent) {
		if report != nil && e.BytesTotal > 0 {
			report(e.BytesCurrent, e.BytesTotal)
		}
	}, "")
}

// ImageEntrypoint returns the program an image starts.
func (c *Client) ImageEntrypoint(ctx context.Context, ref string) (string, error) {
	img, err := c.cli.ImageInspect(ctx, ref)
	if err != nil {
		return "", fmt.Errorf("docker: inspect image: %w", err)
	}
	if img.Config == nil || len(img.Config.Entrypoint) == 0 {
		return "", errors.New("docker: image has no entrypoint")
	}
	return img.Config.Entrypoint[0], nil
}

// ExecQuiet runs cmd in a running container, discards its output and fails on a non-zero exit.
func (c *Client) ExecQuiet(ctx context.Context, id string, cmd []string) error {
	rc, err := c.Exec(ctx, id, cmd)
	if err != nil {
		return err
	}
	defer func() { _ = rc.Close() }()
	_, err = io.Copy(io.Discard, rc)
	return err
}

// CheckExitError is a check container that ended with a failure of its own.
type CheckExitError struct {
	Code   int64
	Stderr string
}

func (e *CheckExitError) Error() string { return fmt.Sprintf("exit status %d: %s", e.Code, e.Stderr) }

// Killed reports whether a signal or the engine ended the program, so the code is not its answer.
func (e *CheckExitError) Killed() bool { return e.Code >= engineExitCode }

// engineExitCode is the first of the codes Docker and signals use (125 not started, 137 killed).
const engineExitCode = 125

// RunIsolated runs args with imageRef's entrypoint, no network, no privileges
// and a read-only root, and returns its standard output. withData mounts the
// data directory of s so a copy inside it can be worked on.
func (c *Client) RunIsolated(ctx context.Context, s *SelfContainer, imageRef string, args, env []string, withData string) ([]byte, error) {
	host := &container.HostConfig{
		NetworkMode: network.NetworkNone, ReadonlyRootfs: true, CapDrop: []string{"ALL"},
		SecurityOpt: []string{"no-new-privileges"}, Tmpfs: map[string]string{"/tmp": ""},
	}
	cfg := &container.Config{Image: imageRef, Cmd: args, Env: env, User: s.inspect.Config.User, Healthcheck: &container.HealthConfig{Test: []string{"NONE"}}}
	if withData != "" {
		m := s.dataMount(withData)
		if m == nil {
			return nil, errors.New("docker: the data directory is not on a mount")
		}
		src := m.Source
		if m.Type == "volume" {
			src = m.Name
		}
		host.Binds = []string{src + ":" + m.Destination}
		// Files may belong to another user when the container user changed over time.
		host.CapAdd = []string{"DAC_OVERRIDE"}
		// SELinux and user namespace settings decide whether the volume is readable.
		host.SecurityOpt = append(host.SecurityOpt, s.inspect.HostConfig.SecurityOpt...)
		host.UsernsMode, host.GroupAdd = s.inspect.HostConfig.UsernsMode, s.inspect.HostConfig.GroupAdd
	}
	resp, err := c.cli.ContainerCreate(ctx, dockerclient.ContainerCreateOptions{Config: cfg, HostConfig: host})
	if err != nil {
		return nil, fmt.Errorf("docker: create check container: %w", err)
	}
	defer c.removeQuietly(resp.ID)
	wait := c.cli.ContainerWait(ctx, resp.ID, dockerclient.ContainerWaitOptions{Condition: container.WaitConditionNextExit})
	if _, err := c.cli.ContainerStart(ctx, resp.ID, dockerclient.ContainerStartOptions{}); err != nil {
		return nil, fmt.Errorf("docker: start check container: %w", err)
	}
	var code int64
	select {
	case w := <-wait.Result:
		code = w.StatusCode
	case err := <-wait.Error:
		return nil, fmt.Errorf("docker: wait for check container: %w", err)
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
	lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), helperCleanupBudget)
	defer cancel()
	logs, err := c.openLogs(lctx, resp.ID, dockerclient.ContainerLogsOptions{ShowStdout: true, ShowStderr: true})
	if err != nil {
		return nil, fmt.Errorf("docker: read check container output: %w", err)
	}
	defer func() { _ = logs.Close() }()
	stdout, stderr := &tailBuffer{limit: isolatedOutputLimit}, &tailBuffer{limit: isolatedOutputLimit}
	if _, err := stdcopy.StdCopy(stdout, stderr, logs); err != nil {
		return nil, fmt.Errorf("docker: read check container output: %w", err)
	}
	if code != 0 {
		return nil, &CheckExitError{Code: code, Stderr: lastLine(string(bytes.TrimSpace(stderr.buf)), 500)}
	}
	return stdout.buf, nil
}
