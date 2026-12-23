// Package tailscale converges the stored Tailscale settings to one running or
// absent tailscale container that publishes the dashboard and chosen apps on
// the operator's tailnet. It never touches a Tailscale install on the host.
package tailscale

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	cerrdefs "github.com/containerd/errdefs"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tailnet"
)

// ControllerName identifies this controller in reconcile_status.
const ControllerName = "tailscale"

const (
	defaultImage  = "tailscale/tailscale:v1.106.6"
	imageEnv      = "APP_TAILSCALE_IMAGE"
	defaultPrefix = "platform"

	stateDir   = "/var/lib/tailscale"
	socketPath = "/var/run/tailscale/tailscaled.sock"

	roleLabelKey   = appspec.ReservedLabelPrefix + "role"
	configLabelKey = appspec.ReservedLabelPrefix + "tailscale-config"
	hashPurpose    = "tailscale-config"

	hostGatewayEntry = tailnet.HostGateway + ":host-gateway"
	stopTimeout      = 10 * time.Second
)

// Reasons of the Ready condition the API gives advice for.
const (
	ReasonConnecting       = "Connecting"
	ReasonBadKey           = "BadKey"
	ReasonBadTags          = "BadTags"
	ReasonNeedsLogin       = "NeedsLogin"
	ReasonNeedsApproval    = "NeedsApproval"
	ReasonHTTPSDisabled    = "HTTPSDisabled"
	ReasonFunnelNotAllowed = "FunnelNotAllowed"
	ReasonOriginBlocked    = "OriginBlocked"
	ReasonServeFailed      = "ServeFailed"
	ReasonAppUnreachable   = "AppUnreachable"
)

// Store is what the controller reads, and the two rows it retires itself.
type Store interface {
	GetTailscaleSettings(ctx context.Context) (store.TailscaleSettings, error)
	ListTailscaleServes(ctx context.Context) ([]store.TailscaleServe, error)
	DeleteTailscaleServe(ctx context.Context, app string) error
	FinishTailscaleCleanup(ctx context.Context) error
	GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
}

// KeyResolver reads the stored auth key.
type KeyResolver interface {
	Exists(ctx context.Context, serviceName, envKey string) (bool, error)
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

type keyDeriver interface {
	DeriveKey(purpose string) []byte
}

// AppTarget says where an app answers on its own network.
type AppTarget struct {
	Network string
	Alias   string
}

// Controller converges the Tailscale node.
type Controller struct {
	store           Store
	keys            KeyResolver
	runtime         docker.Runtime
	prefix          string
	instanceID      string
	dashboardOrigin string
	appTarget       func(*store.DesiredService) AppTarget
	now             func() time.Time
}

// Option configures a Controller.
type Option func(*Controller)

// WithContainerPrefix sets the prefix of every Docker name this controller owns.
func WithContainerPrefix(prefix string) Option { return func(c *Controller) { c.prefix = prefix } }

// WithInstanceID sets the control plane instance that proves ownership.
func WithInstanceID(id string) Option { return func(c *Controller) { c.instanceID = id } }

// WithDashboardOrigin sets where a container reaches the dashboard; empty means it cannot.
func WithDashboardOrigin(origin string) Option {
	// ref: ac1bc469a89c
	return func(c *Controller) { c.dashboardOrigin = origin }
}

// WithAppTarget supplies each app's network and its name there.
func WithAppTarget(fn func(*store.DesiredService) AppTarget) Option {
	return func(c *Controller) { c.appTarget = fn }
}

// New builds a Controller; nil keys means no master key is configured.
func New(st Store, keys KeyResolver, runtime docker.Runtime, opts ...Option) *Controller {
	c := &Controller{store: st, keys: keys, runtime: runtime, now: time.Now}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Name implements reconcile.Controller.
func (c *Controller) Name() string { return ControllerName }

func named(prefix, suffix string) string {
	if prefix == "" {
		prefix = defaultPrefix
	}
	return prefix + suffix
}

// ContainerName is the node's container.
func ContainerName(prefix string) string { return named(prefix, "-tailscale") }

// NetworkName is the node's own network, which no app joins.
func NetworkName(prefix string) string { return named(prefix, "-tailscale-edge") }

// VolumeName holds the node identity, so a recreated container stays the same device.
func VolumeName(prefix string) string { return named(prefix, "-tailscale-state") }

func imageRef() string {
	if v := strings.TrimSpace(os.Getenv(imageEnv)); v != "" {
		return v
	}
	return defaultImage
}

// Reconcile implements reconcile.Controller.
func (c *Controller) Reconcile(ctx context.Context) (reconcile.Result, error) {
	settings, err := c.store.GetTailscaleSettings(ctx)
	if err != nil {
		return failed("StoreError", err)
	}
	name := ContainerName(c.prefix)
	state, err := c.runtime.InspectByName(ctx, name)
	if err != nil {
		return failed("InspectFailed", err)
	}
	owned := state != nil && c.owns(state)

	if settings.Cleanup {
		if err := c.cleanup(ctx, state, owned); err != nil {
			return failed("CleanupFailed", err)
		}
		if owned {
			state, owned = nil, false
		}
	}

	hasKey := false
	if c.keys != nil {
		if hasKey, err = c.keys.Exists(ctx, store.TailscaleSecretsKey(), store.TailscaleAuthKeyEnvKey); err != nil {
			return failed("KeyCheckFailed", err)
		}
	}
	if !settings.Enabled || !hasKey {
		if owned {
			if err := c.remove(ctx, state); err != nil {
				return failed("RemoveFailed", err)
			}
		}
		if settings.Enabled {
			return ready(reconcile.ConditionFalse, "KeyNotConfigured", "Tailscale is on but no auth key is stored"), nil
		}
		return ready(reconcile.ConditionUnknown, "Disabled", ""), nil
	}
	if state != nil && !owned {
		return ready(reconcile.ConditionFalse, "NameConflict", fmt.Sprintf("a container named %q exists that this control plane did not create; rename or remove it", name)), nil
	}

	spec, err := c.desiredSpec(ctx, settings)
	if err != nil {
		return failed("PrepareFailed", err)
	}
	deployed, err := c.converge(ctx, state, spec)
	if err != nil {
		return failed("StartFailed", err)
	}
	if deployed {
		if state, err = c.runtime.InspectByName(ctx, name); err != nil {
			return failed("InspectFailed", err)
		}
		if state == nil {
			return failed("VanishedAfterStart", errors.New("the container disappeared right after it started"))
		}
	}
	return c.observe(ctx, state, deployed)
}

func (c *Controller) converge(ctx context.Context, state *docker.ContainerState, spec docker.ContainerSpec) (deployed bool, err error) {
	switch {
	case state == nil:
		return true, c.createAndStart(ctx, spec)
	case !docker.SameImageRef(state.Image, spec.Image) || state.Labels[configLabelKey] != spec.Labels[configLabelKey] || !onNetwork(state, spec.Network.Name):
		if err := c.remove(ctx, state); err != nil {
			return false, err
		}
		return true, c.createAndStart(ctx, spec)
	case !state.Running:
		if err := c.runtime.Start(ctx, state.ID); err == nil {
			return true, nil
		}
		// A stopped container cannot start again once an app network it joined is gone.
		if err := c.remove(ctx, state); err != nil {
			return false, err
		}
		return true, c.createAndStart(ctx, spec)
	}
	return false, nil
}

func (c *Controller) desiredSpec(ctx context.Context, settings store.TailscaleSettings) (docker.ContainerSpec, error) {
	network, volume := NetworkName(c.prefix), VolumeName(c.prefix)
	if err := c.ensureNetwork(ctx, network); err != nil {
		return docker.ContainerSpec{}, fmt.Errorf("ensure network: %w", err)
	}
	if err := docker.EnsureVolumeFor(ctx, c.runtime, volume, volumeOwner(volume)); err != nil {
		return docker.ContainerSpec{}, fmt.Errorf("ensure state volume: %w", err)
	}
	key, err := c.keys.Resolve(ctx, store.TailscaleSecretsKey(), store.TailscaleAuthKeyEnvKey)
	if err != nil {
		return docker.ContainerSpec{}, fmt.Errorf("resolve auth key: %w", err)
	}
	env := map[string]string{
		"TS_AUTHKEY": tailnet.LoginKey(key),
		// The key is only used while the stored identity is not logged in.
		"TS_AUTH_ONCE": "true",
		"TS_STATE_DIR": stateDir,
		"TS_SOCKET":    socketPath,
		// Userspace needs no device or capability, and inbound traffic ends in
		// this container's own loopback, never on the host.
		"TS_USERSPACE": "true",
	}
	if settings.Hostname != "" {
		env["TS_HOSTNAME"] = settings.Hostname
	}
	if len(settings.Tags) > 0 {
		env["TS_EXTRA_ARGS"] = "--advertise-tags=" + strings.Join(settings.Tags, ",")
	}
	spec := docker.ContainerSpec{
		Name: ContainerName(c.prefix), Image: imageRef(), Env: env,
		Volumes:       []docker.VolumeMount{{Name: volume, ContainerPath: stateDir}},
		NetworkMode:   network,
		Network:       &docker.NetworkAttachment{Name: network},
		ExtraHosts:    []string{hostGatewayEntry},
		RestartPolicy: "unless-stopped",
		Labels:        c.ownerLabels(),
	}
	spec.Labels[configLabelKey] = c.configHash(key, env)
	return spec, nil
}

func (c *Controller) ownerLabels() map[string]string {
	labels := map[string]string{roleLabelKey: ControllerName}
	if c.instanceID != "" {
		labels[appspec.InstanceLabelKey] = c.instanceID
	}
	return labels
}

func volumeOwner(volume string) docker.VolumeOwner {
	return docker.VolumeOwner{App: ControllerName, Name: volume}
}

func (c *Controller) ensureNetwork(ctx context.Context, name string) error {
	var err error
	if l, ok := c.runtime.(docker.LabeledNetworkEnsurer); ok {
		_, err = l.EnsureLabeledNetwork(ctx, name, c.ownerLabels())
	} else {
		_, err = c.runtime.EnsureNetwork(ctx, name)
	}
	return err //nolint:wrapcheck // the caller adds the context
}

// configHash is keyed, so the label cannot be used to test guesses of the auth key.
func (c *Controller) configHash(key string, env map[string]string) string {
	secret := []byte(key)
	if d, ok := c.keys.(keyDeriver); ok {
		if k := d.DeriveKey(hashPurpose); len(k) > 0 {
			secret = k
		}
	}
	names := make([]string, 0, len(env))
	for n := range env {
		names = append(names, n)
	}
	slices.Sort(names)
	mac := hmac.New(sha256.New, secret)
	for _, n := range names {
		_, _ = mac.Write([]byte(n + "=" + env[n] + "\x00"))
	}
	return hex.EncodeToString(mac.Sum(nil))
}

func (c *Controller) owns(s *docker.ContainerState) bool { return ownedBy(s, c.instanceID) }

func ownedBy(s *docker.ContainerState, instanceID string) bool {
	instance := s.Labels[appspec.InstanceLabelKey]
	if instanceID != "" && instance != "" && instance != instanceID {
		return false
	}
	return s.Labels[roleLabelKey] == ControllerName
}

func onNetwork(s *docker.ContainerState, name string) bool {
	return slices.ContainsFunc(s.Networks, func(n docker.ContainerNetwork) bool { return n.Name == name })
}

func (c *Controller) createAndStart(ctx context.Context, spec docker.ContainerSpec) error {
	id, err := c.runtime.Create(ctx, spec)
	if err != nil {
		return fmt.Errorf("create %q: %w", spec.Name, err)
	}
	if err := c.runtime.Start(ctx, id); err != nil {
		return fmt.Errorf("start %q: %w", spec.Name, err)
	}
	return nil
}

func (c *Controller) remove(ctx context.Context, s *docker.ContainerState) error {
	if s.Running {
		if err := c.runtime.Stop(ctx, s.ID, stopTimeout); err != nil {
			return fmt.Errorf("stop %q: %w", s.Name, err)
		}
	}
	if err := c.runtime.Remove(ctx, s.ID, true); err != nil {
		return fmt.Errorf("remove %q: %w", s.Name, err)
	}
	return nil
}

// cleanup undoes a connection: log the device out, then remove the container,
// its state volume and its network. Whatever does not carry our labels stays.
func (c *Controller) cleanup(ctx context.Context, state *docker.ContainerState, owned bool) error {
	if owned {
		if state.Running {
			// Best effort: the key may be revoked already, and the state goes either way.
			_, _ = c.exec(ctx, state.ID, nil, "tailscale", "logout")
		}
		if err := c.remove(ctx, state); err != nil {
			return err
		}
	}
	if state == nil || owned {
		if err := c.removeStateVolume(ctx, VolumeName(c.prefix)); err != nil {
			return fmt.Errorf("remove state volume: %w", err)
		}
		if err := c.removeOwnNetwork(ctx, NetworkName(c.prefix)); err != nil {
			return fmt.Errorf("remove network: %w", err)
		}
	}
	if err := c.store.FinishTailscaleCleanup(ctx); err != nil {
		return fmt.Errorf("finish cleanup: %w", err)
	}
	return nil
}

func (c *Controller) removeStateVolume(ctx context.Context, name string) error {
	r, canRemove := c.runtime.(docker.VolumeRemover)
	o, canCheck := c.runtime.(docker.VolumeOwnerChecker)
	if !canRemove || !canCheck {
		return nil
	}
	ours, err := o.VolumeOwnedBy(ctx, name, volumeOwner(name))
	if err != nil || !ours {
		return err //nolint:wrapcheck // the caller adds the context
	}
	if err := r.RemoveVolume(ctx, name); err != nil && !cerrdefs.IsNotFound(err) {
		return err //nolint:wrapcheck // the caller adds the context
	}
	return nil
}

func (c *Controller) removeOwnNetwork(ctx context.Context, name string) error {
	networks, err := c.runtime.ListNetworksByPrefix(ctx, name)
	if err != nil {
		return err //nolint:wrapcheck // the caller adds the context
	}
	for _, n := range networks {
		if n.Name == name && c.ownsLabels(n.Labels) {
			return c.runtime.RemoveNetwork(ctx, name) //nolint:wrapcheck // the caller adds the context
		}
	}
	return nil
}

func (c *Controller) ownsLabels(have map[string]string) bool {
	for k, v := range c.ownerLabels() {
		if have[k] != v {
			return false
		}
	}
	return true
}

// StateKeeper says whether the node's identity must survive.
type StateKeeper interface {
	TailscaleStateKept(ctx context.Context) (bool, error)
}

// DesiredVolumes names the state volume until a disconnect, so a paused node is
// never mistaken for a leftover.
func DesiredVolumes(ctx context.Context, st StateKeeper, prefix string) ([]string, error) {
	kept, err := st.TailscaleStateKept(ctx)
	if err != nil || !kept {
		return nil, err //nolint:wrapcheck // already names the store call
	}
	return []string{VolumeName(prefix)}, nil
}

func ready(status reconcile.ConditionStatus, reason, message string) reconcile.Result {
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type: reconcile.ConditionTypeReady, Status: status, Reason: reason, Message: message,
	}}}
}

func failed(reason string, err error) (reconcile.Result, error) {
	return ready(reconcile.ConditionFalse, reason, err.Error()), fmt.Errorf("tailscale: %w", err)
}

func envDuration(name string, fallback time.Duration) time.Duration {
	if d, err := time.ParseDuration(strings.TrimSpace(os.Getenv(name))); err == nil && d > 0 {
		return d
	}
	return fallback
}

func envInt(name string, fallback int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name))); err == nil && n > 0 {
		return n
	}
	return fallback
}
