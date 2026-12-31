package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envPreviewMemory    = "APP_PREVIEW_MEMORY"
	envPreviewCPU       = "APP_PREVIEW_CPU"
	envPreviewIdleSleep = "APP_PREVIEW_IDLE_SLEEP_MINUTES"

	defaultPreviewMemory    = "256Mi"
	defaultPreviewCPU       = 0.25
	defaultPreviewIdleSleep = 30

	previewGateSecretPrefix = "preview-gate/"
	previewGateSecretKey    = "password"
	// previewGateGeneratedKey holds "1" while the password is the generated one, "0" once an operator sets their own.
	previewGateGeneratedKey = "generated"
)

// previewResourceLimits is the memory and cpu ceiling for an app's previews:
// the app's own override, else the platform default (APP_PREVIEW_MEMORY,
// APP_PREVIEW_CPU), which is deliberately smaller than a production app.
func previewResourceLimits(s store.PreviewAppSettings) (memory string, cpu float64) {
	memory, cpu = s.MemoryLimit, s.CPULimit
	if memory == "" {
		memory = os.Getenv(envPreviewMemory)
	}
	if memory == "" {
		memory = defaultPreviewMemory
	}
	if cpu <= 0 {
		if v, err := strconv.ParseFloat(os.Getenv(envPreviewCPU), 64); err == nil && v > 0 {
			cpu = v
		} else {
			cpu = defaultPreviewCPU
		}
	}
	return memory, cpu
}

// previewIdleSleepMinutes is how long a preview may see no requests before it
// sleeps; 0 means never.
func previewIdleSleepMinutes(s store.PreviewAppSettings) int {
	if s.IdleSleepMinutes > 0 {
		return s.IdleSleepMinutes
	}
	if v, err := strconv.Atoi(os.Getenv(envPreviewIdleSleep)); err == nil && v >= 0 {
		if lo, _ := sleepIdleBounds(); v > 0 && v < lo {
			return lo
		}
		return v
	}
	return defaultPreviewIdleSleep
}

// previewMemoryBytes parses "256Mi" style sizes; 0 means unparseable.
func previewMemoryBytes(s string) int64 {
	s = strings.TrimSpace(s)
	units := []struct {
		suffix string
		mult   int64
	}{
		{"Ki", 1 << 10}, {"Mi", 1 << 20}, {"Gi", 1 << 30}, {"Ti", 1 << 40},
		{"K", 1000}, {"M", 1000 * 1000}, {"G", 1000 * 1000 * 1000},
		{"k", 1000}, {"m", 1000 * 1000}, {"g", 1000 * 1000 * 1000},
	}
	mult := int64(1)
	for _, u := range units {
		if strings.HasSuffix(s, u.suffix) {
			s, mult = strings.TrimSuffix(s, u.suffix), u.mult
			break
		}
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return int64(n * float64(mult))
}

// clampPreviewResources caps svc at the preview limits. A production limit
// that is already smaller is kept, so a preview never asks for more than the
// app does.
func clampPreviewResources(svc *spec.Service, memory string, cpu float64) {
	r := spec.Resources{}
	if svc.Resources != nil {
		r = *svc.Resources
	}
	limit := previewMemoryBytes(memory)
	cur := previewMemoryBytes(r.Memory)
	if r.Memory == "" || cur == 0 || (limit > 0 && cur > limit) {
		r.Memory = memory
		r.SwapMemory = ""
	}
	if r.CPU <= 0 || r.CPU > cpu {
		r.CPU = cpu
	}
	svc.Resources = &r
}

// dropDatabaseEnv removes database connection variables from env, plus the
// attachment variable production uses, so a preview starts with no route to
// production data unless a preview override adds one back.
func dropDatabaseEnv(env map[string]spec.EnvVar, attachmentVar string) map[string]spec.EnvVar {
	if len(env) == 0 {
		return env
	}
	out := make(map[string]spec.EnvVar, len(env))
	for k, v := range env {
		if v.From != "" || spec.IsDatabaseEnv(k, v.Value) || (attachmentVar != "" && k == attachmentVar) {
			continue
		}
		out[k] = v
	}
	return out
}

// dropSecretEnv removes every entry whose value comes from a secret store.
func dropSecretEnv(env map[string]spec.EnvVar) map[string]spec.EnvVar {
	out := make(map[string]spec.EnvVar, len(env))
	for k, v := range env {
		if v.Secret || v.Vault != nil || v.SecretRef != nil {
			continue
		}
		out[k] = v
	}
	return out
}

// previewInheritsEnv reports whether a preview built for this pull request
// may carry the app's environment at all. A fork never does unless the app
// opted in, since fork code is untrusted.
func previewInheritsEnv(fork bool, s store.PreviewAppSettings) bool {
	return !fork || s.AllowForkSecrets
}

// applyPreviewPolicy shapes svc for a preview: environment inheritance,
// database strategy and resource ceiling. Preview overrides are applied by
// the caller afterwards so they always win.
func applyPreviewPolicy(svc *spec.Service, vars previewEnvVars, attachmentVar string) {
	if !previewInheritsEnv(vars.Fork, vars.Policy) {
		svc.Env = nil
		svc.Labels = withLabel(svc.Labels, spec.NoSharedEnvLabel)
	} else if vars.Policy.DatabaseStrategy != store.PreviewDatabaseStrategyShared {
		// Organization and project env merge at container start, so the service itself carries the limit.
		svc.Labels = withLabel(svc.Labels, spec.NoSharedDatabaseEnvLabel)
		svc.Env = dropDatabaseEnv(svc.Env, attachmentVar)
	}
	if vars.NoSecrets {
		svc.Env = dropSecretEnv(svc.Env)
		svc.Labels = withLabel(svc.Labels, spec.NoSharedEnvLabel)
	}
	if vars.Fork {
		svc.Labels = withLabel(svc.Labels, forkSecuredLabel)
	}
	memory, cpu := previewResourceLimits(vars.Policy)
	clampPreviewResources(svc, memory, cpu)
}

// withLabel copies labels first: they may be the production app's own map.
func withLabel(labels map[string]string, key string) map[string]string {
	out := make(map[string]string, len(labels)+1)
	maps.Copy(out, labels)
	out[key] = "true"
	return out
}

// previewHost is the hostname a preview is served on. Under the apps base
// domain it is one label (<app>-pr-<n>.<base>) so the base domain's wildcard
// record covers it; otherwise it falls back to pr-<n>.<app>.<primary domain>.
func (rt *Router) previewHost(ctx context.Context, appName string, prNumber int) string {
	h, _ := rt.previewHostFor(ctx, appName, prNumber, "")
	return h
}

// previewHostFor honours the app's host template when one is saved and its
// domain is still one of the app's own; any mismatch falls back to the default host.
// An error means the preview domain is on but no free name could be assigned: the preview fails.
func (rt *Router) previewHostFor(ctx context.Context, appName string, prNumber int, branch string) (string, error) {
	if h := rt.templatedPreviewHost(ctx, appName, prNumber, branch); h != "" {
		return h, nil
	}
	if h, ok, err := rt.previewDomainHost(ctx, appName, prNumber, branch); err != nil {
		return "", err
	} else if ok {
		return h, nil
	}
	if base := rt.appsBaseDomain(ctx); base != "" {
		return appBaseHost(previewAppName(appName, prNumber), base), nil
	}
	settings, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		rt.logger.Error("api: preview domain: load ingress settings failed", slog.String("error", err.Error()))
		return "", nil
	}
	if settings.PrimaryDomain == "" {
		return "", nil
	}
	return fmt.Sprintf("pr-%d.%s.%s", prNumber, ingress.SanitizeDNSLabel(appName), settings.PrimaryDomain), nil
}

// previewDNS writes the record for a preview host when automatic DNS applies:
// skipped under a wildcard-covered base domain or when automation is off. The
// outcome is returned for the log; DNS is never a deploy failure.
func (rt *Router) previewDNS(ctx context.Context, previewName, host string) domainDNSResult {
	if host == "" {
		return domainDNSResult{DNS: dnsResultSkipped}
	}
	policy := rt.effectiveAutomation(ctx, nil, nil)
	base := rt.appsBaseDomain(ctx)
	// Skip only when the wildcard record is confirmed present, otherwise the preview would not resolve.
	if pd := rt.previewDomainSetting(ctx); pd != "" && pd != base && oneLabelUnder(host, pd) {
		if _, ok := rt.previewWildcardRecord(ctx, pd); ok {
			return domainDNSResult{Domain: host, DNS: dnsResultSkipped, Message: "covered by the wildcard record for the preview domain"}
		}
	}
	oneLabelUnderBase := base != "" && strings.HasSuffix(host, "."+base) && strings.Count(host, ".") == strings.Count(base, ".")+1
	if oneLabelUnderBase && policy.WildcardForBaseDomain {
		return domainDNSResult{Domain: host, DNS: dnsResultSkipped, Message: "covered by the wildcard record for the apps base domain"}
	}
	if !policy.AutoDNS {
		return domainDNSResult{Domain: host, DNS: dnsResultSkipped, Message: "automatic DNS is off"}
	}
	res, _ := rt.applyDomainDNS(ctx, nil, previewName, host, dnsOpts{Mode: dnsModeAuto, CanWrite: true})
	return res
}

// removePreviewDNS deletes the DNS records created for the preview's domain
// and reports a failure when any tracked record is still present afterwards.
func (rt *Router) removePreviewDNS(ctx context.Context, preview store.PreviewEnvironment) []string {
	if preview.Domain == "" {
		return nil
	}
	rt.removeManagedDNS(ctx, nil, preview.PreviewAppID, preview.Domain)
	ms := rt.managedDNS()
	if ms == nil {
		return nil
	}
	left, err := ms.ListManagedDNSRecords(ctx, preview.Domain)
	if err != nil {
		rt.logger.Error("api: preview teardown: check dns records failed", slog.String("error", err.Error()), slog.String("domain", preview.Domain))
		return []string{"dns:" + preview.Domain}
	}
	if len(left) > 0 {
		return []string{"dns:" + preview.Domain}
	}
	return nil
}

// secureReachablePreview applies the exposure policy to a deployed preview
// domain: hidden from search engines unless the app allows indexing, and
// behind basic auth when the app's gate is on.
func (rt *Router) secureReachablePreview(ctx context.Context, appName, domain string, s store.PreviewAppSettings) (notes []string, err error) {
	if domain == "" {
		return nil, nil
	}
	if err := rt.domainSearchVisibility.SetDomainHidden(ctx, domain, !s.AllowIndexing); err != nil {
		rt.logger.Error("api: preview search visibility failed", slog.String("error", err.Error()), slog.String("domain", domain))
		notes = append(notes, "could not hide the preview from search engines")
	}
	if !s.GateBasicAuth {
		return notes, nil
	}
	if gateErr := rt.gatePreviewDomain(ctx, appName, domain, s); gateErr != nil {
		rt.logger.Error("api: preview basic auth gate failed", slog.String("error", gateErr.Error()), slog.String("domain", domain))
		// Fail closed: an ungated preview must never stay reachable.
		return notes, errPreviewGateNotApplied
	}
	return notes, nil
}

var errPreviewGateNotApplied = errors.New("preview gate could not be applied")

func (rt *Router) gatePreviewDomain(ctx context.Context, appName, domain string, s store.PreviewAppSettings) error {
	if rt.secrets == nil || rt.domainBasicAuthSecrets == nil || rt.domainBasicAuth == nil {
		return fmt.Errorf("basic auth needs a master key on this control plane")
	}
	if s.GateUsername == "" {
		return fmt.Errorf("no gate username is set for %q", appName)
	}
	// Held across read and copy, so a concurrent set or rotate cannot be overwritten with the old password.
	defer store.LockPreviewGate()()
	password, err := rt.ensurePreviewGatePasswordLocked(ctx, appName)
	if err != nil {
		return err
	}
	_, gated, err := rt.domainBasicAuth.GetDomainBasicAuth(ctx, domain)
	if err != nil {
		return fmt.Errorf("read gate: %w", err)
	}
	if gated {
		managed, exists, err := rt.previewGateCopyLocked(ctx, domain, password)
		if err != nil {
			return fmt.Errorf("read gate password: %w", err)
		}
		// The host already sits behind a password of its own, which a redeploy never replaces.
		if exists && !managed {
			return nil
		}
	}
	if err := rt.writePreviewGateCopyLocked(ctx, domain, password); err != nil {
		return fmt.Errorf("store gate password: %w", err)
	}
	if err := rt.domainBasicAuth.SetDomainBasicAuth(ctx, domain, s.GateUsername); err != nil {
		return fmt.Errorf("enable gate: %w", err)
	}
	return nil
}

// ensurePreviewGatePassword returns the app's gate password, generating and
// storing a random one the first time none exists so the default gate works
// without setup. It never logs or returns the value anywhere but to its caller.
func (rt *Router) ensurePreviewGatePassword(ctx context.Context, appName string) (string, error) {
	defer store.LockPreviewGate()()
	return rt.ensurePreviewGatePasswordLocked(ctx, appName)
}

func (rt *Router) ensurePreviewGatePasswordLocked(ctx context.Context, appName string) (string, error) {
	service := previewGateSecretPrefix + appName
	exists, err := rt.secrets.Exists(ctx, service, previewGateSecretKey)
	if err != nil {
		return "", fmt.Errorf("check gate password for %q: %w", appName, err)
	}
	if exists {
		password, err := rt.secrets.Resolve(ctx, service, previewGateSecretKey)
		if err != nil || password == "" {
			return "", fmt.Errorf("no gate password is set for %q", appName)
		}
		// A password without a marker is never revealed, so a half finished write cannot hide it forever.
		if marked, merr := rt.secrets.Exists(ctx, service, previewGateGeneratedKey); merr == nil && !marked {
			if err := rt.secrets.SetValueGuarded(ctx, service, previewGateGeneratedKey, "0", true); err != nil {
				return "", fmt.Errorf("repair gate password marker: %w", err)
			}
		}
		return password, nil
	}
	password, err := randomPreviewGatePassword()
	if err != nil {
		return "", fmt.Errorf("generate gate password: %w", err)
	}
	// Marker first: a crash between the two writes leaves a marker with no password, which the next call regenerates.
	if err := rt.secrets.SetValueGuarded(ctx, service, previewGateGeneratedKey, "1", true); err != nil {
		return "", fmt.Errorf("mark generated gate password: %w", err)
	}
	if err := rt.secrets.SetValueGuarded(ctx, service, previewGateSecretKey, password, true); err != nil {
		return "", fmt.Errorf("store generated gate password: %w", err)
	}
	return password, nil
}

// setOperatorPreviewGatePassword stores an operator's own password, never revealable,
// and pushes it to every host the preview gate manages for the app.
func (rt *Router) setOperatorPreviewGatePassword(ctx context.Context, appName, password string) (gateResync, error) {
	res, err := rt.storeOperatorPreviewGatePassword(ctx, appName, password)
	rt.applyAccessChange(ctx, res.updated...)
	return res, previewResyncErr(res, err)
}

// resyncPreviewGateUsername pushes a changed gate username to the managed hosts.
func (rt *Router) resyncPreviewGateUsername(ctx context.Context, appName string) (gateResync, error) {
	res, err := func() (gateResync, error) {
		defer store.LockPreviewGate()()
		password, err := rt.currentPreviewGatePasswordLocked(ctx, appName)
		if err != nil || password == "" {
			return gateResync{}, err
		}
		return rt.resyncGatedPreviewsLocked(ctx, appName, password, password)
	}()
	rt.applyAccessChange(ctx, res.updated...)
	return res, previewResyncErr(res, err)
}

func previewResyncErr(res gateResync, err error) error {
	if err == nil && len(res.failed) > 0 {
		return fmt.Errorf("%w: %s", errPreviewGateNotResynced, strings.Join(res.failed, ", "))
	}
	return err
}

var errPreviewGateNotResynced = errors.New("policy saved, but these previews were not updated, save it again")

func (rt *Router) storeOperatorPreviewGatePassword(ctx context.Context, appName, password string) (gateResync, error) {
	defer store.LockPreviewGate()()
	service := previewGateSecretPrefix + appName
	old, err := rt.currentPreviewGatePasswordLocked(ctx, appName)
	if err != nil {
		return gateResync{}, err
	}
	if err := rt.markPreviewGateCopiesLocked(ctx, appName, old); err != nil {
		return gateResync{}, err
	}
	// Marker first so a crash in between never leaves an operator password marked as generated.
	if err := rt.secrets.SetValueGuarded(ctx, service, previewGateGeneratedKey, "0", true); err != nil {
		return gateResync{}, fmt.Errorf("clear generated gate marker: %w", err)
	}
	if err := rt.secrets.SetValueGuarded(ctx, service, previewGateSecretKey, password, true); err != nil {
		return gateResync{}, fmt.Errorf("save gate password: %w", err)
	}
	return rt.resyncGatedPreviewsLocked(ctx, appName, old, password)
}

// randomPreviewGatePassword is 32 random bytes as 43 URL safe characters.
func randomPreviewGatePassword() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// sleepIdlePreview enables sleep-when-idle on every service of a preview.
func (rt *Router) sleepIdlePreview(ctx context.Context, previewName string, s store.PreviewAppSettings) {
	minutes := previewIdleSleepMinutes(s)
	if minutes <= 0 || rt.appSleep == nil {
		return
	}
	names := []string{previewName}
	if app, err := rt.appGroups.GetAppByName(ctx, previewName); err == nil {
		if svcs, lerr := rt.appGroups.ListServicesByApp(ctx, app.ID); lerr == nil && len(svcs) > 0 {
			names = names[:0]
			for _, svc := range svcs {
				names = append(names, svc.Name)
			}
		}
	}
	now := time.Now().UTC()
	for _, n := range names {
		if err := rt.appSleep.SetAppSleepIdle(ctx, n, minutes, now); err != nil {
			rt.logger.Warn("api: preview idle sleep failed", slog.String("error", err.Error()), slog.String("preview_app", n))
		}
	}
}
