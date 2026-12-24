package cloudflarehub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// ErrAccessNotSetUp means the account has no Access team domain yet.
var ErrAccessNotSetUp = errors.New("cloudflare access is not set up for this account: no team domain")

// AccessApp is one Access application as Cloudflare lists it.
type AccessApp struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Domain          string `json:"domain"`
	Type            string `json:"type"`
	SessionDuration string `json:"session_duration"`
	// SelfHostedDomains lists every destination the app protects, Domain included.
	SelfHostedDomains []string `json:"self_hosted_domains"`
}

// Hosts returns every hostname and path the application protects, lower case and without duplicates.
func (a AccessApp) Hosts() []string {
	seen := map[string]bool{}
	out := []string{}
	for _, d := range append([]string{a.Domain}, a.SelfHostedDomains...) {
		d = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(d)), "/")
		if d != "" && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

// Managed is true when the application carries the Levelrail marker in its name.
func (a AccessApp) Managed() bool { return HasMarker(a.Name, nil) }

// AccessInclude is the include set of a policy reduced to what the hub edits and shows.
type AccessInclude struct {
	Emails       []string `json:"emails"`
	EmailDomains []string `json:"email_domains"`
	IDPIDs       []string `json:"idp_ids"`
	Everyone     bool     `json:"everyone"`
}

// AccessPolicy is one policy of an application. Exclude and Require are kept so an edit does not drop them.
type AccessPolicy struct {
	ID         string                      `json:"id"`
	Name       string                      `json:"name"`
	Decision   string                      `json:"decision"`
	Precedence int                         `json:"precedence"`
	Include    []map[string]map[string]any `json:"include"`
	Exclude    json.RawMessage             `json:"exclude,omitempty"`
	Require    json.RawMessage             `json:"require,omitempty"`
}

// ParsedInclude reads the include list into emails, domains, identity providers and the everyone flag.
func (p AccessPolicy) ParsedInclude() AccessInclude {
	// ref: 8da784736358
	out := AccessInclude{Emails: []string{}, EmailDomains: []string{}, IDPIDs: []string{}}
	for _, item := range p.Include {
		for kind, v := range item {
			switch kind {
			case "email":
				if s, _ := v["email"].(string); s != "" {
					out.Emails = append(out.Emails, s)
				}
			case "email_domain":
				if s, _ := v["domain"].(string); s != "" {
					out.EmailDomains = append(out.EmailDomains, s)
				}
			case "login_method":
				if s, _ := v["id"].(string); s != "" {
					out.IDPIDs = append(out.IDPIDs, s)
				}
			case "everyone":
				out.Everyone = true
			}
		}
	}
	return out
}

// AccessIDP is one identity provider of the account.
type AccessIDP struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

// AccessWidens is true when next adds any email, email domain or identity provider that cur lacks.
func AccessWidens(cur AccessInclude, next ProtectAccessRule) bool {
	has := func(list []string, v string) bool {
		for _, c := range list {
			if strings.EqualFold(c, v) {
				return true
			}
		}
		return false
	}
	for _, e := range next.Emails {
		if !has(cur.Emails, e) {
			return true
		}
	}
	for _, d := range next.EmailDomains {
		if !has(cur.EmailDomains, d) {
			return true
		}
	}
	for _, id := range next.IDPIDs {
		if !has(cur.IDPIDs, id) {
			return true
		}
	}
	return false
}

// AccessClient runs Access calls for one account; the protect applier uses the same calls.
type AccessClient struct {
	C         *Console
	AccountID string
}

func (a *AccessClient) acct(path string) string {
	return "/accounts/" + url.PathEscape(a.AccountID) + path
}

func (a *AccessClient) appPath(id string) string {
	return a.acct("/access/apps/" + url.PathEscape(id))
}

func (a *AccessClient) policiesPath(appID string) string {
	return a.appPath(appID) + "/policies"
}

// TeamDomain reads the Access team domain; an account without one answers ErrAccessNotSetUp.
func (a *AccessClient) TeamDomain(ctx context.Context) (string, error) {
	var org struct {
		AuthDomain string `json:"auth_domain"`
	}
	err := a.C.Do(ctx, http.MethodGet, a.acct("/access/organizations"), nil, nil, &org)
	if errors.Is(err, ErrNotFound) {
		return "", ErrAccessNotSetUp
	}
	if err != nil {
		return "", err
	}
	if org.AuthDomain == "" {
		return "", ErrAccessNotSetUp
	}
	return org.AuthDomain, nil
}

// Apps lists every Access application of the account.
func (a *AccessClient) Apps(ctx context.Context) ([]AccessApp, error) {
	return ListAll[AccessApp](ctx, a.C, a.acct("/access/apps"), nil)
}

// App reads one application.
func (a *AccessClient) App(ctx context.Context, id string) (AccessApp, error) {
	var app AccessApp
	err := a.C.Do(ctx, http.MethodGet, a.appPath(id), nil, nil, &app)
	return app, err
}

// Policies lists the policies of an application.
func (a *AccessClient) Policies(ctx context.Context, appID string) ([]AccessPolicy, error) {
	return ListAll[AccessPolicy](ctx, a.C, a.policiesPath(appID), nil)
}

// IDPs lists the identity providers of the account.
func (a *AccessClient) IDPs(ctx context.Context) ([]AccessIDP, error) {
	return ListAll[AccessIDP](ctx, a.C, a.acct("/access/identity_providers"), nil)
}

// CreateApp makes a self hosted application and returns its id and audience.
func (a *AccessClient) CreateApp(ctx context.Context, name, domain, duration string) (IDResult, error) {
	var app IDResult
	body := map[string]any{"name": name, "domain": domain, "type": "self_hosted", "session_duration": duration}
	err := a.C.Do(ctx, http.MethodPost, a.acct("/access/apps"), nil, body, &app)
	return app, err
}

// UpdateApp replaces an application's own fields; type and domain are sent back unchanged.
func (a *AccessClient) UpdateApp(ctx context.Context, app AccessApp, name, duration string) error {
	body := map[string]any{"name": name, "domain": app.Domain, "type": app.Type, "session_duration": duration}
	return a.C.Do(ctx, http.MethodPut, a.appPath(app.ID), nil, body, nil)
}

// DeleteApp removes an application; one that is already gone is not an error.
func (a *AccessClient) DeleteApp(ctx context.Context, id string) error {
	err := a.C.Do(ctx, http.MethodDelete, a.appPath(id), nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// AllowPolicyBody is the managed allow policy for a rule, shared with the protect applier.
func AllowPolicyBody(rule ProtectAccessRule, precedence int) map[string]any {
	return map[string]any{"name": "allow sign-ins " + ManagedMarker, "decision": "allow", "include": accessInclude(rule), "precedence": precedence}
}

// CreateAllowPolicy attaches the managed allow policy to an application.
func (a *AccessClient) CreateAllowPolicy(ctx context.Context, appID string, rule ProtectAccessRule) (string, error) {
	var p IDResult
	if err := a.C.Do(ctx, http.MethodPost, a.policiesPath(appID), nil, AllowPolicyBody(rule, 1), &p); err != nil {
		return "", err
	}
	return p.ID, nil
}

// ReplaceInclude rewrites the include set of an existing policy and keeps its other fields.
func (a *AccessClient) ReplaceInclude(ctx context.Context, appID string, p AccessPolicy, rule ProtectAccessRule) error {
	body := map[string]any{"name": p.Name, "decision": p.Decision, "include": accessInclude(rule), "precedence": p.Precedence}
	if len(p.Exclude) > 0 {
		body["exclude"] = p.Exclude
	}
	if len(p.Require) > 0 {
		body["require"] = p.Require
	}
	return a.C.Do(ctx, http.MethodPut, a.policiesPath(appID)+"/"+url.PathEscape(p.ID), nil, body, nil)
}

// AllowPolicy picks the policy a rule edit targets: a managed allow policy first, any allow policy next.
func AllowPolicy(policies []AccessPolicy) (AccessPolicy, bool) {
	var first *AccessPolicy
	for i := range policies {
		if policies[i].Decision != "allow" {
			continue
		}
		if HasMarker(policies[i].Name, nil) {
			return policies[i], true
		}
		if first == nil {
			first = &policies[i]
		}
	}
	if first != nil {
		return *first, true
	}
	return AccessPolicy{}, false
}

// accessInventoryBatch names the sync batch of a run recorded from the Access list.
const accessInventoryBatch = "access-list"

// RecordAccessInventory stores the application list as the access_apps inventory kind, with a sync
// run, so protect status can tell Access was checked. Data holds only fields an edit never changes.
func RecordAccessInventory(ctx context.Context, st InventoryStore, sc store.HubScope, apps []AccessApp, now time.Time) error {
	run, err := st.StartHubSyncRun(ctx, sc, accessInventoryBatch, KindAccessApps, now)
	if err != nil {
		return fmt.Errorf("cloudflarehub: start access sync run: %w", err)
	}
	items := make([]store.HubInventoryInput, 0, len(apps))
	for _, app := range apps {
		items = append(items, store.HubInventoryInput{Kind: KindAccessApps, ExternalID: app.ID, Name: app.Name,
			Data: map[string]any{"domain": app.Domain, "type": app.Type}, Marked: app.Managed()})
	}
	counts := map[string]int{}
	status, errText := store.HubSyncSuccess, ""
	c, err := st.ApplyHubSync(ctx, sc, KindAccessApps, items, nil, now)
	if err != nil {
		status, errText = store.HubSyncError, "could not store the inventory"
	} else {
		counts = map[string]int{"seen": c.Seen, "added": c.Added, "changed": c.Changed, "drifted": c.Drifted, "deleted": c.Deleted}
	}
	if ferr := st.FinishHubSyncRun(ctx, run, status, counts, errText, now); ferr != nil && err == nil {
		err = ferr
	}
	return err
}
