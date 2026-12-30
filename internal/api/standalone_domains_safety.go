package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/standalone"
	"github.com/glincker/levelrail/internal/store"
)

const statusPageHostLabel = "the status page"

// StandaloneSafety is what the API needs to refuse dangerous standalone targets.
type StandaloneSafety struct {
	// ControlPorts are this platform's own listeners on this server.
	ControlPorts []standalone.ControlPort
	// IngressPorts are the ports the embedded ingress listens on.
	IngressPorts []int
}

// WithStandaloneSafety sets the control and ingress ports standalone
// domain targets are checked against.
func WithStandaloneSafety(s StandaloneSafety) Option {
	return func(rt *Router) { rt.standaloneSafety = s }
}

func normalizeStandaloneDomain(raw string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
}

func validateStandaloneDomainName(domain string) string {
	if domain == "" {
		return "domain is required"
	}
	if _, err := spec.ValidateAppDomain(domain); err != nil {
		return "invalid domain: " + err.Error()
	}
	if !standalone.ValidHostname(strings.TrimPrefix(domain, "*.")) || !strings.Contains(domain, ".") {
		return fmt.Sprintf("invalid domain %q: use a full hostname such as tools.example.com", domain)
	}
	return ""
}

func standaloneConflictMessage(domain, owner string) string {
	return fmt.Sprintf("domain %q is already used by %s; remove it there first", domain, owner)
}

func describeOwner(canSee func(string) bool, owner string) string {
	if owner == store.StandaloneDomainOwner {
		return "another standalone domain"
	}
	return visibleAppLabel(canSee, owner, fmt.Sprintf("app %q", owner))
}

// standaloneDomainOwner describes whatever already serves domain, "" when free. An app or site canSee hides stays unnamed.
func (rt *Router) standaloneDomainOwner(ctx context.Context, domain string, canSee func(string) bool) string {
	if rows, err := rt.domains.ListServiceDomains(ctx); err == nil {
		for _, d := range rows {
			if strings.EqualFold(d.Domain, domain) {
				return describeOwner(canSee, d.ServiceName)
			}
		}
	}
	if sites, err := rt.staticSites.ListStaticSites(ctx); err == nil {
		for _, s := range sites {
			for _, d := range s.Domains {
				if strings.EqualFold(d, domain) {
					return visibleAppLabel(canSee, s.Name, fmt.Sprintf("static site %q", s.Name))
				}
			}
		}
	}
	if st := rt.standaloneStore(); st != nil {
		if _, err := st.GetStandaloneDomain(ctx, domain); err == nil {
			return "another standalone domain"
		}
	}
	if svcs, err := rt.apps.ListDesiredServices(ctx); err == nil {
		if app := automaticHostOwner(rt.servedResolvers(ctx), svcs, domain); app != "" {
			return visibleAppLabel(canSee, app, fmt.Sprintf("app %q (its automatic hostname)", app))
		}
	}
	return rt.platformDomainOwner(ctx, domain)
}

func (rt *Router) platformDomainOwner(ctx context.Context, domain string) string {
	owner, _ := rt.platformDomainOwnerStrict(ctx, domain)
	return owner
}

// platformDomainOwnerStrict is platformDomainOwner for claims: a settings read
// error is returned, so an unreadable setting refuses the claim instead of passing it.
func (rt *Router) platformDomainOwnerStrict(ctx context.Context, domain string) (string, error) {
	hosts, err := rt.platformHostSet(ctx)
	if err != nil {
		return "", err
	}
	return hosts[comparableHost(domain)], nil
}

// platformHostSet maps every host the platform serves itself to its owner
// label. Any read error fails, so callers that gate a claim refuse it.
func (rt *Router) platformHostSet(ctx context.Context) (map[string]string, error) {
	readErr := func(err error) bool { return err != nil && !errors.Is(err, sql.ErrNoRows) }
	hosts := map[string]string{}
	add := func(host, owner string) {
		if host = strings.ToLower(strings.TrimSpace(host)); host != "" {
			if _, seen := hosts[host]; !seen {
				hosts[host] = owner
			}
		}
	}
	if rt.ingressSettings != nil {
		s, err := rt.ingressSettings.GetIngressSettings(ctx)
		if readErr(err) {
			return nil, fmt.Errorf("read ingress settings: %w", err)
		}
		if err == nil {
			add(s.PrimaryDomain, "the dashboard (primary domain)")
		}
		// Old hosts still receive admin session cookies until the move is finished.
		previous, err := rt.ingressSettings.PreviousDashboardHosts(ctx)
		if readErr(err) {
			return nil, fmt.Errorf("read previous dashboard hosts: %w", err)
		}
		for _, h := range previous {
			add(comparableHost(h), "the dashboard (previous domain)")
		}
		saved, err := rt.ingressSettings.GetDashboardURL(ctx)
		if readErr(err) {
			return nil, fmt.Errorf("read dashboard url: %w", err)
		}
		add(urlHost(saved), "the dashboard (dashboard URL)")
	}
	if rt.registry != nil {
		s, err := rt.registry.GetRegistrySettings(ctx)
		if readErr(err) {
			return nil, fmt.Errorf("read registry settings: %w", err)
		}
		if err == nil && s.Enabled {
			add(s.Host, "the built-in registry")
		}
	}
	if rt.statusPage != nil {
		s, err := rt.statusPage.GetStatusPageSettings(ctx)
		if readErr(err) {
			return nil, fmt.Errorf("read status page settings: %w", err)
		}
		// Held even while unpublished: the host is already locked to public status routes.
		if err == nil {
			add(s.CustomDomain, statusPageHostLabel)
		}
	}
	if rt.models != nil {
		views, err := rt.models.List(ctx)
		if err != nil {
			return nil, fmt.Errorf("read AI models: %w", err)
		}
		for _, v := range views {
			host := v.Model.Domain
			if host == "" {
				if u, err := url.Parse(v.BaseURL); err == nil {
					host = u.Hostname()
				}
			}
			add(host, fmt.Sprintf("AI model %q", v.Model.Name))
		}
	}
	return hosts, nil
}

// refusePlatformDomains answers 409 when any domain is a host the platform
// serves itself; the ingress routes app claims first, so one would win.
func (rt *Router) refusePlatformDomains(w http.ResponseWriter, r *http.Request, domains []string) bool {
	for _, d := range domains {
		owner, err := rt.platformDomainOwnerStrict(r.Context(), d)
		if err != nil {
			rt.internalError(w, "api: check platform hosts failed", err, slog.String("domain", d))
			return false
		}
		if owner != "" {
			writeError(w, http.StatusConflict, standaloneConflictMessage(d, owner))
			return false
		}
	}
	return true
}

func (rt *Router) checkStandaloneConflict(w http.ResponseWriter, r *http.Request, domain string) bool {
	if owner := rt.standaloneDomainOwner(r.Context(), domain, rt.appCanSee(r)); owner != "" {
		writeError(w, http.StatusConflict, standaloneConflictMessage(domain, owner))
		return false
	}
	return true
}

// assessStandalone normalizes d's target and options in place. msg is the
// client-facing error, empty when the target is acceptable.
func (rt *Router) assessStandalone(r *http.Request, d *store.StandaloneDomain) (a standalone.Assessment, display, msg string) {
	ctx := r.Context()
	t, err := standalone.ParseTarget(d.Target)
	if err != nil {
		return a, "", strings.TrimPrefix(err.Error(), "standalone: invalid target: ")
	}
	opts, err := standalone.Options{
		UpstreamTLS: d.UpstreamTLS, TLSSkipVerify: d.TLSSkipVerify, TLSServerName: d.TLSServerName,
		HostHeader: d.HostHeader, WebSocket: d.WebSocket, DialTimeoutSeconds: d.DialTimeoutSeconds,
		ReadTimeoutSeconds: d.ReadTimeoutSeconds, StripPrefix: d.StripPrefix,
	}.Validate(t)
	if err != nil {
		return a, "", strings.TrimPrefix(err.Error(), "standalone: invalid target: ")
	}
	d.Target, d.TargetKind = t.String(), t.Kind
	d.UpstreamTLS, d.TLSSkipVerify, d.TLSServerName = opts.UpstreamTLS, opts.TLSSkipVerify, opts.TLSServerName
	d.HostHeader, d.DialTimeoutSeconds, d.ReadTimeoutSeconds, d.StripPrefix = opts.HostHeader, opts.DialTimeoutSeconds, opts.ReadTimeoutSeconds, opts.StripPrefix
	display = t.Display(opts.UpstreamTLS)
	if t.Kind == standalone.KindApp {
		denied, err := rt.firstDeniedRef(r, AbilityWrite, []resourceRef{appRef(t.App)})
		if err != nil {
			rt.logger.Warn("api: standalone target app authz failed", slog.String("app", t.App), slog.String("error", err.Error()))
		}
		if denied != nil || err != nil {
			return a, display, fmt.Sprintf("app %q does not exist", t.App)
		}
		if _, err := rt.apps.GetDesiredService(ctx, t.App); err != nil {
			if errors.Is(err, store.ErrServiceNotFound) {
				return a, display, fmt.Sprintf("app %q does not exist", t.App)
			}
			rt.logger.Warn("api: standalone target app lookup failed", slog.String("app", t.App), slog.String("error", err.Error()))
		}
	}
	a, err = standalone.Assess(ctx, t, standalone.Env{
		Resolver:     rt.resolverOrDefault(),
		ControlPorts: rt.standaloneSafety.ControlPorts,
		OwnAddresses: rt.serverPublicIPs(ctx),
		IngressPorts: rt.standaloneSafety.IngressPorts,
	})
	if err != nil {
		return a, display, strings.TrimPrefix(err.Error(), "standalone: ")
	}
	refused, err := rt.standaloneSkipsLoginGate(ctx, d.Domain, t, a.Dial)
	if err != nil {
		rt.logger.Warn("api: standalone login gate check failed", slog.String("domain", d.Domain), slog.String("error", err.Error()))
		return a, display, "could not check the target against login gated apps, try again"
	}
	if refused {
		return a, display, "this target reaches an app with a login gate, use app:NAME and add a sign-in to this domain"
	}
	return a, display, ""
}

// callerDisplayName is the audit name of whoever made r, "" when unknown.
func (rt *Router) callerDisplayName(r *http.Request) string {
	pt, id, _, err := rt.callerPrincipal(r)
	if err != nil || id == "" {
		return ""
	}
	return rt.auditActorName(r.Context(), auditActorType(pt), id, "")
}

func auditActorType(principalType string) string {
	if principalType == store.PrincipalTypeToken {
		return "token"
	}
	return auditActorSession
}

// recordStandaloneAudit writes a domain-scoped row so the domain's activity
// timeline shows who changed the proxy target.
func (rt *Router) recordStandaloneAudit(r *http.Request, action, domain string) {
	pt, actorID, _, err := rt.callerPrincipal(r)
	if err != nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: standalone audit id", slog.String("domain", domain), slog.String("error", err.Error()))
		return
	}
	at := auditActorType(pt)
	entry := store.AuditEntry{
		ID: id, ActorType: at, ActorID: actorID, ActorName: rt.auditActorName(r.Context(), at, actorID, ""),
		Ability: AbilityWriteSensitive, Method: r.Method, Path: "/api/v1/apps/" + standalone.Scope + "/domains/" + domain + "/target",
		StatusCode: http.StatusOK, RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")), Action: action,
	}
	if err := rt.auditLog.SaveAuditEntry(r.Context(), entry); err != nil {
		rt.logger.Warn("api: save standalone audit entry", slog.String("domain", domain), slog.String("error", err.Error()))
	}
}
