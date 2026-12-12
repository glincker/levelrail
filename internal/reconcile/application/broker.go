package application

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/credbroker"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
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
	brokerSecretMaxBytes   = 1 << 20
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

// WithCredentialBroker enables per-app credential brokers: routes come from src, values from the secret resolver.
func WithCredentialBroker(src BrokerSource, settings BrokerSettings) Option {
	// ref: d6ba464722ff
	return func(ctrl *Controller) {
		ctrl.brokerSrc, ctrl.brokerSettings = src, settings
		ctrl.broker = &brokerState{salt: randomSalt(), pushed: map[string]string{}}
	}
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
func (c *Controller) dropBrokeredSecrets(ctx context.Context, env map[string]string, desired *store.DesiredService) {
	if c.brokerSrc == nil || len(desired.SecretEnv) == 0 {
		return
	}
	routes, err := c.brokerSrc.ListAppBrokers(ctx, c.serviceName)
	if err != nil {
		return
	}
	for _, r := range routes {
		for _, ref := range desired.SecretEnv {
			if ref.Name == r.SecretName && r.KeyEnv != ref.Name {
				delete(env, ref.Name)
			}
		}
	}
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
func (c *Controller) withBrokerHosts(ctx context.Context, policy *store.ServiceEgressPolicy) *store.ServiceEgressPolicy {
	extra := c.brokerAllowEntries(ctx)
	if policy == nil || len(extra) == 0 {
		return policy
	}
	cp := *policy
	cp.Allow = append(append([]store.ServiceEgressAllow{}, policy.Allow...), extra...)
	return &cp
}

func brokerConfigHash(image string, port int, appID string, routes []credbroker.Route) string {
	b, _ := json.Marshal(routes)
	sum := sha256.Sum256([]byte(image + "|" + strconv.Itoa(port) + "|" + appID + "|" + string(b)))
	return hex.EncodeToString(sum[:8])
}

func brokerSidecarSpec(target, appID, image string, port int, routes []credbroker.Route, cfg string) (docker.ContainerSpec, error) {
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
		Labels:      map[string]string{brokerTargetIDLabelKey: appID, brokerConfigLabelKey: cfg},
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

var errBrokerImage = errors.New("no credential broker image is configured, set egress.broker_image")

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
	cfg := brokerConfigHash(image, port, app.ID, cfgRoutes)
	secrets, reason, err := c.brokerSecrets(ctx, routes)
	if err != nil {
		return reason, err
	}
	id := existing.ID
	if existing.Name == brokerSidecarName(target) && (!existing.Running || existing.Labels[brokerTargetIDLabelKey] != app.ID || existing.Labels[brokerConfigLabelKey] != cfg) {
		if err := c.removeContainers(ctx, []docker.ContainerState{existing}); err != nil {
			return "BrokerApplyFailed", fmt.Errorf("remove stale broker %q: %w", existing.Name, err)
		}
		c.forgetBrokerPush(id)
		id = ""
	}
	if id == "" {
		spec, err := brokerSidecarSpec(target, app.ID, image, port, cfgRoutes, cfg)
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

// brokerSecrets resolves each route's secret. An error names the secret, never its value.
func (c *Controller) brokerSecrets(ctx context.Context, routes []store.AppBroker) (map[string]string, string, error) {
	if c.secretResolver == nil {
		return nil, "BrokerSecretMissing", errors.New("no secret resolver is configured")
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

// pushBrokerSecrets writes the values into the broker's tmpfs, only when they changed since the last push.
func (c *Controller) pushBrokerSecrets(ctx context.Context, id string, secrets map[string]string) (string, error) {
	fp := c.brokerFingerprint(secrets)
	c.broker.mu.Lock()
	same := c.broker.pushed[id] == fp
	c.broker.mu.Unlock()
	if same {
		return "", nil
	}
	ar, ok := c.runtime.(docker.ArchiveRuntime)
	if !ok {
		return "BrokerApplyFailed", errors.New("this runtime cannot copy files into a container")
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: "broker/", Mode: 0o700, Uid: brokerRunAs, Gid: brokerRunAs})
	names := make([]string, 0, len(secrets))
	for n := range secrets {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		v := secrets[n]
		_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "broker/" + n, Mode: 0o400, Size: int64(len(v)), Uid: brokerRunAs, Gid: brokerRunAs})
		_, _ = tw.Write([]byte(v))
	}
	if err := tw.Close(); err != nil {
		return "BrokerApplyFailed", err
	}
	if err := ar.CopyToContainer(ctx, id, "/tmp", &buf, brokerSecretMaxBytes); err != nil {
		return "BrokerApplyFailed", errors.New("write broker credentials failed")
	}
	c.broker.mu.Lock()
	c.broker.pushed[id] = fp
	c.broker.mu.Unlock()
	return "", nil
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
