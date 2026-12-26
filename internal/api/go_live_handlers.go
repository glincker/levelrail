package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dnsrecords"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/standalone"
	"github.com/glincker/levelrail/internal/store"
	"github.com/libdns/libdns"
)

const (
	goLiveBodyLimit        = 16 << 10
	defaultAutomationRuns  = 20
	maxAutomationRuns      = 100
	goLivePlanDomainsLimit = 20
)

type automationRunStore interface {
	GetDomainAutomationRun(ctx context.Context, id string) (store.DomainAutomationRun, error)
	ListDomainAutomationRuns(ctx context.Context, limit int) ([]store.DomainAutomationRun, error)
	ListDomainAutomationRunsForDomain(ctx context.Context, domain string, limit int) ([]store.DomainAutomationRun, error)
	MarkDomainAutomationRunUndone(ctx context.Context, id string, at time.Time) error
}

func (rt *Router) automationRuns() automationRunStore {
	s, _ := rt.apps.(automationRunStore)
	return s
}

func (rt *Router) loadGoLiveApp(w http.ResponseWriter, r *http.Request) (string, bool) {
	name := r.PathValue("name")
	if err := rt.domainScopeExists(r.Context(), name); err != nil {
		if errors.Is(err, store.ErrServiceNotFound) {
			writeError(w, http.StatusNotFound, "app not found")
			return "", false
		}
		rt.internalError(w, "api: go-live: load app failed", err, slog.String("name", name))
		return "", false
	}
	return name, true
}

func decodeGoLiveRequest(w http.ResponseWriter, r *http.Request) (goLiveRequest, bool) {
	var req goLiveRequest
	if r.ContentLength == 0 {
		return req, true
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, goLiveBodyLimit)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return req, false
	}
	if req.Automation != nil {
		if msg := req.Automation.validate(); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return req, false
		}
	}
	switch req.DNS {
	case "", dnsModeAuto, dnsModeOff, dnsModePreview:
	default:
		writeError(w, http.StatusBadRequest, "dns must be auto, off or preview")
		return req, false
	}
	return req, true
}

// handleGoLiveStatus handles GET .../domains/{domain}/go-live: the poll
// friendly current state, never a write, bounded by goLiveStatusBudget.
func (rt *Router) handleGoLiveStatus(w http.ResponseWriter, r *http.Request) {
	name, ok := rt.loadGoLiveApp(w, r)
	if !ok {
		return
	}
	domain := strings.ToLower(strings.TrimSpace(r.PathValue("domain")))
	owns, err := rt.appOwnsDomain(r.Context(), name, domain)
	if err != nil {
		rt.internalError(w, "api: go-live status: ownership check failed", err)
		return
	}
	if !owns {
		writeError(w, http.StatusNotFound, "domain is not one of this app's domains")
		return
	}
	policy := rt.effectiveAutomation(r.Context(), r, nil)
	writeJSON(w, http.StatusOK, rt.goLive(r.Context(), r, name, domain, policy, goLiveRequest{}, goLiveModeStatus))
}

// handleGoLiveRun handles POST .../domains/{domain}/go-live (root): attaches
// the domain when needed, then runs the automation and one verification pass.
func (rt *Router) handleGoLiveRun(w http.ResponseWriter, r *http.Request) {
	name, ok := rt.loadGoLiveApp(w, r)
	if !ok {
		return
	}
	domain, derr := spec.ValidateAppDomain(strings.TrimSpace(r.PathValue("domain")))
	if derr != nil {
		writeError(w, http.StatusBadRequest, "invalid domain")
		return
	}
	req, ok := decodeGoLiveRequest(w, r)
	if !ok || !requireGoLivePlanHash(w, req.PlanHash) {
		return
	}
	if req.PlanHash != "" {
		planned := rt.goLive(r.Context(), r, name, domain, rt.effectiveAutomation(r.Context(), r, req.Automation), goLiveRequest{}, goLiveModePlan)
		if goLivePlanHash(planned) != req.PlanHash {
			writeError(w, http.StatusConflict, "the plan changed since you reviewed it, review it again")
			return
		}
	}
	var undo []undoAction
	owns, err := rt.appOwnsDomain(r.Context(), name, domain)
	if err != nil {
		rt.internalError(w, "api: go-live: ownership check failed", err)
		return
	}
	if !owns && name == standalone.Scope {
		writeError(w, http.StatusNotFound, "add the standalone domain first, then run go-live for it")
		return
	}
	if !owns {
		if rt.refuseIfProtected(w, r, name) {
			return
		}
		if !rt.refuseGuardedLANNames(w, r, name, []string{domain}) {
			return
		}
		editor, ok := rt.apps.(serviceDomainsEditor)
		if !ok {
			writeError(w, http.StatusNotImplemented, "editing domains is not supported by this store")
			return
		}
		_, _, err := editor.EditServiceDomains(r.Context(), name, func(cur []string) ([]string, error) {
			return applyDomainEdit(cur, []string{domain}, nil)
		})
		var taken *store.ErrDomainTaken
		switch {
		case errors.As(err, &taken):
			writeError(w, http.StatusConflict, taken.Error())
			return
		case err != nil:
			rt.internalError(w, "api: go-live: attach domain failed", err)
			return
		}
		undo = append(undo, undoAction{Kind: undoKindAppDomain, App: name, Domain: domain})
		rt.nudgeReconciler()
	}
	policy := rt.effectiveAutomation(r.Context(), r, req.Automation)
	res := rt.goLive(r.Context(), r, name, domain, policy, req, goLiveModeApply)
	res.undo = append(undo, res.undo...)
	res.Undoable = len(res.undo) > 0
	rt.recordGoLiveRun(r.Context(), &res)
	writeJSON(w, http.StatusOK, res)
}

// requireGoLivePlanHash refuses an unpinned run. CLIs up to 2.1.0 send none, so the message says what to do.
func requireGoLivePlanHash(w http.ResponseWriter, hash string) bool {
	if hash == "" {
		writeCodedError(w, http.StatusBadRequest, "plan_hash_required", "plan_hash is required: update the levelrail CLI to apply this change, or use the dashboard")
		return false
	}
	return true
}

// goLivePlanHash fingerprints the planned records and what they replace, order independent.
func goLivePlanHash(res goLiveResult) string {
	lines := make([]string, 0, len(res.DNS))
	for _, d := range res.DNS {
		if d.Record == nil {
			continue
		}
		action := d.Planned
		if action == "" {
			action = d.DNS
		}
		lines = append(lines, strings.Join([]string{d.Domain, d.Record.Type, d.Record.Name, d.Record.Value, strconv.Itoa(d.Record.TTLSeconds), action}, "|"))
		for _, old := range d.Replaced {
			lines = append(lines, strings.Join([]string{"replaces", d.Domain, old.Type, old.Name, strconv.Quote(old.Value)}, "|"))
		}
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

type goLivePlanRequest struct {
	Domain     string                    `json:"domain"`
	Domains    []string                  `json:"domains,omitempty"`
	Automation *domainAutomationOverride `json:"automation,omitempty"`
	// Status adds each required record's live state, read from the provider or public DNS.
	Status bool `json:"status,omitempty"`
}

type goLivePlanResponse struct {
	Plans []goLiveResult `json:"plans"`
}

// handleGoLivePlan handles POST .../domains/go-live/plan: the dry run of the
// whole flow, no writes and no probes.
func (rt *Router) handleGoLivePlan(w http.ResponseWriter, r *http.Request) {
	name, ok := rt.loadGoLiveApp(w, r)
	if !ok {
		return
	}
	var req goLivePlanRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, goLiveBodyLimit)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Automation != nil {
		if msg := req.Automation.validate(); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	}
	domains := normalizeDomainList(append([]string{req.Domain}, req.Domains...))
	if len(domains) == 0 || len(domains) > goLivePlanDomainsLimit {
		writeError(w, http.StatusBadRequest, "provide between 1 and "+strconv.Itoa(goLivePlanDomainsLimit)+" domains")
		return
	}
	policy := rt.effectiveAutomation(r.Context(), r, req.Automation)
	out := goLivePlanResponse{Plans: make([]goLiveResult, 0, len(domains))}
	for _, d := range domains {
		d, err := spec.ValidateAppDomain(d)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		res := rt.goLive(r.Context(), r, name, d, policy, goLiveRequest{}, goLiveModePlan)
		res.PlanHash = goLivePlanHash(res)
		if req.Status {
			if st, err := rt.appDomainStatus(r, d); err == nil {
				res.DNSStatus = &st
			}
		}
		res.DelegationReason = rt.visibleDelegationWarning(r, d)
		res.DelegationWarning = res.DelegationReason != ""
		out.Plans = append(out.Plans, res)
	}
	writeJSON(w, http.StatusOK, out)
}

type automationRunResource struct {
	ID        string       `json:"id"`
	App       string       `json:"app"`
	Domain    string       `json:"domain"`
	Result    string       `json:"result"`
	Steps     []goLiveStep `json:"steps"`
	CreatedAt time.Time    `json:"created_at"`
	UndoneAt  *time.Time   `json:"undone_at,omitempty"`
	Undoable  bool         `json:"undoable"`
}

func toAutomationRunResource(run store.DomainAutomationRun) automationRunResource {
	var steps []goLiveStep
	_ = json.Unmarshal([]byte(run.Steps), &steps)
	var undo []undoAction
	_ = json.Unmarshal([]byte(run.Undo), &undo)
	return automationRunResource{
		ID: run.ID, App: run.AppName, Domain: run.Domain, Result: run.Result, Steps: steps,
		CreatedAt: run.CreatedAt, UndoneAt: run.UndoneAt, Undoable: run.UndoneAt == nil && len(undo) > 0,
	}
}

// runVisibilityFilter is appVisibilityFilter for automation runs: a run with no app is platform wide,
// so only a caller whose app view is not narrowed sees it.
func (rt *Router) runVisibilityFilter(r *http.Request) (func(app string) bool, error) {
	canRead, filtered, err := rt.callerAppVisibility(r)
	if err != nil {
		return nil, fmt.Errorf("resolve caller visibility: %w", err)
	}
	return func(app string) bool { return !filtered || (app != "" && canRead(app)) }, nil
}

// handleListAutomationRuns handles GET /api/v1/domains/automation/runs.
func (rt *Router) handleListAutomationRuns(w http.ResponseWriter, r *http.Request) {
	st := rt.automationRuns()
	if st == nil {
		writeJSON(w, http.StatusOK, []automationRunResource{})
		return
	}
	limit := defaultAutomationRuns
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
		limit = min(n, maxAutomationRuns)
	}
	runs, err := st.ListDomainAutomationRuns(r.Context(), limit)
	if err != nil {
		rt.internalError(w, "api: list automation runs", err)
		return
	}
	canSeeRun, err := rt.runVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: list automation runs: visibility", err)
		return
	}
	out := make([]automationRunResource, 0, len(runs))
	for _, run := range runs {
		if !canSeeRun(run.AppName) {
			continue
		}
		out = append(out, toAutomationRunResource(run))
	}
	writeJSON(w, http.StatusOK, out)
}

type undoResponse struct {
	automationRunResource
	Reverted []string `json:"reverted"`
	Skipped  []string `json:"skipped,omitempty"`
}

// handleUndoAutomationRun handles POST /api/v1/domains/automation/runs/{id}/undo
// (root): reverses only what that run created.
func (rt *Router) handleUndoAutomationRun(w http.ResponseWriter, r *http.Request) {
	st := rt.automationRuns()
	if st == nil {
		writeError(w, http.StatusNotImplemented, "automation history is not supported by this store")
		return
	}
	run, err := st.GetDomainAutomationRun(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrAutomationRunNotFound) {
		writeError(w, http.StatusNotFound, "run not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get automation run", err)
		return
	}
	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusNotFound, "run not found"), appRef(run.AppName)) {
		return
	}
	if run.UndoneAt != nil {
		writeError(w, http.StatusConflict, "this run was already undone")
		return
	}
	var undo []undoAction
	if err := json.Unmarshal([]byte(run.Undo), &undo); err != nil {
		rt.internalError(w, "api: decode undo actions", err)
		return
	}
	// Checked for the whole run first, so a locked app never leaves the run half undone.
	for _, u := range undo {
		if (u.Kind == undoKindAppDomain || u.Kind == undoKindMoveDomain) && rt.refuseIfProtected(w, r, u.App) {
			return
		}
		if u.Kind == undoKindMoveDomain && rt.refuseIfProtected(w, r, u.To) {
			return
		}
	}
	resp := undoResponse{Reverted: []string{}}
	for i := len(undo) - 1; i >= 0; i-- {
		label, err := rt.undoOne(r.Context(), r, run.AppName, undo[i])
		if err != nil {
			rt.logger.Warn("api: undo action failed", slog.String("error", err.Error()), slog.String("domain", undo[i].Domain), slog.String("kind", undo[i].Kind))
			resp.Skipped = append(resp.Skipped, label)
			continue
		}
		resp.Reverted = append(resp.Reverted, label)
	}
	// A run with a failed step stays open so the undo can be repeated.
	if len(resp.Skipped) == 0 {
		now := time.Now()
		if err := st.MarkDomainAutomationRunUndone(r.Context(), run.ID, now); err != nil {
			rt.logger.Warn("api: mark run undone failed", slog.String("error", err.Error()), slog.String("run", run.ID))
		}
		run.UndoneAt = &now
	}
	resp.automationRunResource = toAutomationRunResource(run)
	rt.nudgeReconciler()
	writeJSON(w, http.StatusOK, resp)
}

func (rt *Router) undoOne(ctx context.Context, r *http.Request, runApp string, u undoAction) (string, error) {
	switch u.Kind {
	case undoKindDNSRecord, undoKindDNSRestore:
		t, err := rt.resolveDNSTarget(ctx, u.Domain)
		if err != nil || t == nil {
			return "DNS record " + u.Name, errors.New("DNS provider unavailable")
		}
		rr := libdns.RR{Name: u.Name, Type: u.RecordType, Data: u.Value, TTL: time.Duration(u.TTLSeconds) * time.Second}
		if u.Kind == undoKindDNSRestore {
			// A repeated undo must not add the record twice.
			live, err := t.Manager.GetRecords(ctx, t.Zone)
			if err != nil {
				return "restore DNS record " + u.Name, err
			}
			present := slices.ContainsFunc(live, func(rec libdns.Record) bool {
				got := rec.RR()
				return strings.EqualFold(got.Name, rr.Name) && got.Type == rr.Type && got.Data == rr.Data
			})
			if !present {
				if _, err := t.Manager.AppendRecords(ctx, t.Zone, []libdns.Record{rr}); err != nil {
					return "restore DNS record " + u.Name, err
				}
			}
			rt.recordDNSAudit(ctx, r, store.AuditActionDNSRecordCreated, runApp, u.Domain, rr)
			msg := "restored the previous " + u.RecordType + " record for " + u.Domain
			switch {
			case u.Proxied:
				if err := reproxy(ctx, t, u.Domain, rr); err != nil {
					rt.logger.Warn("api: undo dns: restore proxied failed", slog.String("error", err.Error()), slog.String("domain", u.Domain))
					msg += "; Cloudflare's proxy setting was lost, turn it on again or the origin address stays public"
				}
			case u.ProxyUnknown:
				msg += "; check Cloudflare's proxy setting, it could not be read before the record was removed"
			}
			return msg, nil
		}
		if err := deleteExactRecord(ctx, t, rr); err != nil {
			return "DNS record " + u.Name, err
		}
		if ms := rt.managedDNS(); ms != nil {
			_ = ms.DeleteManagedDNSRecord(ctx, u.Domain, u.RecordType)
		}
		rt.recordDNSAudit(ctx, r, store.AuditActionDNSRecordDeleted, runApp, u.Domain, rr)
		return "removed the " + u.RecordType + " record for " + u.Domain, nil
	case undoKindAppDomain:
		editor, ok := rt.apps.(serviceDomainsEditor)
		if !ok {
			return "detach " + u.Domain, errors.New("not supported")
		}
		_, _, err := editor.EditServiceDomains(ctx, u.App, func(cur []string) ([]string, error) {
			return applyDomainEdit(cur, nil, []string{u.Domain})
		})
		if err != nil && !errors.Is(err, errDomainNotSet) {
			return "detach " + u.Domain, err
		}
		return "detached " + u.Domain, nil
	case undoKindMoveDomain:
		if !slices.Contains(rt.appDomainList(ctx, u.To), u.Domain) && slices.Contains(rt.appDomainList(ctx, u.App), u.Domain) {
			return "moved " + u.Domain + " back to " + u.App, nil
		}
		return rt.undoMoveDomain(ctx, u)
	case undoKindRedirect:
		if err := rt.domainRedirect.DeleteDomainRedirect(ctx, u.Domain); err != nil {
			return "redirect " + u.Domain, err
		}
		return "removed the redirect for " + u.Domain, nil
	}
	return u.Kind, errors.New("unknown action")
}

type dnsZoneResponse struct {
	Domain     string `json:"domain"`
	Provider   string `json:"provider"`
	Configured bool   `json:"configured"`
	Found      bool   `json:"found"`
	Zone       string `json:"zone,omitempty"`
	Message    string `json:"message,omitempty"`
	// Zones lists up to five public zone names the provider offers on a miss.
	Zones []string `json:"zones,omitempty"`
}

// handleDNSZone handles GET /api/v1/dns/zone?domain=: whether a connected DNS
// provider manages the domain's zone, for the base-domain field's live hint.
func (rt *Router) handleDNSZone(w http.ResponseWriter, r *http.Request) {
	domain := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("domain")))
	if err := validateHostname(domain); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rt.zoneLookup(r.Context(), domain))
}

func (rt *Router) zoneLookup(ctx context.Context, domain string) dnsZoneResponse {
	out := dnsZoneResponse{Domain: domain, Provider: rt.activeDNSProvider(ctx)}
	t, err := rt.resolveDNSTarget(ctx, domain)
	switch {
	case errors.Is(err, dnsrecords.ErrZoneNotFound):
		out.Configured = true
		out.Message = "the connected DNS provider does not manage a zone for this domain"
		var miss *dnsrecords.ZoneMissError
		if errors.As(err, &miss) {
			out.Message = miss.Error()
			out.Zones = miss.Listed
		}
	case err != nil:
		rt.dnsDebug("dns zone lookup failed", err)
		out.Message = "could not reach the DNS provider"
	case t == nil:
		out.Message = "no DNS provider is connected"
	default:
		out.Configured, out.Found, out.Zone, out.Provider = true, true, strings.TrimSuffix(t.Zone, "."), t.Provider
	}
	return out
}
