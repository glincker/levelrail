package api

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/eventhook"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	tlsRenewIdleWait     = time.Minute
	tlsRenewTestCooldown = time.Minute
)

type certRenewedStarter interface {
	CertRenewed(ctx context.Context, renewals ...pipeline.CertRenewal)
}

type certHostOwners interface {
	DomainAppOwnerOf(ctx context.Context, domain string) (string, bool, error)
	GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
}

type tlsRenewWebhook struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

type tlsRenewPipeline struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Owner   string   `json:"owner"`
	Enabled bool     `json:"enabled"`
	Hosts   []string `json:"hosts"`
}

type tlsRenewHooks struct {
	Webhooks  []tlsRenewWebhook  `json:"webhooks"`
	Pipelines []tlsRenewPipeline `json:"pipelines"`
}

type tlsRenewTestRequest struct {
	Host string `json:"host"`
}

type tlsRenewTestResponse struct {
	Host        string    `json:"host"`
	Source      string    `json:"source"`
	Fingerprint string    `json:"fingerprint"`
	NotAfter    time.Time `json:"not_after"`
}

// tlsRenewWatchers holds one watcher per router, so its lock covers every scan.
var tlsRenewWatchers sync.Map

// tlsRenewLifetimes holds the server lifetime context per router, so a forced-renew announcer ends on shutdown.
var tlsRenewLifetimes sync.Map

// tlsRenewTestCooldowns holds when each actor last sent a test event.
var tlsRenewTestCooldowns = &actorCooldown{last: map[string]time.Time{}}

type actorCooldown struct {
	mu   sync.Mutex
	last map[string]time.Time
}

// take reports how long key still has to wait, and starts a new window when it is zero.
func (c *actorCooldown) take(key string, window time.Duration, now time.Time) time.Duration { //nolint:unparam // the window is per caller; tests pass their own
	// ref: 277040bb584f
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, at := range c.last {
		if now.Sub(at) >= window {
			delete(c.last, k)
		}
	}
	if at, ok := c.last[key]; ok {
		return window - now.Sub(at)
	}
	c.last[key] = now
	return 0
}

func (rt *Router) registerTLSRenewHookRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/tls/renewal-hooks", rt.requireAbility(AbilityRoot, rt.handleListTLSRenewHooks))
	mux.HandleFunc("POST /api/v1/tls/renewal-hooks/test", rt.requireAbility(AbilityRoot, rt.handleTestTLSRenewHook))
}

func (rt *Router) certRenewalWatcher() (*alerting.CertRenewalWatcher, bool) {
	st, ok := rt.certs.(alerting.CertRenewalStore)
	if !ok {
		return nil, false
	}
	w := &alerting.CertRenewalWatcher{Store: st, Logger: rt.logger,
		IncludeInternal: func(ctx context.Context) bool {
			return rt.runtimeSettings.Bool(ctx, runtimesettings.KeyTLSRenewalWatchInternal)
		},
		PendingHosts: ingress.PendingForcedRenews,
		MaxEvents: func(ctx context.Context) int {
			return rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSRenewalWatchMaxEvents)
		},
	}
	if rt.domainTLSCert != nil {
		w.AppUpload = func(ctx context.Context, host string) (bool, error) {
			_, found, err := rt.domainTLSCert.GetDomainTLSCert(ctx, host)
			return found, err
		}
	}
	got, _ := tlsRenewWatchers.LoadOrStore(rt, w)
	return got.(*alerting.CertRenewalWatcher), true
}

// StartCertRenewalWatch emits cert.renewed when a certificate changes; an interval of 0 keeps it idle.
func (rt *Router) StartCertRenewalWatch(ctx context.Context) {
	w, ok := rt.certRenewalWatcher()
	if !ok {
		return
	}
	tlsRenewLifetimes.Store(rt, ctx)
	every := func(ctx context.Context) time.Duration {
		return time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSRenewalWatchIntervalSeconds)) * time.Second
	}
	footprint.AfterVar(ctx, 0, func(ctx context.Context) time.Duration {
		if d := every(ctx); d > 0 {
			return d
		}
		return tlsRenewIdleWait
	}, func(ctx context.Context) {
		if every(ctx) > 0 {
			rt.scanCertRenewals(ctx, w)
		}
	})
}

func (rt *Router) scanCertRenewals(ctx context.Context, w *alerting.CertRenewalWatcher) {
	events, err := w.Scan(ctx)
	if err != nil {
		rt.logger.Warn("api: certificate renewal scan failed", slog.String("error", err.Error()))
	}
	rt.publishCertRenewed(ctx, events, false)
	if len(events) > 0 {
		// The event is only a nudge: the check compares stored state, so a missed one is caught up later.
		go rt.checkMailCerts(ctx)
	}
}

// publishCertRenewed hands events to subscribed webhooks and pipelines.
func (rt *Router) publishCertRenewed(ctx context.Context, events []alerting.CertRenewedEvent, test bool) {
	runner, hasRunner := rt.pipelineRunner.(certRenewedStarter)
	renewals := make([]pipeline.CertRenewal, 0, len(events))
	for _, e := range events {
		if rt.eventWebhooks != nil {
			data := map[string]any{
				"host": e.Host, "source": e.Source, "old_fingerprint": e.OldFingerprint, "new_fingerprint": e.Fingerprint,
				"not_after": e.NotAfter.UTC().Format(time.RFC3339), "issuer": e.Issuer, "chain_pem": e.ChainPEM,
			}
			if test {
				data["test"] = true
			}
			rt.eventWebhooks.Emit(eventhook.Event{Type: alerting.CertRenewedEventType, Data: data})
		}
		if !hasRunner {
			continue
		}
		c := pipeline.CertRenewal{Host: e.Host, Source: e.Source, OldFingerprint: e.OldFingerprint, Fingerprint: e.Fingerprint,
			NotAfter: e.NotAfter, Issuer: e.Issuer, ChainPEM: e.ChainPEM, Test: test}
		c.App, c.ProjectID = rt.certHostOwner(ctx, e.Host)
		renewals = append(renewals, c)
	}
	if len(renewals) > 0 {
		runner.CertRenewed(ctx, renewals...)
	}
}

// certHostOwner returns the app serving host; only an existing app is trusted.
func (rt *Router) certHostOwner(ctx context.Context, host string) (app, projectID string) {
	db, ok := rt.certs.(certHostOwners)
	if !ok {
		return "", ""
	}
	name, _, err := db.DomainAppOwnerOf(ctx, host)
	if err != nil || name == "" {
		return "", ""
	}
	svc, err := db.GetDesiredService(ctx, name)
	if err != nil || svc == nil {
		return "", ""
	}
	return name, svc.ProjectID
}

// handleListTLSRenewHooks lists the webhooks and pipelines that run when a certificate renews.
func (rt *Router) handleListTLSRenewHooks(w http.ResponseWriter, r *http.Request) {
	out := tlsRenewHooks{Webhooks: []tlsRenewWebhook{}, Pipelines: []tlsRenewPipeline{}}
	if rt.eventWebhooks != nil {
		hooks, err := rt.eventWebhooks.List(r.Context())
		if err != nil {
			rt.internalError(w, "api: list renewal webhooks failed", err)
			return
		}
		for _, h := range hooks {
			if eventhook.Matches(h.Events, alerting.CertRenewedEventType) {
				out.Webhooks = append(out.Webhooks, tlsRenewWebhook{ID: h.ID, Name: h.Name, Enabled: h.Enabled})
			}
		}
	}
	if rt.pipelineStore != nil {
		pipes, err := rt.pipelineStore.ListPipelines(r.Context(), "")
		if err != nil {
			rt.internalError(w, "api: list renewal pipelines failed", err)
			return
		}
		for _, p := range pipes {
			def, issues := pipeline.Validate([]byte(p.YAML))
			if len(issues) > 0 || def.On.CertRenewed == nil {
				continue
			}
			out.Pipelines = append(out.Pipelines, tlsRenewPipeline{ID: p.ID, Name: p.Name, Owner: p.AppName,
				Enabled: p.Enabled, Hosts: append([]string{}, def.On.CertRenewed.Hosts...)})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// handleTestTLSRenewHook sends a test cert.renewed event for one host's current certificate.
func (rt *Router) handleTestTLSRenewHook(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[tlsRenewTestRequest](w, r, 4<<10)
	if !ok {
		return
	}
	host := strings.ToLower(strings.TrimSpace(req.Host))
	if host == "" {
		writeError(w, http.StatusBadRequest, "host is required")
		return
	}
	watcher, ok := rt.certRenewalWatcher()
	if !ok {
		writeError(w, http.StatusNotImplemented, "certificate storage is not available")
		return
	}
	e, found, err := watcher.Current(r.Context(), host)
	if err != nil {
		rt.internalError(w, "api: read certificate for renewal test failed", err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "no certificate is stored for this host")
		return
	}
	principalType, principalID, _, err := rt.callerPrincipal(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if wait := tlsRenewTestCooldowns.take(principalType+":"+principalID, tlsRenewTestCooldown, time.Now()); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait/time.Second)+1))
		writeError(w, http.StatusTooManyRequests, "a test event was just sent, try again in a minute")
		return
	}
	e.OldFingerprint = e.Fingerprint
	// The pipeline runs must outlive the request.
	rt.publishCertRenewed(context.WithoutCancel(r.Context()), []alerting.CertRenewedEvent{e}, true)
	writeJSON(w, http.StatusAccepted, tlsRenewTestResponse{Host: e.Host, Source: e.Source, Fingerprint: e.Fingerprint, NotAfter: e.NotAfter})
}
