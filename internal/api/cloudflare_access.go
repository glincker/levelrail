package api

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
)

const (
	cloudflareAccessBodyLimit      = 1 << 15
	cloudflareAccessListMax        = 200
	cloudflareAccessRuleMax        = 200
	cloudflareAccessDefaultTTL     = "24h"
	cloudflareAccessMinSession     = 15 * time.Minute
	cloudflareAccessMaxSession     = 720 * time.Hour
	cloudflareAccessRefreshWindow  = time.Minute
	cloudflareAccessDeleteReason   = "removes Access protection from a hostname"
	cloudflareAccessWidenReason    = "widens who can sign in to an Access application or how long a sign-in lasts"
	cloudflareAccessOverrideReason = "overrides a stricter Access application that already covers this hostname"
)

var (
	cloudflareAccessDomainRE = lazyre.New(`^(\*\.)?([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,63}(/[A-Za-z0-9._~!$&'()*+,;=:@%/-]*)?$`)
	cloudflareAccessIDRE     = lazyre.New(`^[A-Za-z0-9-]{1,64}$`)
	cloudflareAccessEmailRE  = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	cloudflareAccessZoneRE   = lazyre.New(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,63}$`)
)

func cloudflareAccessScope(*http.Request) store.CloudflareScope {
	// ref: 917dd2808540
	return store.CloudflareScope{Area: "access"}
}

type cloudflareAccessPolicyView struct {
	ID       string                      `json:"id"`
	Name     string                      `json:"name"`
	Decision string                      `json:"decision"`
	Include  cloudflarehub.AccessInclude `json:"include"`
}

type cloudflareAccessLinkedApp struct {
	Name   string `json:"name"`
	Domain string `json:"domain"`
}

type cloudflareAccessAppView struct {
	ID               string                       `json:"id"`
	Name             string                       `json:"name"`
	Domain           string                       `json:"domain"`
	Type             string                       `json:"type"`
	SessionDuration  string                       `json:"session_duration"`
	LevelrailManaged bool                         `json:"levelrail_managed"`
	Policies         []cloudflareAccessPolicyView `json:"policies"`
	App              *cloudflareAccessLinkedApp   `json:"app"`
}

type cloudflareAccessList struct {
	TeamDomain *string                   `json:"team_domain"`
	Apps       []cloudflareAccessAppView `json:"apps"`
	IDPs       []cloudflarehub.AccessIDP `json:"idps"`
	Sources    map[string]string         `json:"sources"`
}

// accessDisplayName hides the managed marker the name carries.
func accessDisplayName(name string) string {
	for strings.Contains(name, cloudflarehub.ManagedMarker) {
		name = strings.ReplaceAll(name, cloudflarehub.ManagedMarker, "")
	}
	return strings.TrimSpace(name)
}

// accessNameHasMarker is true for any spelling of the managed marker, so a user cannot claim an app is managed.
func accessNameHasMarker(name string) bool {
	flat := strings.Join(strings.Fields(strings.ToLower(name)), "")
	return strings.Contains(flat, "managed-by") || strings.Contains(flat, strings.Join(strings.Fields(strings.ToLower(cloudflarehub.ManagedMarker)), ""))
}

// accessCovering finds an existing application whose domain already covers the new one: a wildcard parent or a path prefix.
func accessCovering(apps []cloudflarehub.AccessApp, domain string) (cloudflarehub.AccessApp, bool) {
	d := strings.TrimSuffix(strings.ToLower(domain), "/")
	for _, a := range apps {
		for _, e := range a.Hosts() {
			if e != d && accessCovers(e, d) {
				return a, true
			}
		}
	}
	return cloudflarehub.AccessApp{}, false
}

// accessCovers is true when the existing destination e already matches d, so a new app on d would take it over.
func accessCovers(e, d string) bool {
	eh, ep, _ := strings.Cut(e, "/")
	dh, dp, _ := strings.Cut(d, "/")
	if eh != dh && (!strings.HasPrefix(eh, "*.") || !strings.HasSuffix(dh, eh[1:])) {
		return false
	}
	star := strings.HasSuffix(ep, "*")
	ep = strings.TrimSuffix(strings.TrimRight(ep, "*"), "/")
	switch {
	case ep == "":
		return true
	case star:
		return strings.HasPrefix(dp, ep)
	default:
		return dp == ep || strings.HasPrefix(dp, ep+"/")
	}
}

// accessSessionLonger is true when next keeps a browser signed in longer than cur; an unreadable cur fails closed.
func accessSessionLonger(cur, next string) bool {
	n, nerr := time.ParseDuration(next)
	if nerr != nil {
		return false
	}
	c, cerr := time.ParseDuration(cur)
	return cerr != nil || n > c
}

// accessErrCode names the coded answer accessError gives, for the audit row.
func accessErrCode(err error) string {
	var forbidden *cloudflarehub.ForbiddenError
	var apiErr *cloudflarehub.APIError
	switch {
	case errors.As(err, &forbidden):
		return "cloudflare_forbidden"
	case errors.Is(err, cloudflarehub.ErrAccessNotSetUp):
		return "access_not_set_up"
	case errors.Is(err, cloudflarehub.ErrNotFound):
		return "not_found"
	case errors.Is(err, cloudflarehub.ErrRateLimited):
		return "rate_limited"
	case errors.As(err, &apiErr):
		return "cloudflare_error"
	case errors.Is(err, cloudflarehub.ErrUnreachable):
		return "cloudflare_unreachable"
	}
	return "internal"
}

type accessPolicyEntry struct {
	at    time.Time
	views []cloudflareAccessPolicyView
}

// accessPolicyCache keeps policy reads for the inventory window so a view-only caller cannot spend the token's rate limit.
type accessPolicyCache struct {
	mu sync.Mutex
	m  map[string]accessPolicyEntry
}

var accessPolicyCaches sync.Map

func (rt *Router) accessPolicies() *accessPolicyCache {
	c, _ := accessPolicyCaches.LoadOrStore(rt, &accessPolicyCache{m: map[string]accessPolicyEntry{}})
	return c.(*accessPolicyCache)
}

// accessAppType folds Cloudflare's many application types into the five the hub shows.
func accessAppType(t string) string {
	switch t {
	case "self_hosted", "saas", "ssh", "vnc":
		return t
	}
	return "other"
}

func accessDecision(d string) string {
	switch d {
	case "allow", "deny", "bypass", "non_identity":
		return d
	}
	return "allow"
}

func (rt *Router) accessPolicyViews(ctx context.Context, ac *cloudflarehub.AccessClient, appID string) []cloudflareAccessPolicyView {
	out := []cloudflareAccessPolicyView{}
	cache := rt.accessPolicies()
	key := ac.AccountID + "/" + appID
	cache.mu.Lock()
	e, hit := cache.m[key]
	cache.mu.Unlock()
	if hit && time.Since(e.at) < cloudflareAccessRefreshWindow {
		return e.views
	}
	pols, err := ac.Policies(ctx, appID)
	if err != nil {
		return out
	}
	for _, p := range pols {
		out = append(out, cloudflareAccessPolicyView{ID: p.ID, Name: accessDisplayName(p.Name), Decision: accessDecision(p.Decision), Include: p.ParsedInclude()})
	}
	cache.mu.Lock()
	cache.m[key] = accessPolicyEntry{at: time.Now(), views: out}
	cache.mu.Unlock()
	return out
}

func (rt *Router) accessAppView(ctx context.Context, ac *cloudflarehub.AccessClient, a cloudflarehub.AccessApp, linked map[string]cloudflareAccessLinkedApp) cloudflareAccessAppView {
	v := cloudflareAccessAppView{ID: a.ID, Name: accessDisplayName(a.Name), Domain: a.Domain, Type: accessAppType(a.Type), SessionDuration: a.SessionDuration,
		LevelrailManaged: a.Managed(), Policies: rt.accessPolicyViews(ctx, ac, a.ID)}
	if l, ok := linked[strings.ToLower(a.Domain)]; ok {
		v.App = &l
	}
	return v
}

// accessLinkedApps maps each domain a Levelrail app serves to that app.
func (rt *Router) accessLinkedApps(ctx context.Context) map[string]cloudflareAccessLinkedApp {
	out := map[string]cloudflareAccessLinkedApp{}
	if rt.apps == nil {
		return out
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return out
	}
	for _, s := range svcs {
		for _, d := range s.Domains {
			out[strings.ToLower(d)] = cloudflareAccessLinkedApp{Name: s.Name, Domain: d}
		}
	}
	return out
}

// accessClient returns the Access client, or writes the coded answer naming why there is none.
func (rt *Router) accessClient(w http.ResponseWriter, r *http.Request) (*cloudflarehub.AccessClient, bool) {
	if rt.cloudflareHub == nil {
		writeCloudflareError(w, http.StatusNotImplemented, "not_available", "cloudflare is not configured on this control plane")
		return nil, false
	}
	tok, err := rt.cloudflareHub.TokenFor(r.Context(), cloudflarehub.FeatureAccess)
	if err != nil {
		rt.internalError(w, "api: cloudflare access token", err)
		return nil, false
	}
	if tok == "" {
		writeCloudflareError(w, http.StatusNotFound, "not_connected", "cloudflare is not connected or the token cannot use Access")
		return nil, false
	}
	c := cloudflarehub.NewConsole(tok)
	if cloudflareConsoleBase != "" {
		c = c.WithBase(cloudflareConsoleBase)
	}
	acct := rt.cloudflareAccountID(r.Context())
	if acct == "" {
		writeCloudflareError(w, http.StatusConflict, "account_unknown", rt.cloudflareAccountHint(r.Context()))
		return nil, false
	}
	return &cloudflarehub.AccessClient{C: c, AccountID: acct}, true
}

// accessError maps a Cloudflare failure to a coded answer; the token never reaches a message.
func (rt *Router) accessError(w http.ResponseWriter, msg string, err error) {
	var forbidden *cloudflarehub.ForbiddenError
	var apiErr *cloudflarehub.APIError
	switch {
	case errors.As(err, &forbidden):
		writeCloudflareError(w, http.StatusForbidden, "cloudflare_forbidden", forbidden.Error())
	case errors.Is(err, cloudflarehub.ErrAccessNotSetUp):
		writeCloudflareError(w, http.StatusConflict, "access_not_set_up", "Cloudflare Access has no team domain yet; set up Zero Trust first")
	case errors.Is(err, cloudflarehub.ErrNotFound):
		writeCloudflareError(w, http.StatusNotFound, "not_found", "no such Access application")
	case errors.Is(err, cloudflarehub.ErrRateLimited):
		writeCloudflareError(w, http.StatusTooManyRequests, "rate_limited", err.Error())
	case errors.As(err, &apiErr):
		writeCloudflareError(w, http.StatusBadGateway, "cloudflare_error", apiErr.Error())
	case errors.Is(err, cloudflarehub.ErrUnreachable):
		writeCloudflareError(w, http.StatusBadGateway, "cloudflare_unreachable", "cloudflare could not be reached, try again later")
	default:
		rt.internalError(w, msg, err)
	}
}

// recordAccessInventory keeps the access_apps kind current so protect status can see Access.
// A fresh run inside the window is kept unless force is set; a write forces a refresh.
func (rt *Router) recordAccessInventory(ctx context.Context, apps []cloudflarehub.AccessApp, force bool) {
	inv := rt.cloudflareInventory
	if inv == nil {
		return
	}
	sc := cloudflareScope()
	if last, err := inv.LastHubSyncAt(ctx, sc, cloudflarehub.KindAccessApps); !force && err == nil && time.Since(last) < cloudflareAccessRefreshWindow {
		return
	}
	if err := cloudflarehub.RecordAccessInventory(ctx, inv, sc, apps, time.Now()); err != nil {
		rt.logger.Warn("api: cloudflare access inventory failed")
	}
}

// refreshAccessInventory re-reads the application list after a write; a failure leaves the cache as it was.
func (rt *Router) refreshAccessInventory(ctx context.Context, ac *cloudflarehub.AccessClient) {
	cache := rt.accessPolicies()
	cache.mu.Lock()
	cache.m = map[string]accessPolicyEntry{}
	cache.mu.Unlock()
	if apps, err := ac.Apps(context.WithoutCancel(ctx)); err == nil {
		rt.recordAccessInventory(context.WithoutCancel(ctx), apps, true)
	}
}

func (rt *Router) handleListCloudflareAccessApps(w http.ResponseWriter, r *http.Request) {
	out := cloudflareAccessList{Apps: []cloudflareAccessAppView{}, IDPs: []cloudflarehub.AccessIDP{}, Sources: map[string]string{"cloudflare": "ok"}}
	if rt.cloudflareHub == nil {
		out.Sources["cloudflare"] = "not_connected"
		writeJSON(w, http.StatusOK, out)
		return
	}
	tok, err := rt.cloudflareHub.TokenFor(r.Context(), cloudflarehub.FeatureAccess)
	acct := rt.cloudflareAccountID(r.Context())
	switch {
	case err != nil:
		out.Sources["cloudflare"] = "unavailable"
	case tok == "":
		out.Sources["cloudflare"] = "not_connected"
	case acct == "":
		out.Sources["cloudflare"] = "unavailable"
	}
	if out.Sources["cloudflare"] != "ok" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	c := cloudflarehub.NewConsole(tok)
	if cloudflareConsoleBase != "" {
		c = c.WithBase(cloudflareConsoleBase)
	}
	ac := &cloudflarehub.AccessClient{C: c, AccountID: acct}
	team, err := ac.TeamDomain(r.Context())
	if errors.Is(err, cloudflarehub.ErrAccessNotSetUp) {
		out.Sources["cloudflare"] = "not_set_up"
		writeJSON(w, http.StatusOK, out)
		return
	}
	if err != nil {
		out.Sources["cloudflare"] = certSourceState(err)
		writeJSON(w, http.StatusOK, out)
		return
	}
	out.TeamDomain = &team
	apps, err := ac.Apps(r.Context())
	if err != nil {
		out.Sources["cloudflare"] = certSourceState(err)
		writeJSON(w, http.StatusOK, out)
		return
	}
	rt.recordAccessInventory(r.Context(), apps, false)
	if idps, ierr := ac.IDPs(r.Context()); ierr != nil {
		out.Sources["cloudflare_idps"] = certSourceState(ierr)
	} else {
		out.IDPs = idps
	}
	sort.Slice(apps, func(i, j int) bool { return apps[i].Domain < apps[j].Domain })
	linked := rt.accessLinkedApps(r.Context())
	for i, a := range apps {
		if i >= cloudflareAccessListMax {
			v := cloudflareAccessAppView{ID: a.ID, Name: accessDisplayName(a.Name), Domain: a.Domain, Type: accessAppType(a.Type), SessionDuration: a.SessionDuration,
				LevelrailManaged: a.Managed(), Policies: []cloudflareAccessPolicyView{}}
			out.Apps = append(out.Apps, v)
			continue
		}
		out.Apps = append(out.Apps, rt.accessAppView(r.Context(), ac, a, linked))
	}
	writeJSON(w, http.StatusOK, out)
}

type cloudflareAccessRuleBody struct {
	Emails       []string `json:"emails"`
	EmailDomains []string `json:"email_domains"`
	IDPIDs       []string `json:"idp_ids"`
	Everyone     bool     `json:"everyone"`
}

// normalizeAccessRule lowercases and dedupes a rule and refuses an empty one or one that includes everyone.
func normalizeAccessRule(b cloudflareAccessRuleBody) (cloudflarehub.ProtectAccessRule, string) {
	if b.Everyone {
		return cloudflarehub.ProtectAccessRule{}, "a rule that includes everyone is not allowed; name emails, email domains or identity providers"
	}
	if len(b.Emails)+len(b.EmailDomains)+len(b.IDPIDs) > cloudflareAccessRuleMax {
		return cloudflarehub.ProtectAccessRule{}, "a rule holds at most 200 entries"
	}
	clean := func(in []string, ok func(string) bool) ([]string, bool) {
		seen := map[string]bool{}
		out := []string{}
		for _, v := range in {
			v = strings.TrimSpace(v)
			if !ok(v) {
				return nil, false
			}
			if !seen[strings.ToLower(v)] {
				seen[strings.ToLower(v)] = true
				out = append(out, v)
			}
		}
		return out, true
	}
	lower := func(f func(string) bool) func(string) bool {
		return func(s string) bool { return f(strings.ToLower(s)) }
	}
	var rule cloudflarehub.ProtectAccessRule
	var ok bool
	if rule.Emails, ok = clean(b.Emails, lower(cloudflareAccessEmailRE.MatchString)); !ok {
		return rule, "every email must look like name@example.com"
	}
	if rule.EmailDomains, ok = clean(b.EmailDomains, lower(cloudflareAccessZoneRE.MatchString)); !ok {
		return rule, "every email domain must be a plain domain such as example.com"
	}
	if rule.IDPIDs, ok = clean(b.IDPIDs, cloudflareAccessIDRE.MatchString); !ok {
		return rule, "every identity provider must be given by its id"
	}
	for i, e := range rule.Emails {
		rule.Emails[i] = strings.ToLower(e)
	}
	for i, d := range rule.EmailDomains {
		rule.EmailDomains[i] = strings.ToLower(d)
	}
	if len(rule.Emails)+len(rule.EmailDomains)+len(rule.IDPIDs) == 0 {
		return rule, "a rule needs at least one email, email domain or identity provider"
	}
	return rule, ""
}

// accessSessionOK accepts a Go style duration between 15 minutes and 720 hours.
func accessSessionOK(s string) bool {
	d, err := time.ParseDuration(s)
	return err == nil && d >= cloudflareAccessMinSession && d <= cloudflareAccessMaxSession
}

func accessIncludeOf(r cloudflarehub.ProtectAccessRule) cloudflarehub.AccessInclude {
	return cloudflarehub.AccessInclude{Emails: nonNil(r.Emails), EmailDomains: nonNil(r.EmailDomains), IDPIDs: nonNil(r.IDPIDs)}
}

type cloudflareAccessCreateRequest struct {
	Domain          string                   `json:"domain"`
	Name            string                   `json:"name"`
	SessionDuration string                   `json:"session_duration"`
	Rule            cloudflareAccessRuleBody `json:"rule"`
	DryRun          bool                     `json:"dry_run"`
}

func (rt *Router) handleCreateCloudflareAccessApp(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[cloudflareAccessCreateRequest](w, r, cloudflareAccessBodyLimit)
	if !ok {
		return
	}
	req.Domain = strings.ToLower(strings.TrimSpace(req.Domain))
	if !cloudflareAccessDomainRE.MatchString(req.Domain) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_domain", "the domain must be a hostname, optionally with a wildcard or a path")
		return
	}
	rule, msg := normalizeAccessRule(req.Rule)
	if msg != "" {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_access_rule", msg)
		return
	}
	if req.SessionDuration == "" {
		req.SessionDuration = cloudflareAccessDefaultTTL
	}
	if !accessSessionOK(req.SessionDuration) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_session_duration", "the session duration runs from 15m to 720h, for example 24h")
		return
	}
	if accessNameHasMarker(req.Name) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_access_name", "the name cannot contain the managed-by marker")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = req.Domain
	}
	ac, ok := rt.accessClient(w, r)
	if !ok {
		return
	}
	if _, err := ac.TeamDomain(r.Context()); err != nil {
		rt.accessError(w, "api: cloudflare access: team domain", err)
		return
	}
	apps, err := ac.Apps(r.Context())
	if err != nil {
		rt.accessError(w, "api: cloudflare access: list apps", err)
		return
	}
	for _, a := range apps {
		if slices.Contains(a.Hosts(), strings.TrimSuffix(req.Domain, "/")) {
			writeCloudflareError(w, http.StatusConflict, "access_app_exists", "an Access application already protects this domain")
			return
		}
	}
	cover, overrides := accessCovering(apps, req.Domain)
	plan := map[string]any{"create": map[string]any{"domain": req.Domain, "name": name, "session_duration": req.SessionDuration, "rule": accessIncludeOf(rule)}}
	if overrides {
		plan["overrides"] = map[string]any{"id": cover.ID, "domain": cover.Domain}
	}
	if wantsDryRun(r, req.DryRun) {
		writeJSON(w, http.StatusOK, cloudflareRevokeDryRun{Critical: overrides, StepUp: &cloudflareDNSStepUp{Required: overrides, Reason: cloudflareAccessOverrideReason}, Plan: plan})
		return
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, overrides, cloudflareAccessOverrideReason) {
		return
	}
	detail := map[string]any{"domain": req.Domain, "name": name, "session_duration": req.SessionDuration, "rule": accessIncludeOf(rule)}
	if overrides {
		detail["overrides"] = cover.ID
	}
	app, err := ac.CreateApp(r.Context(), name+" "+cloudflarehub.ManagedMarker, req.Domain, req.SessionDuration)
	if err != nil {
		detail["failed_step"], detail["error"] = "app", accessErrCode(err)
		rt.auditCloud(r, "cloudflare.access.app.create", detail)
		rt.accessError(w, "api: cloudflare access: create app", err)
		return
	}
	detail["app_id"] = app.ID
	if _, err := ac.CreateAllowPolicy(r.Context(), app.ID, rule); err != nil {
		// An application without a policy admits nobody, but an orphan is still removed.
		detail["failed_step"], detail["error"], detail["reverted"] = "policy", accessErrCode(err), ac.DeleteApp(context.WithoutCancel(r.Context()), app.ID) == nil
		rt.auditCloud(r, "cloudflare.access.app.create", detail)
		rt.refreshAccessInventory(r.Context(), ac)
		rt.accessError(w, "api: cloudflare access: create policy", err)
		return
	}
	rt.auditCloud(r, "cloudflare.access.app.create", detail)
	rt.refreshAccessInventory(r.Context(), ac)
	created, gerr := ac.App(r.Context(), app.ID)
	if gerr != nil {
		created = cloudflarehub.AccessApp{ID: app.ID, Name: name + " " + cloudflarehub.ManagedMarker, Domain: req.Domain, Type: "self_hosted", SessionDuration: req.SessionDuration}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"app": rt.accessAppView(r.Context(), ac, created, rt.accessLinkedApps(r.Context()))})
}

type cloudflareAccessPatchRequest struct {
	Name            *string                   `json:"name"`
	SessionDuration *string                   `json:"session_duration"`
	Rule            *cloudflareAccessRuleBody `json:"rule"`
	Force           bool                      `json:"force"`
	DryRun          bool                      `json:"dry_run"`
}

type cloudflareAccessChange struct {
	Field string `json:"field"`
	From  any    `json:"from"`
	To    any    `json:"to"`
}

func (rt *Router) handlePatchCloudflareAccessApp(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !cloudflareAccessIDRE.MatchString(id) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_id", "the application id is not valid")
		return
	}
	req, ok := decodeJSON[cloudflareAccessPatchRequest](w, r, cloudflareAccessBodyLimit)
	if !ok {
		return
	}
	if req.Name == nil && req.SessionDuration == nil && req.Rule == nil {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_request", "give name, session_duration, rule or several")
		return
	}
	if req.Name != nil && accessNameHasMarker(*req.Name) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_access_name", "the name cannot contain the managed-by marker")
		return
	}
	var rule cloudflarehub.ProtectAccessRule
	if req.Rule != nil {
		var msg string
		if rule, msg = normalizeAccessRule(*req.Rule); msg != "" {
			writeCloudflareError(w, http.StatusBadRequest, "invalid_access_rule", msg)
			return
		}
	}
	if req.SessionDuration != nil && !accessSessionOK(*req.SessionDuration) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_session_duration", "the session duration runs from 15m to 720h, for example 24h")
		return
	}
	ac, ok := rt.accessClient(w, r)
	if !ok {
		return
	}
	app, err := ac.App(r.Context(), id)
	if err != nil {
		rt.accessError(w, "api: cloudflare access: get app", err)
		return
	}
	force := req.Force || r.URL.Query().Get("force") == "true"
	if !app.Managed() && !force {
		writeCloudflareError(w, http.StatusConflict, "access_app_unmanaged", "this Access application was not created by Levelrail; repeat with force to change it anyway")
		return
	}
	pols, err := ac.Policies(r.Context(), id)
	if err != nil {
		rt.accessError(w, "api: cloudflare access: list policies", err)
		return
	}
	allow, hasAllow := cloudflarehub.AllowPolicy(pols)
	cur := allow.ParsedInclude()
	changes := []cloudflareAccessChange{}
	newName, newDuration := app.Name, app.SessionDuration
	widens := false
	if req.Name != nil {
		n := strings.TrimSpace(*req.Name)
		if n == "" {
			n = app.Domain
		}
		if n != accessDisplayName(app.Name) {
			changes = append(changes, cloudflareAccessChange{Field: "name", From: accessDisplayName(app.Name), To: n})
			newName = n
			if app.Managed() {
				newName += " " + cloudflarehub.ManagedMarker
			}
		}
	}
	if req.SessionDuration != nil && *req.SessionDuration != app.SessionDuration {
		changes = append(changes, cloudflareAccessChange{Field: "session_duration", From: app.SessionDuration, To: *req.SessionDuration})
		newDuration = *req.SessionDuration
		widens = accessSessionLonger(app.SessionDuration, *req.SessionDuration)
	}
	if req.Rule != nil {
		next := accessIncludeOf(rule)
		ruleWidens := cloudflarehub.AccessWidens(cur, rule)
		widens = widens || ruleWidens
		if ruleWidens || !sameAccessInclude(cur, next) {
			changes = append(changes, cloudflareAccessChange{Field: "rule", From: cur, To: next})
		}
	}
	if wantsDryRun(r, req.DryRun) {
		writeJSON(w, http.StatusOK, cloudflareRevokeDryRun{Critical: widens, StepUp: &cloudflareDNSStepUp{Required: widens, Reason: cloudflareAccessWidenReason},
			Plan: map[string]any{"changes": changes, "widens": widens}})
		return
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, widens, cloudflareAccessWidenReason) {
		return
	}
	if len(changes) > 0 {
		rt.applyAccessPatch(w, r, ac, app, allow, hasAllow, changes, newName, newDuration, rule, widens, force)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"app": rt.accessAppView(r.Context(), ac, app, rt.accessLinkedApps(r.Context()))})
}

func sameAccessInclude(a, b cloudflarehub.AccessInclude) bool {
	return !cloudflarehub.AccessWidens(a, cloudflarehub.ProtectAccessRule{Emails: b.Emails, EmailDomains: b.EmailDomains, IDPIDs: b.IDPIDs}) &&
		!cloudflarehub.AccessWidens(b, cloudflarehub.ProtectAccessRule{Emails: a.Emails, EmailDomains: a.EmailDomains, IDPIDs: a.IDPIDs}) && !a.Everyone
}

// applyAccessPatch writes the changed fields. A partial apply still changed exposure, so the row is written on failure too.
func (rt *Router) applyAccessPatch(w http.ResponseWriter, r *http.Request, ac *cloudflarehub.AccessClient, app cloudflarehub.AccessApp, allow cloudflarehub.AccessPolicy, hasAllow bool,
	changes []cloudflareAccessChange, newName, newDuration string, rule cloudflarehub.ProtectAccessRule, widens, force bool) {
	fields := make([]string, 0, len(changes))
	var ruleChanged bool
	for _, c := range changes {
		fields = append(fields, c.Field)
		ruleChanged = ruleChanged || c.Field == "rule"
	}
	detail := map[string]any{"app_id": app.ID, "domain": app.Domain, "fields": fields, "widens": widens, "forced": force}
	applied := []string{}
	fail := func(step, msg string, err error) {
		detail["applied"], detail["failed_step"], detail["error"] = applied, step, accessErrCode(err)
		rt.auditCloud(r, "cloudflare.access.app.update", detail)
		rt.refreshAccessInventory(r.Context(), ac)
		rt.accessError(w, msg, err)
	}
	if newName != app.Name || newDuration != app.SessionDuration {
		if err := ac.UpdateApp(r.Context(), app, newName, newDuration); err != nil {
			fail("app", "api: cloudflare access: update app", err)
			return
		}
		applied = append(applied, "app")
	}
	if ruleChanged {
		var err error
		if hasAllow {
			err = ac.ReplaceInclude(r.Context(), app.ID, allow, rule)
		} else {
			_, err = ac.CreateAllowPolicy(r.Context(), app.ID, rule)
		}
		if err != nil {
			fail("policy", "api: cloudflare access: update policy", err)
			return
		}
		applied = append(applied, "policy")
		detail["rule"] = accessIncludeOf(rule)
	}
	detail["applied"] = applied
	rt.auditCloud(r, "cloudflare.access.app.update", detail)
	rt.refreshAccessInventory(r.Context(), ac)
	app.Name, app.SessionDuration = newName, newDuration
	writeJSON(w, http.StatusOK, map[string]any{"app": rt.accessAppView(r.Context(), ac, app, rt.accessLinkedApps(r.Context()))})
}

// accessPublicHost is true when the hostname is also served by a Levelrail app or has a cached DNS record,
// so removing Access leaves it open to the internet.
func (rt *Router) accessPublicHost(ctx context.Context, domain string) bool {
	host, _, _ := strings.Cut(strings.TrimPrefix(strings.ToLower(domain), "*."), "/")
	if _, ok := rt.accessLinkedApps(ctx)[host]; ok {
		return true
	}
	if rt.cloudflareInventory == nil {
		return false
	}
	_, total, err := rt.cloudflareInventory.ListHubInventory(ctx, cloudflareScope(), store.HubInventoryFilter{Kind: cloudflarehub.KindDNSRecords, Q: host, Limit: 1})
	return err == nil && total > 0
}

func (rt *Router) handleDeleteCloudflareAccessApp(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !cloudflareAccessIDRE.MatchString(id) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_id", "the application id is not valid")
		return
	}
	ac, ok := rt.accessClient(w, r)
	if !ok {
		return
	}
	app, err := ac.App(r.Context(), id)
	if err != nil {
		rt.accessError(w, "api: cloudflare access: get app", err)
		return
	}
	force := r.URL.Query().Get("force") == "true"
	if !app.Managed() && !force {
		writeCloudflareError(w, http.StatusConflict, "access_app_unmanaged", "this Access application was not created by Levelrail; repeat with force to delete it anyway")
		return
	}
	if wantsDryRun(r, false) {
		writeJSON(w, http.StatusOK, cloudflareRevokeDryRun{Critical: true, StepUp: &cloudflareDNSStepUp{Required: true, Reason: cloudflareAccessDeleteReason},
			Plan: map[string]any{"delete": map[string]any{"id": app.ID, "domain": app.Domain}, "exposes": map[string]any{"domain": app.Domain, "public": rt.accessPublicHost(r.Context(), app.Domain)}}})
		return
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, true, cloudflareAccessDeleteReason) {
		return
	}
	if err := ac.DeleteApp(r.Context(), id); err != nil {
		rt.auditCloud(r, "cloudflare.access.app.delete", map[string]any{"app_id": app.ID, "domain": app.Domain, "managed": app.Managed(), "forced": force, "failed_step": "delete", "error": accessErrCode(err)})
		rt.accessError(w, "api: cloudflare access: delete app", err)
		return
	}
	rt.auditCloud(r, "cloudflare.access.app.delete", map[string]any{"app_id": app.ID, "domain": app.Domain, "managed": app.Managed(), "forced": force})
	rt.refreshAccessInventory(r.Context(), ac)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": app.ID, "domain": app.Domain})
}
