package application

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/credbroker"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/runtimesettings/registrymirror"
	"github.com/glincker/levelrail/internal/secretmask"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// brokerSidecarSuffix names the broker "<target>-broker". Like the egress sidecar it falls outside
// the app container name shape, so app container listings never match it.
const brokerSidecarSuffix = "-broker"

const (
	brokerTargetIDLabelKey = appspec.ReservedLabelPrefix + "broker-target-id"
	brokerConfigLabelKey   = appspec.ReservedLabelPrefix + "broker-config"
	brokerSecretDir        = "/tmp/broker" //nolint:gosec // a tmpfs path, not a credential
	brokerRunAs            = 65532
	brokerTargetStartLabel = appspec.ReservedLabelPrefix + "broker-target-started"
	// Defaults for the proxy limits, overridable through the environment.
	envBrokerMemoryMB    = "LEVELRAIL_BROKER_MEMORY_MB"
	envBrokerCPUMilli    = "LEVELRAIL_BROKER_CPU_MILLI"
	defaultBrokerMemMB   = 384
	defaultBrokerCPUMill = 250
	// brokerDummyKey is what an app holding a brokered key variable sees; the real value never reaches it.
	brokerDummyKey = "brokered"
)

// BrokerSource lists an app's credential broker routes.
type BrokerSource interface {
	ListAppBrokers(ctx context.Context, app string) ([]store.AppBroker, error)
}

// BrokerSettings returns the broker image and loopback port, read live.
type BrokerSettings func(ctx context.Context) (image string, port int)

type brokerState struct {
	mu     sync.Mutex
	salt   []byte
	pushed map[string]string
}

// WithBrokerMemory sets the live source of the broker memory limit in MiB; without it the default applies.
func WithBrokerMemory(fn func(ctx context.Context) int) Option {
	return func(ctrl *Controller) { ctrl.brokerMemMiB = fn }
}

// brokerMemory is the proxy limit in MiB. The exec that delivers secrets maps the whole proxy binary, so a small limit OOM kills it.
func (c *Controller) brokerMemory(ctx context.Context) int {
	if c.brokerMemMiB != nil {
		if n := c.brokerMemMiB(ctx); n > 0 {
			return n
		}
	}
	return envInt(envBrokerMemoryMB, defaultBrokerMemMB)
}

// WithCredentialBroker enables per-app credential brokers: routes come from src, values from the secret resolver.
func WithCredentialBroker(src BrokerSource, settings BrokerSettings) Option {
	// ref: d6ba464722ff
	return func(ctrl *Controller) {
		ctrl.brokerSrc, ctrl.brokerSettings = src, settings
		ctrl.broker = &brokerState{salt: randomSalt(), pushed: map[string]string{}}
	}
}

// WithImageMirrorFallbacks makes the broker image pull honour registry.mirror_fallbacks like first install.
func WithImageMirrorFallbacks(fn func(ctx context.Context) []string) Option {
	return func(ctrl *Controller) { ctrl.imageFallbacks = fn }
}

// brokerPullTimeout bounds the mirror pull of the broker image.
var brokerPullTimeout = 3 * time.Minute

// pullWithFallbacks pulls ref through the ordered fallback registries and tags the
// winner back to ref. Any failure is left to Create, which pulls ref directly and reports the real error.
func (c *Controller) pullWithFallbacks(ctx context.Context, ref string) {
	if c.imageFallbacks == nil {
		return
	}
	fallbacks := c.imageFallbacks(ctx)
	puller, okPull := c.runtime.(docker.ImagePuller)
	pinner, okTag := c.runtime.(docker.ImagePinner)
	if len(fallbacks) == 0 || !okPull || !okTag {
		return
	}
	// An image already on the host needs no pull, and a dead mirror must not stall the reconcile.
	if insp, ok := c.runtime.(docker.ImageInspector); ok {
		if id, err := insp.InspectImageID(ctx, ref); err == nil && id != "" {
			return
		}
	}
	ctx, cancel := context.WithTimeout(ctx, brokerPullTimeout)
	defer cancel()
	_ = registrymirror.PullFirst(ctx, ref, fallbacks,
		func(ctx context.Context, r string) error { return puller.PullImage(ctx, r, nil) },
		pinner.TagImage)
}

func randomSalt() []byte {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return b
}

func brokerSidecarName(target string) string { return target + brokerSidecarSuffix }

// brokerEnv returns the base URL and dummy key variables the app gets for its routes.
func (c *Controller) brokerEnv(ctx context.Context) (map[string]string, error) {
	if c.brokerSrc == nil {
		return nil, nil
	}
	routes, err := c.brokerSrc.ListAppBrokers(ctx, c.serviceName)
	if err != nil {
		return nil, fmt.Errorf("list credential brokers: %w", err)
	}
	if len(routes) == 0 {
		return nil, nil
	}
	_, port := c.brokerSettings(ctx)
	env := map[string]string{}
	for _, r := range routes {
		if r.BaseURLEnv != "" {
			env[r.BaseURLEnv] = "http://127.0.0.1:" + strconv.Itoa(port) + "/" + r.Name
		}
		if r.KeyEnv != "" {
			env[r.KeyEnv] = brokerDummyKey
		}
	}
	return env, nil
}

// dropBrokeredSecrets removes any env var that carries a secret a broker holds, so the app never has both.
// A lookup failure is returned so the app is never started with a key the broker was meant to hold.
func (c *Controller) dropBrokeredSecrets(ctx context.Context, env map[string]string, desired *store.DesiredService) error {
	if c.brokerSrc == nil || len(desired.SecretEnv) == 0 {
		return nil
	}
	routes, err := c.brokerSrc.ListAppBrokers(ctx, c.serviceName)
	if err != nil {
		return fmt.Errorf("list credential brokers: %w", err)
	}
	for _, r := range routes {
		for _, ref := range desired.SecretEnv {
			if ref.Name == r.SecretName && r.KeyEnv != ref.Name {
				delete(env, ref.Name)
			}
		}
	}
	return nil
}

// brokerAllowEntries are the upstream host:port pairs a broker needs through the app's egress allowlist.
func (c *Controller) brokerAllowEntries(ctx context.Context) []store.ServiceEgressAllow {
	if c.brokerSrc == nil {
		return nil
	}
	routes, err := c.brokerSrc.ListAppBrokers(ctx, c.serviceName)
	if err != nil {
		return nil
	}
	var out []store.ServiceEgressAllow
	for _, r := range routes {
		u, err := url.Parse(r.Upstream)
		if err != nil || u.Hostname() == "" {
			continue
		}
		port := 443
		if p, err := strconv.Atoi(u.Port()); err == nil {
			port = p
		}
		out = append(out, store.ServiceEgressAllow{Host: u.Hostname(), Port: port})
	}
	return out
}

// withBrokerHosts returns policy plus the broker upstreams, never touching the stored policy.
// added lists the host:port pairs that were not already allowed, so the widening is visible.
func (c *Controller) withBrokerHosts(ctx context.Context, policy *store.ServiceEgressPolicy) (*store.ServiceEgressPolicy, []string) {
	extra := c.brokerAllowEntries(ctx)
	if policy == nil || len(extra) == 0 {
		return policy, nil
	}
	have := map[string]bool{}
	for _, a := range policy.Allow {
		have[a.Host+":"+strconv.Itoa(a.Port)] = true
	}
	var added []string
	for _, a := range extra {
		k := a.Host + ":" + strconv.Itoa(a.Port)
		if !have[k] {
			have[k] = true
			added = append(added, k)
		}
	}
	cp := *policy
	cp.Allow = append(append([]store.ServiceEgressAllow{}, policy.Allow...), extra...)
	return &cp, added
}

func brokerConfigHash(image string, port, memMiB int, appID string, routes []credbroker.Route) string {
	b, _ := json.Marshal(routes)
	sum := sha256.Sum256([]byte(image + "|" + strconv.Itoa(port) + "|" + strconv.Itoa(memMiB) + "|" + appID + "|" + string(b)))
	return hex.EncodeToString(sum[:8])
}

// brokerLimits sizes the proxy, a small forwarder that must not starve the app it shares a network with.
func brokerLimits(memMiB int) *docker.Resources {
	return &docker.Resources{
		MemoryBytes: int64(memMiB) << 20,
		NanoCPUs:    int64(envInt(envBrokerCPUMilli, defaultBrokerCPUMill)) * 1_000_000,
	}
}

func envInt(key string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(key)); err == nil && n > 0 {
		return n
	}
	return def
}

func brokerSidecarSpec(target, appID, appStarted, image string, port, memMiB int, routes []credbroker.Route, cfg string) (docker.ContainerSpec, error) {
	rj, err := json.Marshal(routes)
	if err != nil {
		return docker.ContainerSpec{}, err
	}
	return docker.ContainerSpec{
		Name:        brokerSidecarName(target),
		Image:       image,
		Command:     []string{"credential-broker"},
		Env:         map[string]string{credbroker.EnvListen: "127.0.0.1:" + strconv.Itoa(port), credbroker.EnvRoutes: string(rj), credbroker.EnvSecretDir: brokerSecretDir},
		NetworkMode: "container:" + appID,
		Hardened:    true,
		User:        strconv.Itoa(brokerRunAs) + ":" + strconv.Itoa(brokerRunAs),
		Resources:   brokerLimits(memMiB),
		Labels:      map[string]string{brokerTargetIDLabelKey: appID, brokerConfigLabelKey: cfg, brokerTargetStartLabel: appStarted},
	}, nil
}

func (c *Controller) brokerSidecars(ctx context.Context) ([]docker.ContainerState, error) {
	all, err := c.listPrefix(ctx, c.serviceName+"-")
	if err != nil {
		return nil, fmt.Errorf("list containers for %s: %w", c.serviceName, err)
	}
	var out []docker.ContainerState
	for _, cs := range all {
		if t, ok := strings.CutSuffix(cs.Name, brokerSidecarSuffix); ok && ownsContainer(c.serviceName, t) && c.ownsInstance(cs) {
			out = append(out, cs)
		}
	}
	return out, nil
}

func (c *Controller) removeAllBrokerSidecars(ctx context.Context) error {
	if c.brokerSrc == nil {
		return nil
	}
	existing, err := c.brokerSidecars(ctx)
	if err != nil {
		return err
	}
	return c.removeContainers(ctx, existing)
}

func brokerCondition(status reconcile.ConditionStatus, reason, msg string) reconcile.Condition {
	return reconcile.Condition{Type: "CredentialBrokerReady", Status: status, Reason: reason, Message: msg}
}

// reconcileBroker converges one broker sidecar per running app container, or removes them when no route is set.
func (c *Controller) reconcileBroker(ctx context.Context, targets []string) reconcile.Condition {
	if c.brokerSrc == nil {
		return brokerCondition(reconcile.ConditionUnknown, "NotConfigured", "")
	}
	routes, err := c.brokerSrc.ListAppBrokers(ctx, c.serviceName)
	if err != nil {
		return brokerCondition(reconcile.ConditionFalse, "BrokerApplyFailed", err.Error())
	}
	existing, err := c.brokerSidecars(ctx)
	if err != nil {
		return brokerCondition(reconcile.ConditionFalse, "BrokerApplyFailed", err.Error())
	}
	byName := map[string]docker.ContainerState{}
	wanted := map[string]bool{}
	for _, cs := range existing {
		byName[cs.Name] = cs
	}
	if len(routes) > 0 {
		for _, t := range targets {
			wanted[brokerSidecarName(t)] = true
		}
	}
	for _, cs := range existing {
		if !wanted[cs.Name] {
			if err := c.removeContainers(ctx, []docker.ContainerState{cs}); err != nil {
				return brokerCondition(reconcile.ConditionFalse, "BrokerApplyFailed", err.Error())
			}
		}
	}
	if len(routes) == 0 {
		return brokerCondition(reconcile.ConditionUnknown, "NotConfigured", "")
	}
	if len(targets) == 0 {
		return brokerCondition(reconcile.ConditionUnknown, "NoRunningTargets", "")
	}
	for _, t := range targets {
		if reason, err := c.ensureBroker(ctx, t, byName[brokerSidecarName(t)], routes); err != nil {
			return brokerCondition(reconcile.ConditionFalse, reason, err.Error())
		}
	}
	return brokerCondition(reconcile.ConditionTrue, "BrokerApplied", "")
}

var errBrokerImage = errors.New("no credential broker image is configured: this build has no published image, set egress.broker_image to an image that contains the levelrail binary")

func (c *Controller) ensureBroker(ctx context.Context, target string, existing docker.ContainerState, routes []store.AppBroker) (string, error) {
	app, err := c.inspectByName(ctx, target)
	if err != nil {
		return "BrokerApplyFailed", fmt.Errorf("inspect %q for broker: %w", target, err)
	}
	if app == nil || !app.Running {
		return "", nil
	}
	image, port := c.brokerSettings(ctx)
	if image == "" {
		return "BrokerImageMissing", errBrokerImage
	}
	cfgRoutes := make([]credbroker.Route, len(routes))
	for i, r := range routes {
		cfgRoutes[i] = credbroker.Route{Name: r.Name, Upstream: r.Upstream, Header: r.Header, ValuePrefix: r.ValuePrefix}
	}
	memMiB := c.brokerMemory(ctx)
	cfg := brokerConfigHash(image, port, memMiB, app.ID, cfgRoutes)
	secrets, reason, err := c.brokerSecrets(ctx, routes)
	if err != nil {
		return reason, err
	}
	id := existing.ID
	started := c.appStartStamp(ctx, target)
	// A restarted app keeps its ID but gets a new network namespace, so the proxy must be recreated to join it.
	if existing.Name == brokerSidecarName(target) && (!existing.Running || existing.Labels[brokerTargetIDLabelKey] != app.ID || existing.Labels[brokerConfigLabelKey] != cfg || existing.Labels[brokerTargetStartLabel] != started) {
		if err := c.removeContainers(ctx, []docker.ContainerState{existing}); err != nil {
			return "BrokerApplyFailed", fmt.Errorf("remove stale broker %q: %w", existing.Name, err)
		}
		c.forgetBrokerPush(id)
		id = ""
	}
	if id == "" {
		c.pullWithFallbacks(ctx, image)
		spec, err := brokerSidecarSpec(target, app.ID, started, image, port, memMiB, cfgRoutes, cfg)
		if err != nil {
			return "BrokerApplyFailed", err
		}
		if id, err = c.createContainer(ctx, spec); err != nil {
			return "BrokerApplyFailed", fmt.Errorf("create broker %q: %w", spec.Name, err)
		}
		if err := c.startContainer(ctx, id); err != nil {
			return "BrokerApplyFailed", fmt.Errorf("start broker %q: %w", spec.Name, err)
		}
	}
	return c.pushBrokerSecrets(ctx, id, secrets)
}

// appStartStamp is the app's last start time, empty when the transport cannot report it.
func (c *Controller) appStartStamp(ctx context.Context, name string) string {
	insp, ok := c.runtime.(docker.ExitStateInspector)
	if !ok {
		return ""
	}
	st, err := insp.InspectExitState(ctx, name)
	if err != nil || st == nil || st.StartedAt.IsZero() {
		return ""
	}
	return st.StartedAt.UTC().Format(time.RFC3339Nano)
}

// brokerSecrets resolves each route's secret. An error names the secret, never its value.
func (c *Controller) brokerSecrets(ctx context.Context, routes []store.AppBroker) (map[string]string, string, error) {
	if c.secretResolver == nil {
		return nil, "BrokerSecretMissing", errors.New("no secret resolver is configured")
	}
	if err := c.refuseReservedSecretOwner(); err != nil {
		return nil, "BrokerApplyFailed", err
	}
	out := make(map[string]string, len(routes))
	for _, r := range routes {
		ok, err := c.secretResolver.Exists(ctx, c.serviceName, r.SecretName)
		if err != nil {
			return nil, "BrokerApplyFailed", fmt.Errorf("check secret %q: %w", r.SecretName, err)
		}
		if !ok {
			return nil, "BrokerSecretMissing", fmt.Errorf("secret %q for route %q does not exist", r.SecretName, r.Name)
		}
		v, err := c.secretResolver.Resolve(ctx, c.serviceName, r.SecretName)
		if err != nil {
			return nil, "BrokerApplyFailed", fmt.Errorf("resolve secret %q: %w", r.SecretName, err)
		}
		secretmask.Label(secretmask.RefNamespace(c.serviceName), r.SecretName, v)
		out[r.Name] = v
	}
	return out, "", nil
}

func (c *Controller) forgetBrokerPush(id string) {
	c.broker.mu.Lock()
	delete(c.broker.pushed, id)
	c.broker.mu.Unlock()
}

// pushBrokerSecrets streams the values over exec stdin into the broker's tmpfs, only when they changed.
// The rootfs is read-only so an archive copy cannot work, and stdin keeps values out of argv, env and disk.
func (c *Controller) pushBrokerSecrets(ctx context.Context, id string, secrets map[string]string) (string, error) {
	fp := c.brokerFingerprint(secrets)
	c.broker.mu.Lock()
	same := c.broker.pushed[id] == fp
	c.broker.mu.Unlock()
	if same {
		return "", nil
	}
	payload, err := json.Marshal(secrets)
	if err != nil {
		return "BrokerApplyFailed", errors.New("encode broker credentials failed")
	}
	// The broker is PID 1, so its own binary is reachable without knowing the image layout.
	cmd := []string{"/proc/1/exe", "credential-broker", "ingest", brokerSecretDir}
	out, err := c.runtime.ExecWithInput(ctx, id, cmd, bytes.NewReader(payload))
	if err != nil {
		return "BrokerApplyFailed", brokerDeliveryError(err, secrets)
	}
	_, derr := io.Copy(io.Discard, out)
	_ = out.Close()
	if derr != nil {
		return "BrokerApplyFailed", brokerDeliveryError(derr, secrets)
	}
	c.broker.mu.Lock()
	c.broker.pushed[id] = fp
	c.broker.mu.Unlock()
	return "", nil
}

// brokerDeliveryError keeps the cause visible in the condition but masks any secret value it might echo.
func brokerDeliveryError(cause error, secrets map[string]string) error {
	msg := cause.Error()
	for _, v := range secrets {
		if v != "" {
			msg = strings.ReplaceAll(msg, v, "***")
		}
	}
	return errors.New("write broker credentials failed: " + msg)
}

// brokerFingerprint is a salted in-memory digest, so a changed secret is noticed without storing or labelling it.
func (c *Controller) brokerFingerprint(secrets map[string]string) string {
	h := sha256.New()
	h.Write(c.broker.salt)
	names := make([]string, 0, len(secrets))
	for n := range secrets {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		h.Write([]byte(n + "\x00" + secrets[n] + "\x00"))
	}
	return hex.EncodeToString(h.Sum(nil))
}
