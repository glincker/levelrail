package api

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/loadcheck"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	auditActionLoadCheckStart  = "apps.load_check.start"
	auditActionLoadCheckCancel = "apps.load_check.cancel"
	loadCheckProbeTimeout      = 3 * time.Second
	// loadCheckRecheck bounds how long a run outlives a new protection or a revoked caller.
	loadCheckRecheck = time.Second
)

// One manager per process: one run at a time on this server.
var loadChecks = loadcheck.NewManager()

type appLoadCheckRequest struct {
	Domain  string `json:"domain"`
	Confirm bool   `json:"confirm"`
}

type appLoadCheckResource struct {
	State           string            `json:"state"`
	ID              string            `json:"id,omitempty"`
	URL             string            `json:"url,omitempty"`
	StartedAt       *time.Time        `json:"started_at,omitempty"`
	RatePerSecond   int               `json:"rate_per_second"`
	Concurrency     int               `json:"concurrency"`
	DurationSeconds int               `json:"duration_seconds"`
	Result          *loadcheck.Result `json:"result,omitempty"`
}

func loadCheckResource(state string, limits loadcheck.Limits) appLoadCheckResource {
	// ref: fb5696427b86
	return appLoadCheckResource{
		State: state, RatePerSecond: limits.Rate, Concurrency: limits.Concurrency,
		DurationSeconds: int(limits.Duration / time.Second),
	}
}

func loadCheckStatusResource(st loadcheck.Status) appLoadCheckResource {
	out := loadCheckResource(st.State, st.Limits)
	out.ID, out.URL, out.StartedAt, out.Result = st.ID, st.URL, &st.StartedAt, st.Result
	return out
}

func (rt *Router) loadCheckLimits(ctx context.Context) loadcheck.Limits {
	return loadcheck.Limits{
		Rate:        rt.runtimeSettings.Limit(ctx, runtimesettings.KeyLoadCheckRate),
		Concurrency: rt.runtimeSettings.Limit(ctx, runtimesettings.KeyLoadCheckConcurrency),
		Duration:    time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyLoadCheckDuration)) * time.Second,
	}.Clamp()
}

// loadCheckDomain picks one of the app's own domains; wanted never adds a new one.
func loadCheckDomain(domains []string, wanted string) string {
	usable := slices.DeleteFunc(slices.Clone(domains), func(d string) bool {
		return d == "" || strings.ContainsAny(d, "*/:@?# ")
	})
	if wanted == "" {
		if len(usable) == 0 {
			return ""
		}
		return usable[0]
	}
	if i := slices.IndexFunc(usable, func(d string) bool { return strings.EqualFold(d, wanted) }); i >= 0 {
		return usable[i]
	}
	return ""
}

func (rt *Router) ownIngressAddr(listen string, bound int) string {
	host, _ := concreteListenHost(listen)
	if host == "" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, strconv.Itoa(bound))
}

// loadCheckTarget is the domain on this server's own ingress: HTTPS, or HTTP when HTTPS does not answer
// and HTTP does not redirect. ok is false when the ingress is not bound or nothing answers.
func (rt *Router) loadCheckTarget(ctx context.Context, domain string) (loadcheck.Target, bool) {
	var httpPort, httpsPort int
	if rt.ingressBoundPorts != nil {
		httpPort, httpsPort = rt.ingressBoundPorts()
	}
	secure := loadcheck.Target{Scheme: "https", Domain: domain, DialAddr: rt.ownIngressAddr(rt.ingressHTTPSListenAddr, httpsPort)}
	if httpsPort > 0 {
		if probeLoadTarget(ctx, secure) != 0 {
			return secure, true
		}
		if trusted, ok := rt.withInternalCA(ctx, secure); ok && probeLoadTarget(ctx, trusted) != 0 {
			return trusted, true
		}
	}
	if httpPort <= 0 {
		return loadcheck.Target{}, false
	}
	plain := loadcheck.Target{Scheme: "http", Domain: domain, DialAddr: rt.ownIngressAddr(rt.ingressHTTPListenAddr(), httpPort)}
	status := probeLoadTarget(ctx, plain)
	return plain, status != 0 && (status < 300 || status >= 400)
}

// withInternalCA makes t verify against this server's own internal CA root and nothing else.
func (rt *Router) withInternalCA(ctx context.Context, t loadcheck.Target) (loadcheck.Target, bool) {
	ca, err := rt.readInternalCA(ctx)
	if err != nil {
		if !errors.Is(err, errNoInternalCA) && !errors.Is(err, errNoCertStorage) {
			rt.logger.Warn("api: load check: read internal ca failed", slog.String("error", err.Error()))
		}
		return t, false
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(ca.PEM)) {
		return t, false
	}
	t.RootCAs = pool
	return t, true
}

// probeLoadTarget returns the status of one request, 0 when nothing answered.
func probeLoadTarget(ctx context.Context, t loadcheck.Target) int {
	ctx, cancel := context.WithTimeout(ctx, loadCheckProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, t.URL(), nil)
	if err != nil {
		return 0
	}
	client := loadcheck.NewClient(t)
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return 0
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// loadCheckProtected says why the app needs confirm, or "". A failed lookup is an error, never "not protected".
func (rt *Router) loadCheckProtected(ctx context.Context, svc *store.DesiredService) (string, error) {
	p, err := rt.appLock(ctx, svc.Name)
	if err != nil {
		return "", fmt.Errorf("check app protection: %w", err)
	}
	if p != nil {
		return "the app is protected", nil
	}
	if svc.EnvironmentID == "" {
		return "", nil
	}
	if rt.environments == nil {
		return "", errors.New("check environment protection: not configured")
	}
	env, err := rt.environments.GetEnvironment(ctx, svc.EnvironmentID)
	if err != nil {
		return "", fmt.Errorf("check environment protection: %w", err)
	}
	if env.Protected {
		return "the app is in a protected environment", nil
	}
	return "", nil
}

// loadCheckStill reports whether a running check may continue: its starter is still live and the app
// was not protected after an unconfirmed start. Any failed lookup stops it.
func (rt *Router) loadCheckStill(ctx context.Context, app, incarnation, principalType, principalID string, unprotected bool) func() bool {
	var checked time.Time
	allowed := func() bool {
		var live bool
		if principalType == store.PrincipalTypeToken {
			_, _, live = rt.tokenStillActive(ctx, principalID)
		} else {
			_, live = rt.userStillActive(ctx, principalID)
		}
		if !live {
			return false
		}
		svc, err := rt.apps.GetDesiredService(ctx, app)
		if err != nil || svc.Incarnation != incarnation {
			return false
		}
		if !unprotected {
			return true
		}
		why, err := rt.loadCheckProtected(ctx, svc)
		return err == nil && why == ""
	}
	last := true
	return func() bool {
		// Asked before every request, so the store is read once per interval; a stop is final.
		if last && time.Since(checked) >= loadCheckRecheck {
			checked, last = time.Now(), allowed()
		}
		return last
	}
}

// handleStartAppLoadCheck handles POST /api/v1/apps/{name}/load-check.
func (rt *Router) handleStartAppLoadCheck(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[appLoadCheckRequest](w, r, 1<<12, decodeAllowEmpty())
	if !ok {
		return
	}
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: load check: load app failed", err, slog.String("name", name))
		return
	}
	why, err := rt.loadCheckProtected(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: load check: protection check failed", err, slog.String("name", name))
		return
	}
	if why != "" && !req.Confirm {
		writeCodedError(w, http.StatusConflict, "confirm_required", why+"; send confirm to check it anyway")
		return
	}
	domain := loadCheckDomain(svc.Domains, req.Domain)
	if domain == "" {
		writeCodedError(w, http.StatusConflict, "no_domain", "the app has no such domain; a load check only reaches one of the app's own domains")
		return
	}
	if rt.domainClientCerts != nil {
		_, required, err := rt.domainClientCerts.GetDomainClientCert(r.Context(), strings.ToLower(domain))
		if err != nil {
			rt.internalError(w, "api: load check: client certificate lookup failed", err, slog.String("name", name))
			return
		}
		if required {
			writeCodedError(w, http.StatusConflict, "client_cert_required", "this domain requires a client certificate, which a load check does not have, so nothing was sent")
			return
		}
	}
	// "/" can be forwarded to another app or fall to a wildcard, so the live route must be this app's.
	routedHere := func() bool {
		app, known := ingress.RootOwner(domain)
		return known && app == name
	}
	if !routedHere() {
		writeCodedError(w, http.StatusConflict, "not_routed_to_app",
			"the ingress does not currently send this domain's / to the app; check it is running and no forwarder takes /")
		return
	}
	principalType, principalID, _, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: load check: resolve caller failed", err, slog.String("name", name))
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.internalError(w, "api: load check: new id failed", err, slog.String("name", name))
		return
	}
	slot, err := loadChecks.Reserve(name)
	if errors.Is(err, loadcheck.ErrBusy) {
		writeCodedError(w, http.StatusConflict, "load_check_busy", "another load check is running on this server; wait for it or cancel it")
		return
	}
	if err != nil {
		rt.internalError(w, "api: load check: start failed", err, slog.String("name", name))
		return
	}
	defer slot.Release()
	target, ok := rt.loadCheckTarget(r.Context(), domain)
	if !ok {
		writeCodedError(w, http.StatusConflict, "ingress_unavailable", "this server's ingress is not answering, so nothing was sent")
		return
	}
	mayRun := rt.loadCheckStill(context.WithoutCancel(r.Context()), name, svc.Incarnation, principalType, principalID, why == "")
	target.Still = func() bool { return routedHere() && mayRun() }
	st := slot.Start(id, svc.Incarnation, loadcheck.NewClient(target), target, rt.loadCheckLimits(r.Context()))
	rt.auditLoadCheck(r, auditActionLoadCheckStart, http.StatusAccepted, map[string]string{
		"app": name, "url": st.URL, "run": st.ID,
		"rate": strconv.Itoa(st.Limits.Rate), "concurrency": strconv.Itoa(st.Limits.Concurrency),
		"seconds": strconv.Itoa(int(st.Limits.Duration / time.Second)),
	})
	writeJSON(w, http.StatusAccepted, loadCheckStatusResource(st))
}

// handleGetAppLoadCheck handles GET /api/v1/apps/{name}/load-check.
func (rt *Router) handleGetAppLoadCheck(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	st, ok := loadChecks.Get(name)
	if ok {
		svc, err := rt.apps.GetDesiredService(r.Context(), name)
		if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
			rt.internalError(w, "api: load check: load app failed", err, slog.String("name", name))
			return
		}
		// A run of an earlier app of this name, or of a domain the app gave up, is cancelled and forgotten.
		if err != nil || svc.Incarnation != st.Owner || loadCheckDomain(svc.Domains, st.Domain) == "" {
			loadChecks.Drop(name)
			ok = false
		}
	}
	if !ok {
		writeJSON(w, http.StatusOK, loadCheckResource("none", rt.loadCheckLimits(r.Context())))
		return
	}
	writeJSON(w, http.StatusOK, loadCheckStatusResource(st))
}

// handleCancelAppLoadCheck handles POST /api/v1/apps/{name}/load-check/cancel.
func (rt *Router) handleCancelAppLoadCheck(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !loadChecks.Cancel(name) {
		writeCodedError(w, http.StatusConflict, "not_running", "no load check is running for this app")
		return
	}
	rt.auditLoadCheck(r, auditActionLoadCheckCancel, http.StatusNoContent, map[string]string{"app": name})
	w.WriteHeader(http.StatusNoContent)
}

func (rt *Router) auditLoadCheck(r *http.Request, action string, status int, fields map[string]string) {
	if rt.auditLog == nil {
		return
	}
	detail, err := json.Marshal(fields)
	if err != nil {
		rt.logger.Warn("api: load check audit detail failed", slog.String("error", err.Error()))
		return
	}
	a := rt.accessActor(r)
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: load check audit id failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityWrite, Method: r.Method, Path: r.URL.Path, StatusCode: status,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")), Action: action, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: load check audit save failed", slog.String("error", err.Error()))
	}
}
