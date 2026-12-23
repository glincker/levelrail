package api

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	hubServersDefaultLimit = 50
	hubServersMaxLimit     = 200
	hubActivityLimit       = 20
	hubMessageMax          = 200
	hubDigestShort         = 12

	hubServerCreating = "creating"
	hubServerActive   = "active"
	hubServerFailed   = "failed"
	hubServerUnknown  = "unknown_outcome"
	hubServerReleased = "released"
	hubServerDeleted  = "deleted"

	hubCredOK, hubCredUnknown, hubCredInvalid = "ok", "unknown", "invalid"
)

type hubProviderBlock struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// DisplayName is the plugin's human name, empty when it declares none.
	DisplayName string               `json:"display_name,omitempty"`
	Source      string               `json:"source"`
	Summary     string               `json:"summary"`
	Links       plugin.ProviderLinks `json:"links"`
	Scopes      []string             `json:"scopes"`
	// CredentialModes is empty for built ins, which keep fixed forms. CredentialMode is the connected plugin's mode id.
	CredentialModes []plugin.CredentialMode `json:"credential_modes"`
	CredentialMode  string                  `json:"credential_mode,omitempty"`
}

type hubPluginBlock struct {
	Installed       bool   `json:"installed"`
	Enabled         bool   `json:"enabled"`
	State           string `json:"state"`
	Version         string `json:"version"`
	DigestShort     string `json:"digest_short"`
	Signed          bool   `json:"signed"`
	Publisher       string `json:"publisher"`
	UpdateAvailable bool   `json:"update_available"`
}

type hubCredentialBlock struct {
	Stored         bool       `json:"stored"`
	LastVerifiedAt *time.Time `json:"last_verified_at"`
	State          string     `json:"state"`
}

type hubServer struct {
	ProvisionID          string     `json:"provision_id"`
	NodeID               string     `json:"node_id,omitempty"`
	Name                 string     `json:"name"`
	Region               string     `json:"region"`
	Size                 string     `json:"size"`
	State                string     `json:"state"`
	HourlyPriceMicros    int64      `json:"hourly_price_micros"`
	Currency             string     `json:"currency"`
	MonthlyEstimateMicro int64      `json:"monthly_estimate_micros"`
	CreatedAt            time.Time  `json:"created_at"`
	ReleasedAt           *time.Time `json:"released_at,omitempty"`
	Actor                string     `json:"actor"`
	CountedInBudget      bool       `json:"counted_in_budget"`
}

type hubServersBlock struct {
	Items      []hubServer `json:"items"`
	NextCursor string      `json:"next_cursor,omitempty"`
	// ActiveCount covers every visible server, not only the returned page.
	ActiveCount int `json:"active_count"`
}

type hubBudget struct {
	ID          string `json:"id"`
	Scope       string `json:"scope"`
	LimitMicros int64  `json:"limit_micros"`
	UsedMicros  int64  `json:"used_micros"`
	WarnPercent int    `json:"warn_percent"`
	State       string `json:"state"`
}

type hubSpendBlock struct {
	Currency         string      `json:"currency"`
	CommittedMicros  int64       `json:"committed_micros"`
	HourlyBurnMicros int64       `json:"hourly_burn_micros"`
	Budgets          []hubBudget `json:"applicable_budgets"`
	// CountedServers and UnknownOutcomeServers cover every visible server held against the budgets.
	CountedServers        int `json:"counted_servers"`
	UnknownOutcomeServers int `json:"unknown_outcome_servers"`
}

type hubActivity struct {
	Kind    string    `json:"kind"`
	Outcome string    `json:"outcome"`
	At      time.Time `json:"at"`
	Actor   string    `json:"actor"`
	Message string    `json:"message"`
}

type hubActions struct {
	CanAddServer        bool `json:"can_add_server"`
	CanRotateCredential bool `json:"can_rotate_credential"`
	CanDisconnect       bool `json:"can_disconnect"`
	CanUpdate           bool `json:"can_update"`
	CanUninstall        bool `json:"can_uninstall"`
}

// nodeProviderHubResponse is GET /api/v1/node-providers/{provider}/hub. Only booleans and timestamps describe the credential.
type nodeProviderHubResponse struct {
	Provider   hubProviderBlock   `json:"provider"`
	Plugin     *hubPluginBlock    `json:"plugin"`
	Credential hubCredentialBlock `json:"credential"`
	Servers    hubServersBlock    `json:"servers"`
	Spend      hubSpendBlock      `json:"spend"`
	Activity   []hubActivity      `json:"activity"`
	Actions    hubActions         `json:"actions"`
	// Readiness is a compact summary for the owner of a plugin provider, absent otherwise.
	Readiness *hubReadinessBlock `json:"readiness,omitempty"`
}

type spendEventLister interface {
	ListSpendBudgetEvents(ctx context.Context, budgetID string, limit int) ([]store.SpendBudgetEvent, error)
}

// handleNodeProviderHub handles GET /api/v1/node-providers/{provider}/hub: one read for the whole provider page.
func (rt *Router) handleNodeProviderHub(w http.ResponseWriter, r *http.Request) {
	// ref: b9dad9e4dc42
	ctx, id := r.Context(), r.PathValue("provider")
	out := nodeProviderHubResponse{Servers: hubServersBlock{Items: []hubServer{}}, Activity: []hubActivity{}, Spend: hubSpendBlock{Budgets: []hubBudget{}}}
	var rec plugin.Record
	switch {
	case isKnownNodeProvider(id) || id == nodeProviderCustom:
		e := builtinProviderEntry(id)
		out.Provider = hubProviderBlock{ID: id, Name: e.Name, Source: providerSourceBuiltin, Links: plugin.ProviderLinks{}, Scopes: []string{}, CredentialModes: []plugin.CredentialMode{}}
	case rt.isPluginProvider(ctx, id):
		var perr error
		rec, perr = rt.pluginRecord(ctx, id)
		if perr != nil {
			writeError(w, http.StatusNotFound, "unknown provider")
			return
		}
		out.Provider = hubProviderBlock{ID: id, Name: rec.Name, Source: providerSourcePlugin, Links: plugin.ProviderLinks{}, Scopes: []string{}, CredentialModes: []plugin.CredentialMode{}}
		if man, merr := plugin.ParseManifest([]byte(rec.Manifest)); merr == nil {
			out.Provider.Summary, out.Provider.Links, out.Provider.Scopes = providerDisplay(man.Summary, man.Links, man.Scopes)
			out.Provider.CredentialModes = man.EffectiveCredentialModes()
			out.Provider.DisplayName = plugin.SanitizeDisplayText(man.DisplayName)
		}
		out.Plugin = rt.hubPluginBlock(ctx, rec)
		if rt.callerHasAbility(r, AbilityRoot) {
			out.Readiness = rt.hubReadiness(id, rec)
		}
	default:
		writeError(w, http.StatusNotFound, "unknown provider")
		return
	}
	cred, err := rt.hubCredential(ctx, id)
	if err != nil {
		rt.internalError(w, "api: provider hub credential state failed", err)
		return
	}
	out.Credential = cred
	if cred.Stored && out.Provider.Source == providerSourcePlugin {
		out.Provider.CredentialMode = rt.storedPluginMode(ctx, id, out.Provider.CredentialModes)
	}
	root := rt.callerHasAbility(r, AbilityRoot)
	who, werr := rt.readRequesterFor(r)
	if werr != nil {
		rt.internalError(w, "api: provider hub: resolve requester failed", werr)
		return
	}
	var rows []store.NodeProvision
	if rt.nodeProvisions != nil {
		all, lerr := rt.nodeProvisions.ListNodeProvisions(ctx)
		if lerr != nil {
			rt.internalError(w, "api: provider hub: list provisions failed", lerr)
			return
		}
		rows = all
	}
	visible := hubVisibleRows(rows, id, root, who)
	out.Servers = hubServers(r, visible)
	rt.hubSpend(r, &out, id, rows, visible, root, who)
	out.Activity = rt.hubActivity(ctx, visible, out.Spend.Budgets)
	out.Actions = rt.hubActions(r, out, root)
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) hubPluginBlock(ctx context.Context, rec plugin.Record) *hubPluginBlock {
	digest := strings.TrimPrefix(rec.Digest, "sha256:")
	if len(digest) > hubDigestShort {
		digest = digest[:hubDigestShort]
	}
	b := &hubPluginBlock{
		Installed: true, State: rec.State, Version: rec.Version, DigestShort: digest, Signed: rec.KeyID != "", Publisher: rec.Publisher,
		Enabled: rec.State == plugin.StateEnabled && experimental.Enabled(experimental.Plugins),
	}
	if rt.marketplace != nil {
		if cat, err := rt.marketplace.Catalog(ctx, false); err == nil {
			for _, ce := range cat.Entries {
				if ce.ID == rec.Name && ce.UpdateAvailable {
					b.UpdateAvailable = true
				}
			}
		}
	}
	return b
}

// hubCredential reads only existence and the last test result, never the stored value.
func (rt *Router) hubCredential(ctx context.Context, id string) (hubCredentialBlock, error) {
	out := hubCredentialBlock{State: hubCredUnknown}
	var conn *store.NodeProviderConnection
	if rt.nodeProviderConns != nil {
		list, err := rt.nodeProviderConns.ListNodeProviderConnections(ctx)
		if err != nil {
			return out, err
		}
		for i := range list {
			if list[i].Provider == id {
				conn = &list[i]
			}
		}
	}
	if id == nodeProviderCustom {
		out.Stored = conn != nil
	} else if rt.nodeProviderSecrets != nil {
		exists, err := rt.nodeProviderSecrets.Exists(ctx, store.NodeProviderSecretsKey(id), store.NodeProviderTokenEnvKey)
		if err != nil {
			return out, err
		}
		out.Stored = exists
	}
	if out.Stored && conn != nil && conn.LastTestedAt != nil {
		at := *conn.LastTestedAt
		out.LastVerifiedAt = &at
		out.State = hubCredInvalid
		if conn.LastTestOK {
			out.State = hubCredOK
		}
	}
	return out, nil
}

// hubVisibleRows keeps this provider's servers the caller may see: root sees all, others their teams and their own.
func hubVisibleRows(rows []store.NodeProvision, provider string, root bool, who spendRequester) []store.NodeProvision {
	var out []store.NodeProvision
	for _, p := range rows {
		if p.Provider != provider {
			continue
		}
		own := p.ActorType == store.PrincipalTypeUser && !who.Narrowed && who.userID() != "" && p.ActorID == who.userID()
		if root || own || (p.TeamID != "" && slices.Contains(who.TeamIDs, p.TeamID)) {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b store.NodeProvision) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

func hubServerState(p store.NodeProvision) string {
	switch {
	case !p.ReleasedAt.IsZero():
		return hubServerReleased
	case p.Status == store.NodeProvisionStatusDestroyed:
		return hubServerDeleted
	case p.Status == store.NodeProvisionStatusFailed && strings.HasSuffix(p.FailureReason, store.NodeProvisionOutcomeUnknownNote):
		return hubServerUnknown
	case p.Status == store.NodeProvisionStatusFailed:
		return hubServerFailed
	case p.Status == store.NodeProvisionStatusReady || p.Status == store.NodeProvisionStatusDestroying:
		return hubServerActive
	}
	return hubServerCreating
}

func hubActor(p store.NodeProvision) string {
	if p.CreatedBy != "" {
		return p.CreatedBy
	}
	return p.ActorID
}

func hubServers(r *http.Request, rows []store.NodeProvision) hubServersBlock {
	limit := hubServersDefaultLimit
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 {
		limit = min(n, hubServersMaxLimit)
	}
	start := 0
	if cur := r.URL.Query().Get("cursor"); cur != "" {
		if i := slices.IndexFunc(rows, func(p store.NodeProvision) bool { return p.ID == cur }); i >= 0 {
			start = i + 1
		}
	}
	out := hubServersBlock{Items: []hubServer{}}
	for _, p := range rows {
		switch hubServerState(p) {
		case hubServerCreating, hubServerActive, hubServerUnknown:
			out.ActiveCount++
		}
	}
	for i := start; i < len(rows); i++ {
		if len(out.Items) == limit {
			out.NextCursor = out.Items[len(out.Items)-1].ProvisionID
			break
		}
		p := rows[i]
		s := hubServer{
			ProvisionID: p.ID, NodeID: p.NodeID, Name: p.Name, Region: p.Region, Size: p.Size, State: hubServerState(p),
			HourlyPriceMicros: int64(float64(p.PriceMonthlyMicros) / hoursPerMonth), Currency: p.PriceCurrency,
			MonthlyEstimateMicro: p.PriceMonthlyMicros, CreatedAt: p.CreatedAt.UTC(), Actor: hubActor(p), CountedInBudget: spendHeld(p),
		}
		if !p.ReleasedAt.IsZero() {
			at := p.ReleasedAt.UTC()
			s.ReleasedAt = &at
		}
		out.Items = append(out.Items, s)
	}
	return out
}

// hubSpend reuses committedMicros and budgetPercentState so the numbers match GET /api/v1/spend-budgets/summary.
func (rt *Router) hubSpend(r *http.Request, out *nodeProviderHubResponse, provider string, all, visible []store.NodeProvision, root bool, who spendRequester) {
	ctx := r.Context()
	warnDefault := rt.tunableInt(ctx, runtimesettings.KeyProvisionBudgetWarnPercent, "APP_PROVISION_BUDGET_WARN_PERCENT", defaultBudgetWarnPercent)
	if st := rt.spendStore(); st != nil {
		if budgets, err := st.ListSpendBudgets(ctx); err == nil {
			for _, b := range budgets {
				if (b.Provider != "" && b.Provider != provider) || !visibleBudget(root, b, who) {
					continue
				}
				used, _, _ := committedMicros(b, all)
				_, state := budgetPercentState(b, used, warnDefault)
				if state == spendStateLocked {
					state = "blocked"
				}
				threshold := b.WarnThresholdPercent
				if threshold == 0 {
					threshold = warnDefault
				}
				out.Spend.Budgets = append(out.Spend.Budgets, hubBudget{ID: b.ID, Scope: describeScope(b), LimitMicros: b.AmountMicros, UsedMicros: used, WarnPercent: threshold, State: state})
				if out.Spend.Currency == "" {
					out.Spend.Currency = b.Currency
				}
			}
		}
	}
	if out.Spend.Currency == "" {
		for _, p := range visible {
			if spendHeld(p) && p.PriceCurrency != "" {
				out.Spend.Currency = p.PriceCurrency
				break
			}
		}
	}
	for _, p := range visible {
		if !spendHeld(p) {
			continue
		}
		out.Spend.CountedServers++
		if hubServerState(p) == hubServerUnknown {
			out.Spend.UnknownOutcomeServers++
		}
	}
	pseudo := store.SpendBudget{ScopeType: store.SpendScopeInstance, Provider: provider, Currency: out.Spend.Currency}
	out.Spend.CommittedMicros, _, _ = committedMicros(pseudo, visible)
	out.Spend.HourlyBurnMicros = int64(float64(out.Spend.CommittedMicros) / hoursPerMonth)
}

func hubMessage(s string) string {
	s = plugin.SanitizeDisplayText(strings.Join(strings.Fields(s), " "))
	if r := []rune(s); len(r) > hubMessageMax {
		s = string(r[:hubMessageMax])
	}
	return s
}

func (rt *Router) hubActivity(ctx context.Context, visible []store.NodeProvision, budgets []hubBudget) []hubActivity {
	var ev []hubActivity
	for _, p := range visible {
		outcome := "ok"
		switch hubServerState(p) {
		case hubServerFailed:
			outcome = "failed"
		case hubServerUnknown:
			outcome = hubServerUnknown
		}
		ev = append(ev, hubActivity{Kind: "provision.created", Outcome: outcome, At: p.CreatedAt.UTC(), Actor: hubActor(p), Message: hubMessage(p.Name + " " + p.FailureReason)})
		if !p.ReleasedAt.IsZero() {
			ev = append(ev, hubActivity{Kind: "provision.released", Outcome: "ok", At: p.ReleasedAt.UTC(), Actor: hubActor(p), Message: hubMessage(p.Name)})
		} else if p.Status == store.NodeProvisionStatusDestroyed {
			ev = append(ev, hubActivity{Kind: "provision.destroyed", Outcome: "ok", At: p.UpdatedAt.UTC(), Actor: hubActor(p), Message: hubMessage(p.Name)})
		}
	}
	if lister, ok := rt.nodeProvisions.(spendEventLister); ok {
		for _, b := range budgets {
			events, err := lister.ListSpendBudgetEvents(ctx, b.ID, hubActivityLimit)
			if err != nil {
				continue
			}
			for _, e := range events {
				outcome := "ok"
				switch e.Event {
				case store.SpendEventWarn:
					outcome = "warning"
				case store.SpendEventLocked, store.SpendEventRefused:
					outcome = "blocked"
				}
				ev = append(ev, hubActivity{Kind: "spend." + e.Event, Outcome: outcome, At: e.CreatedAt.UTC(), Message: hubMessage(e.Detail)})
			}
		}
	}
	slices.SortStableFunc(ev, func(a, b hubActivity) int { return b.At.Compare(a.At) })
	if len(ev) > hubActivityLimit {
		ev = ev[:hubActivityLimit]
	}
	if ev == nil {
		return []hubActivity{}
	}
	return ev
}

// hubActions never reads more than the caller's abilities and the plugin state, so a viewer sees data with every action false.
func (rt *Router) hubActions(r *http.Request, out nodeProviderHubResponse, root bool) hubActions {
	sensitive := rt.callerHasAbility(r, AbilityWriteSensitive)
	usable := out.Plugin == nil || out.Plugin.Enabled
	a := hubActions{
		CanAddServer:        root && usable && out.Credential.Stored,
		CanRotateCredential: sensitive && usable,
		CanDisconnect:       sensitive && out.Credential.Stored,
	}
	if out.Plugin != nil {
		a.CanUpdate = root && out.Plugin.UpdateAvailable
		a.CanUninstall = root
	}
	return a
}
