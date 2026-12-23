// Package cloudflaretunnel implements the reconcile.Controller that
// converges a single, platform-wide desired state (store.
// CloudflareTunnelSettings plus a token in internal/secrets) to a
// running or absent cloudflared container, letting an operator expose
// this control plane (or, via their own Cloudflare-side routing, one of
// its apps) to the internet without opening an inbound port.
//
// Shaped after internal/reconcile/database's Controller: a single
// container, created and started through docker.Runtime like every
// other container this codebase manages, never shelled out to. Unlike a
// database, this resource has no per-name identity (there is exactly
// one tunnel connection per control plane, the same "id = 1" singleton
// shape store.GitHubAppConnection already establishes) and no volume:
// cloudflared is stateless, so any config change recreates the container.
package cloudflaretunnel

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tunnelpeer"
)

// image is the official Cloudflare Tunnel daemon image, run as a
// container like every other process this codebase manages: Levelrail
// never shells out to a cloudflared binary itself.
const defaultImage = "cloudflare/cloudflared:2026.10.7"

// imageEnv overrides the pinned tag so an operator can bump or mirror it
// without a new release.
const imageEnv = "APP_CLOUDFLARED_IMAGE"

func imageRef() string {
	if v := strings.TrimSpace(os.Getenv(imageEnv)); v != "" {
		return v
	}
	return defaultImage
}

// Opt-in for installs whose services listen on loopback only; the docker guard still applies.
const networkEnv = "APP_CLOUDFLARED_NETWORK"

// Lets a public hostname target services on the host without knowing the bridge gateway IP.
const hostGatewayEntry = "host.docker.internal:host-gateway"

const (
	roleLabelKey   = appspec.ReservedLabelPrefix + "role"
	roleLabelValue = ControllerName
	// configLabelKey holds a keyed hash of the settings a container was created with.
	configLabelKey = appspec.ReservedLabelPrefix + "tunnel-config"
	hashPurpose    = "cloudflare-tunnel-config"
)

const officialRepo = "cloudflare/cloudflared"

const defaultStopTimeout = 10 * time.Second

// defaultPrefix mirrors application.defaultNetworkPrefix's own fallback:
// used only when no brand-derived prefix was configured.
const defaultPrefix = "platform"

// ControllerName identifies this controller in reconcile_status
// (store.GetConditions), the fixed name GET
// /api/v1/settings/cloudflare-tunnel reads status from. A fixed string,
// not a per-resource name like databaseControllerName produces, because
// this resource is a platform-wide singleton.
const ControllerName = "cloudflare-tunnel"

// tunnelEnvKey is the env var name cloudflared's own image reads a
// tunnel token from when no --token argument is passed on its command
// line. Env, not a command-line argument, deliberately: a command-line
// --token would appear in this container's inspected Config.Cmd
// (visible to anything with Docker socket access), where an env var
// (still visible via inspect, but not additionally duplicated into
// process listings/shell history the way a CLI arg pattern invites)
// matches how every other credential this codebase injects into a
// container (POSTGRES_PASSWORD, MYSQL_ROOT_PASSWORD) already flows.
const tunnelEnvKey = "TUNNEL_TOKEN"

// Store is the narrow surface this controller needs from internal/store,
// so tests can fake it without a real database. *store.DB satisfies
// this.
type Store interface {
	GetCloudflareTunnelSettings(ctx context.Context) (store.CloudflareTunnelSettings, error)
}

// TokenResolver is the narrow surface this controller needs from
// internal/secrets.Manager, mirroring application.SecretResolver's exact
// shape. *secrets.Manager satisfies this structurally.
type TokenResolver interface {
	Exists(ctx context.Context, serviceName, envKey string) (bool, error)
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

// keyDeriver is the optional TokenResolver capability that keys the config hash.
type keyDeriver interface {
	DeriveKey(purpose string) []byte
}

// Controller converges the desired Cloudflare Tunnel config to a
// running or absent cloudflared container.
type Controller struct {
	store      Store
	tokens     TokenResolver
	runtime    docker.Runtime
	prefix     string
	instanceID string
	// originPorts are the host ports probed when no route names one.
	originPorts []int
	now         func() time.Time
}

// Option configures optional Controller behavior.
type Option func(*Controller)

// WithContainerPrefix sets the prefix ContainerName derives the
// cloudflared container's name from (typically brand.Brand.ShortName),
// the same "prefix, not a hardcoded name" shape
// application.WithNetworkPrefix establishes. Without one configured,
// ContainerName falls back to defaultPrefix.
func WithContainerPrefix(prefix string) Option {
	return func(c *Controller) { c.prefix = prefix }
}

// WithInstanceID sets the control plane instance ID used to prove container ownership.
func WithInstanceID(id string) Option {
	return func(c *Controller) { c.instanceID = id }
}

// New builds a Controller. tokens may be nil (no secrets master key
// configured): Reconcile then treats every enabled tunnel as if it has
// no token, the same "known, permanent, documented block" shape
// database.Controller's credentialsBlockedResult already establishes
// for Postgres/MySQL/MongoDB without WithPostgresCredentials/etc.
func New(st Store, tokens TokenResolver, runtime docker.Runtime, opts ...Option) *Controller {
	c := &Controller{store: st, tokens: tokens, runtime: runtime, now: time.Now}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Name implements reconcile.Controller.
func (c *Controller) Name() string { return ControllerName }

// ContainerName derives the cloudflared container's deterministic name
// from prefix (typically brand.Brand.ShortName), mirroring
// application.NetworkName's own "prefix + fixed suffix" shape. This
// container is a platform-wide singleton, not per-resource, so unlike
// application.ContainerName/database's containerName it needs no
// resource name folded in.
func ContainerName(prefix string) string {
	if prefix == "" {
		prefix = defaultPrefix
	}
	return prefix + "-cloudflared"
}

// Reconcile implements reconcile.Controller.
func (c *Controller) Reconcile(ctx context.Context) (reconcile.Result, error) {
	settings, err := c.store.GetCloudflareTunnelSettings(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("cloudflare-tunnel: get settings: %w", err)
	}

	target := ContainerName(c.prefix)

	state, err := c.runtime.InspectByName(ctx, target)
	if err != nil {
		return notReady("InspectFailed", err), fmt.Errorf("cloudflare-tunnel: inspect %q: %w", target, err)
	}

	hasToken, err := c.tokenExists(ctx)
	if err != nil {
		return notReady("TokenCheckFailed", err), fmt.Errorf("cloudflare-tunnel: check token: %w", err)
	}

	owned := state != nil && c.owns(state)

	if !settings.Enabled || !hasToken {
		tunnelpeer.Disable()
		// A container that only shares the name is not ours to remove.
		if owned {
			if err := c.remove(ctx, state); err != nil {
				return notReady("RemoveFailed", err), fmt.Errorf("cloudflare-tunnel: remove %q: %w", target, err)
			}
		}
		return absentResult(settings, hasToken), nil
	}
	// Deferred so trust always reflects what this pass left running.
	var subnet netip.Prefix
	defer func() { c.publishPeer(ctx, subnet) }()

	if state != nil && !owned {
		return nameConflict(target), nil
	}

	if !hostNetworkOptIn() {
		if subnet, err = c.ensureNetwork(ctx); err != nil {
			return notReady("NetworkFailed", err), fmt.Errorf("cloudflare-tunnel: %w", err)
		}
	}

	token, err := c.tokens.Resolve(ctx, store.CloudflareTunnelSecretsKey(), store.CloudflareTunnelTokenEnvKey)
	if err != nil {
		return notReady("TokenResolveFailed", err), fmt.Errorf("cloudflare-tunnel: resolve token: %w", err)
	}
	spec := c.desiredSpec(target, token)

	justDeployed := false
	switch {
	case state == nil:
		if err := c.createAndStart(ctx, spec); err != nil {
			if isNameInUse(err) {
				return nameConflict(target), nil
			}
			reason := "CreateFailed"
			var startErr *startAfterCreateError
			if errors.As(err, &startErr) {
				reason = "StartFailedAfterCreate"
			}
			return notReady(reason, err), fmt.Errorf("cloudflare-tunnel: %w", err)
		}
		justDeployed = true

	case !docker.SameImageRef(state.Image, spec.Image) || state.Labels[configLabelKey] != spec.Labels[configLabelKey] ||
		(spec.Network != nil && !onlyOn(state, spec.Network.Name)):
		if err := c.replace(ctx, state, spec); err != nil {
			return notReady("ReplaceFailed", err), fmt.Errorf("cloudflare-tunnel: %w", err)
		}
		justDeployed = true

	case !state.Running:
		tunnelpeer.Invalidate()
		if err := c.runtime.Start(ctx, state.ID); err != nil {
			return notReady("StartFailed", err), fmt.Errorf("cloudflare-tunnel: restart %q: %w", target, err)
		}
		justDeployed = true
	}

	if justDeployed {
		state, err = c.runtime.InspectByName(ctx, target)
		if err != nil {
			return notReady("InspectFailed", err), fmt.Errorf("cloudflare-tunnel: re-inspect %q after start: %w", target, err)
		}
		if state == nil {
			return notReady("VanishedAfterStart", nil), fmt.Errorf("cloudflare-tunnel: %q disappeared immediately after starting it", target)
		}
	}

	res := c.health(ctx, state, justDeployed)
	if subnet.IsValid() && !hostNetworked(state) && connected(res) {
		res = c.checkOrigin(ctx, state, subnet, res)
	}
	if connected(res) {
		res = c.checkOriginErrors(ctx, state, res)
	}
	return res, nil
}

func connected(r reconcile.Result) bool {
	return len(r.Conditions) == 1 && r.Conditions[0].Status == reconcile.ConditionTrue
}

func (c *Controller) desiredSpec(name, token string) docker.ContainerSpec {
	spec := docker.ContainerSpec{
		Name:    name,
		Image:   imageRef(),
		Env:     map[string]string{tunnelEnvKey: token},
		Command: []string{"tunnel", "--no-autoupdate", "--metrics", metricsAddr(), "run"},
		// Platform container: it must come back after a daemon or host restart.
		RestartPolicy: "unless-stopped",
	}
	if hostNetworkOptIn() {
		spec.NetworkMode = "host"
	} else {
		network := NetworkName(c.prefix)
		// Both are set so the container joins this network only, never the default bridge too.
		spec.NetworkMode, spec.Network = network, &docker.NetworkAttachment{Name: network}
		spec.ReservedNetwork = true
		spec.ExtraHosts = []string{hostGatewayEntry}
	}
	spec.Labels = map[string]string{
		roleLabelKey:   roleLabelValue,
		configLabelKey: c.configHash(token, spec),
	}
	if c.instanceID != "" {
		spec.Labels[appspec.InstanceLabelKey] = c.instanceID
	}
	return spec
}

// configHash is keyed so a label read from the Docker socket cannot be used to test token guesses.
func (c *Controller) configHash(token string, spec docker.ContainerSpec) string {
	var key []byte
	if d, ok := c.tokens.(keyDeriver); ok {
		key = d.DeriveKey(hashPurpose)
	}
	if len(key) == 0 {
		key = []byte(token)
	}
	mac := hmac.New(sha256.New, key)
	for _, part := range append([]string{token, spec.NetworkMode, strings.Join(spec.ExtraHosts, ",")}, spec.Command...) {
		_, _ = mac.Write([]byte(part + "\x00"))
	}
	return hex.EncodeToString(mac.Sum(nil))
}

// owns reports whether this control plane created the container.
func (c *Controller) owns(s *docker.ContainerState) bool {
	instance := s.Labels[appspec.InstanceLabelKey]
	if c.instanceID != "" && instance != "" && instance != c.instanceID {
		return false
	}
	if s.Labels[roleLabelKey] == roleLabelValue {
		return true
	}
	// Containers from releases before the role label carry only the instance label.
	if c.instanceID == "" || instance != c.instanceID || s.Labels[appspec.AppLabelKey] != "" {
		return false
	}
	repo := imageRepo(s.Image)
	return repo == officialRepo || repo == imageRepo(imageRef()) || strings.HasPrefix(s.Image, "sha256:")
}

func imageRepo(ref string) string {
	ref, _, _ = strings.Cut(ref, "@")
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		ref = ref[:i]
	}
	return strings.TrimPrefix(ref, "docker.io/")
}

func isNameInUse(err error) bool {
	return strings.Contains(err.Error(), "is already in use")
}

func nameConflict(name string) reconcile.Result {
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: "NameConflict",
		Message: fmt.Sprintf("a container named %q exists that this control plane did not create; rename or remove it", name),
	}}}
}

// tokenExists reports whether a token is available to resolve, treating
// a nil TokenResolver (no secrets master key configured) the same as
// "no token set": the caller cannot tell those two states apart from
// Exists' bool alone, and doesn't need to, since both mean the same
// thing here, no container can be started.
func (c *Controller) tokenExists(ctx context.Context) (bool, error) {
	if c.tokens == nil {
		return false, nil
	}
	return c.tokens.Exists(ctx, store.CloudflareTunnelSecretsKey(), store.CloudflareTunnelTokenEnvKey)
}

// startAfterCreateError marks a createAndStart failure in the Start step,
// after Create already succeeded, so Reconcile can report the
// half-succeeded case under its own condition reason instead of the
// plain create-failure one.
type startAfterCreateError struct{ err error }

func (e *startAfterCreateError) Error() string { return e.err.Error() }
func (e *startAfterCreateError) Unwrap() error { return e.err }

func (c *Controller) createAndStart(ctx context.Context, spec docker.ContainerSpec) error {
	id, err := c.runtime.Create(ctx, spec)
	if err != nil {
		return fmt.Errorf("create %q: %w", spec.Name, err)
	}
	if err := c.runtime.Start(ctx, id); err != nil {
		return &startAfterCreateError{fmt.Errorf("start %q after create: %w", spec.Name, err)}
	}
	return nil
}

// replace stops and removes an existing container whose image no longer
// matches desired state, then creates and starts the replacement.
// Sequential, mirroring database.Controller's replaceContainer, though
// this container is stateless (no volume) so the ordering here is about
// avoiding two cloudflared instances racing to register the same tunnel
// connection, not data corruption.
func (c *Controller) replace(ctx context.Context, old *docker.ContainerState, spec docker.ContainerSpec) error {
	if err := c.remove(ctx, old); err != nil {
		return err
	}
	return c.createAndStart(ctx, spec)
}

func (c *Controller) remove(ctx context.Context, old *docker.ContainerState) error {
	tunnelpeer.Invalidate()
	if old.Running {
		if err := c.runtime.Stop(ctx, old.ID, defaultStopTimeout); err != nil {
			return fmt.Errorf("stop %q: %w", old.Name, err)
		}
	}
	if err := c.runtime.Remove(ctx, old.ID, true); err != nil {
		return fmt.Errorf("remove %q: %w", old.Name, err)
	}
	return nil
}

func notReady(reason string, err error) reconcile.Result {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: reason, Message: msg,
	}}}
}

// absentResult reports the condition for "no container should exist",
// distinguishing the operator's own choice (disabled or never
// configured, ConditionUnknown: not a failure) from an enabled tunnel
// this control plane cannot start yet for lack of a token
// (ConditionFalse: a real, actionable gap, the same "credentials
// missing is a loud False, not a silent Unknown" reasoning
// database.Controller's credentialsBlockedResult already establishes).
func absentResult(settings store.CloudflareTunnelSettings, hasToken bool) reconcile.Result {
	if settings.Enabled && !hasToken {
		return reconcile.Result{Conditions: []reconcile.Condition{{
			Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: "TokenNotConfigured",
			Message: "cloudflare tunnel is enabled but no token has been set",
		}}}
	}
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionUnknown, Reason: "Disabled",
	}}}
}
