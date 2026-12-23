package ingress

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log/slog"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

// WithPreviewGateRequired supplies the service names of previews whose policy demands a basic auth gate.
// A host of such a service without a gate row is never routed, so a gate that is late or failed leaves it closed.
func WithPreviewGateRequired(fn func(context.Context) ([]string, error)) Option {
	// ref: 120084e32f34
	return func(c *Controller) { c.previewGateRequired = fn }
}

type previewGateSet map[string]bool

func (c *Controller) previewGateSet(ctx context.Context) (previewGateSet, error) {
	if c.previewGateRequired == nil {
		return nil, nil
	}
	names, err := c.previewGateRequired(ctx)
	if err != nil || len(names) == 0 {
		return nil, err
	}
	set := make(previewGateSet, len(names))
	for _, n := range names {
		set[n] = true
	}
	return set, nil
}

// covers is an exact match: the supplier lists the preview and each service fanned out under it,
// so a plain app that merely shares a name prefix is never swept in.
func (s previewGateSet) covers(name string) bool {
	return s[name]
}

// gatedHostsOnly keeps the hosts that already have a gate row.
func gatedHostsOnly(hosts []string, auth map[string]store.DomainBasicAuth) []string {
	var out []string
	for _, h := range hosts {
		if _, ok := auth[h]; ok {
			out = append(out, h)
		}
	}
	return out
}

// previewGateStore is implemented by *store.DB; with a store that lacks it a missing gate stays missing and closed.
type previewGateStore interface {
	ListPreviewEnvironments(ctx context.Context) ([]store.PreviewEnvironment, error)
	ListBranchDeploys(ctx context.Context) ([]store.BranchDeploy, error)
	GetPreviewAppSettings(ctx context.Context, appName string) (store.PreviewAppSettings, error)
	DomainOwnerOf(ctx context.Context, domain string) (owner string, found bool, err error)
	GetDomainBasicAuth(ctx context.Context, domain string) (store.DomainBasicAuth, bool, error)
	SetDomainBasicAuth(ctx context.Context, domain, username string) error
}

// previewGateSecrets is implemented by *secrets.Manager.
type previewGateSecrets interface {
	Exists(ctx context.Context, serviceName, envKey string) (bool, error)
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	SetValueGuarded(ctx context.Context, serviceName, envKey, plaintext string, overwriteLocked bool) error
}

// previewGateTarget is one service or static site as the gate check sees it.
type previewGateTarget struct {
	name, appID string
	hosts       []string
	// fallback is set when a target without hosts would be routed on its fallback host.
	fallback bool
}

func previewGateTargets(services []store.DesiredService, sites []store.StaticSite, siteGates map[string]*ingress.BasicAuthAccount, envDomainSets map[string]map[string][]string) []previewGateTarget {
	out := make([]previewGateTarget, 0, len(services)+len(sites))
	for _, svc := range services {
		if store.IsCanaryService(svc.Name) {
			continue
		}
		out = append(out, previewGateTarget{name: svc.Name, appID: svc.AppID, hosts: routedDomains(svc, envDomainSets), fallback: ingress.ServesHTTP(svc)})
	}
	for _, site := range sites {
		// A site with its own password already protects its fallback host.
		out = append(out, previewGateTarget{name: site.Name, hosts: site.Domains, fallback: siteGates[site.Name] == nil})
	}
	return out
}

// ensurePreviewGates creates the gate of every covered preview host that has none, such as a preview deployed
// before the gate became the default, and adds it to auth. A host it cannot gate is left out, so it stays unrouted.
func (c *Controller) ensurePreviewGates(ctx context.Context, required previewGateSet, targets []previewGateTarget, auth map[string]store.DomainBasicAuth, fallbackDomain func(string) (string, bool)) {
	c.previewFallbackGates = map[string]string{}
	type missingGate struct {
		target   previewGateTarget
		host     string
		fallback bool
	}
	var missing []missingGate
	for _, t := range targets {
		if !required.covers(t.name) {
			continue
		}
		for _, h := range t.hosts {
			if _, ok := auth[h]; !ok {
				missing = append(missing, missingGate{target: t, host: h})
			}
		}
		if len(t.hosts) == 0 && t.fallback {
			h, ok := fallbackDomain(t.name)
			// A host with its own password keeps it.
			if _, gated := auth[h]; ok && !gated {
				missing = append(missing, missingGate{target: t, host: h, fallback: true})
			}
		}
	}
	if len(missing) == 0 {
		return
	}
	st, stOK := c.store.(previewGateStore)
	sec, secOK := c.basicAuthSecrets.(previewGateSecrets)
	if !stOK || !secOK {
		c.logger.WarnContext(ctx, "ingress: previews need a password but none can be created, not routed", slog.Int("hosts", len(missing)))
		return
	}
	apps, err := previewParentApps(ctx, st)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: preview gates could not be checked, ungated previews are not routed", slog.String("error", err.Error()))
		return
	}
	for _, m := range missing {
		app, ok := apps[m.target.name]
		if !ok {
			app, ok = apps[m.target.appID]
		}
		if !ok {
			continue
		}
		username, err := createPreviewGate(ctx, st, sec, app, m.target.name, m.host, m.fallback)
		if err != nil {
			c.logger.WarnContext(ctx, "ingress: preview gate could not be created, host not routed",
				slog.String("service", m.target.name), slog.String("domain", m.host), slog.String("error", err.Error()))
			c.issues.note(m.host, store.DomainCondBasicAuthUnresolved, store.DomainConditionDropped, "this preview needs a password that could not be created, so the domain is not routed rather than served unprotected")
			continue
		}
		if username == "" {
			continue
		}
		auth[m.host] = store.DomainBasicAuth{Domain: m.host, Username: username}
		if m.fallback {
			c.previewFallbackGates[m.host] = app
			continue
		}
		c.logger.InfoContext(ctx, "ingress: added the missing password gate to a preview",
			slog.String("service", m.target.name), slog.String("domain", m.host))
	}
}

// previewParentApps maps each preview and branch deploy app id to the app whose policy covers it.
func previewParentApps(ctx context.Context, st previewGateStore) (map[string]string, error) {
	previews, err := st.ListPreviewEnvironments(ctx)
	if err != nil {
		return nil, err
	}
	branches, err := st.ListBranchDeploys(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(previews)+len(branches))
	for _, p := range previews {
		out[p.PreviewAppID] = p.AppName
	}
	for _, b := range branches {
		out[b.DeployAppID] = b.AppName
	}
	return out, nil
}

// createPreviewGate gates one host with the app's preview password and returns the username, empty when the host
// must not be gated. A fallback host has no stored domain for a row, so the caller gates it for this pass only.
func createPreviewGate(ctx context.Context, st previewGateStore, sec previewGateSecrets, app, service, host string, fallback bool) (string, error) {
	// One lock from the policy read to the row write: a set, rotate, gate off or operator password cannot interleave.
	defer store.LockPreviewGate()()
	settings, err := st.GetPreviewAppSettings(ctx, app)
	if err != nil {
		return "", err
	}
	if !settings.GateBasicAuth {
		return "", nil
	}
	if settings.GateUsername == "" {
		return "", fmt.Errorf("no gate username is set for %q", app)
	}
	// Never put a preview password on a host that another resource owns.
	owner, found, err := st.DomainOwnerOf(ctx, host)
	if err != nil {
		return "", fmt.Errorf("check owner of %q: %w", host, err)
	}
	if fallback && found {
		return "", nil
	}
	if !fallback && (!found || owner != service) {
		return "", fmt.Errorf("%q is not owned by %q", host, service)
	}
	if !fallback {
		// A row set since this pass listed them keeps its own password.
		row, gated, err := st.GetDomainBasicAuth(ctx, host)
		if err != nil {
			return "", fmt.Errorf("read gate of %q: %w", host, err)
		}
		if gated {
			return row.Username, nil
		}
	}
	password, err := ensurePreviewPasswordLocked(ctx, sec, app)
	if err != nil || fallback {
		return settings.GateUsername, err
	}
	key := store.DomainBasicAuthSecretsKey(host)
	if err := sec.SetValue(ctx, key, store.PreviewGateCopyEnvKey, store.PreviewGateCopyByGate); err != nil {
		return "", fmt.Errorf("mark gate password: %w", err)
	}
	if err := sec.SetValue(ctx, key, store.DomainBasicAuthPasswordEnvKey, password); err != nil {
		return "", fmt.Errorf("store gate password: %w", err)
	}
	// The row goes last: it is what lets the host be routed.
	if err := st.SetDomainBasicAuth(ctx, host, settings.GateUsername); err != nil {
		return "", fmt.Errorf("enable gate: %w", err)
	}
	return settings.GateUsername, nil
}

// ensurePreviewPassword returns the app's preview password, generating one when none exists.
func ensurePreviewPassword(ctx context.Context, sec previewGateSecrets, app string) (string, error) {
	defer store.LockPreviewGate()()
	return ensurePreviewPasswordLocked(ctx, sec, app)
}

func ensurePreviewPasswordLocked(ctx context.Context, sec previewGateSecrets, app string) (string, error) {
	service := store.PreviewGateSecretsKey(app)
	exists, err := sec.Exists(ctx, service, store.PreviewGatePasswordEnvKey)
	if err != nil {
		return "", fmt.Errorf("check gate password: %w", err)
	}
	if exists {
		password, err := sec.Resolve(ctx, service, store.PreviewGatePasswordEnvKey)
		if err != nil {
			return "", fmt.Errorf("read gate password: %w", err)
		}
		if password == "" {
			return "", fmt.Errorf("the gate password of %q is empty", app)
		}
		return password, nil
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate gate password: %w", err)
	}
	password := base64.RawURLEncoding.EncodeToString(b)
	// Marker first: a crash between the writes leaves no password, so the next pass generates one again.
	if err := sec.SetValueGuarded(ctx, service, store.PreviewGateGeneratedEnvKey, "1", true); err != nil {
		return "", fmt.Errorf("mark generated gate password: %w", err)
	}
	if err := sec.SetValueGuarded(ctx, service, store.PreviewGatePasswordEnvKey, password, true); err != nil {
		return "", fmt.Errorf("store generated gate password: %w", err)
	}
	return password, nil
}
