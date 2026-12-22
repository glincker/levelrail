package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// spendBackfillBatch bounds the provider lookups one budget save may make.
const spendBackfillBatch = 20

// spendBudgetNote is shown with every summary: the lock counts our own tracked servers, so the provider side limit stays the real backstop.
const spendBudgetNote = "Committed spend is the full monthly price of the servers Levelrail tracks, not the provider bill. Keep a spend limit at the provider as the real backstop."

type spendBudgetResource struct {
	ID                   string `json:"id"`
	ScopeType            string `json:"scope_type"`
	ScopeID              string `json:"scope_id"`
	Provider             string `json:"provider"`
	Period               string `json:"period"`
	Amount               string `json:"amount"`
	Currency             string `json:"currency"`
	Enforcement          string `json:"enforcement"`
	WarnThresholdPercent int    `json:"warn_threshold_percent"`
	MaxPricePerServer    string `json:"max_price_per_server"`
	Note                 string `json:"note"`
	Version              int    `json:"version"`
	CreatedBy            string `json:"created_by"`
	UpdatedBy            string `json:"updated_by"`
	CreatedAt            string `json:"created_at"`
	UpdatedAt            string `json:"updated_at"`
}

func toSpendBudgetResource(b store.SpendBudget) spendBudgetResource {
	// ref: f5846de2e635
	return spendBudgetResource{
		ID: b.ID, ScopeType: b.ScopeType, ScopeID: b.ScopeID, Provider: b.Provider, Period: b.Period,
		Amount: formatMicros(b.AmountMicros), Currency: b.Currency, Enforcement: b.Enforcement,
		WarnThresholdPercent: b.WarnThresholdPercent, MaxPricePerServer: formatMicros(b.MaxPricePerServerMicros),
		Note: b.Note, Version: b.Version, CreatedBy: b.CreatedBy, UpdatedBy: b.UpdatedBy,
		CreatedAt: b.CreatedAt.UTC().Format(time.RFC3339), UpdatedAt: b.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

type spendBudgetPutRequest struct {
	ScopeType            string `json:"scope_type"`
	ScopeID              string `json:"scope_id"`
	Provider             string `json:"provider"`
	Amount               string `json:"amount"`
	Currency             string `json:"currency"`
	Enforcement          string `json:"enforcement"`
	WarnThresholdPercent int    `json:"warn_threshold_percent"`
	MaxPricePerServer    string `json:"max_price_per_server"`
	Note                 string `json:"note"`
	// Version is the version the caller last read; a stale one gets 409. Zero skips the check.
	Version int `json:"version"`
}

type spendServerResource struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Size         string `json:"size"`
	Provider     string `json:"provider"`
	MonthlyPrice string `json:"monthly_price"`
	Currency     string `json:"currency"`
	CreatedAt    string `json:"created_at"`
}

type spendSummaryRow struct {
	BudgetID          string                `json:"budget_id"`
	ScopeType         string                `json:"scope_type"`
	ScopeID           string                `json:"scope_id"`
	Provider          string                `json:"provider"`
	Amount            string                `json:"amount"`
	Currency          string                `json:"currency"`
	Committed         string                `json:"committed"`
	Remaining         string                `json:"remaining"`
	Percent           int                   `json:"percent"`
	State             string                `json:"state"`
	Enforcement       string                `json:"enforcement"`
	Version           int                   `json:"version"`
	UnpricedServers   int                   `json:"unpriced_servers"`
	Servers           []spendServerResource `json:"servers"`
	ServersRestricted bool                  `json:"servers_restricted"`
	// Applies is false for a budget an admin can see but their own creates never count against.
	Applies bool `json:"applies"`
}

type spendSummaryResponse struct {
	Note   string            `json:"note"`
	Scopes []spendSummaryRow `json:"scopes"`
}

const (
	spendStateOK      = "ok"
	spendStateWarning = "warning"
	spendStateLocked  = "locked"
	spendStateUnset   = "unset"
)

// spendBudgetMaxMicros is the sanity ceiling for an amount, read live from the runtime setting.
func (rt *Router) spendBudgetMaxMicros(r *http.Request) int64 {
	raw := defaultBudgetMaxValue
	if rt.runtimeSettings != nil {
		if v := strings.TrimSpace(rt.runtimeSettings.String(r.Context(), runtimesettings.KeyProvisionBudgetMaxValue)); v != "" {
			raw = v
		}
	}
	m, ok := parseMicros(raw)
	if !ok || m <= 0 {
		m, _ = parseMicros(defaultBudgetMaxValue)
	}
	return m
}

func validCurrency(c string) bool {
	if len(c) != 3 {
		return false
	}
	for _, ch := range c {
		if ch < 'A' || ch > 'Z' {
			return false
		}
	}
	return true
}

// visibleBudget reports whether the caller may see a budget: root sees all, others their own team, the instance total and, unless their token or switcher is limited to some teams, their own user.
func visibleBudget(root bool, b store.SpendBudget, who spendRequester) bool {
	if root {
		return true
	}
	switch b.ScopeType {
	case store.SpendScopeInstance:
		return true
	case store.SpendScopeTeam:
		for _, t := range who.TeamIDs {
			if b.ScopeID == t {
				return true
			}
		}
	case store.SpendScopeUser:
		return !who.Narrowed && who.userID() != "" && b.ScopeID == who.userID()
	}
	return false
}

// handleListSpendBudgets lists the spend budgets the caller may see: all for an admin, else the instance total plus their own team and user.
func (rt *Router) handleListSpendBudgets(w http.ResponseWriter, r *http.Request) {
	st := rt.spendStore()
	if st == nil {
		writeJSON(w, http.StatusOK, map[string]any{"items": []spendBudgetResource{}})
		return
	}
	all, err := st.ListSpendBudgets(r.Context())
	if err != nil {
		rt.logger.Error("api: list spend budgets failed", "error", err.Error())
		writeError(w, http.StatusInternalServerError, "could not list spend budgets")
		return
	}
	root := rt.callerHasAbility(r, AbilityRoot)
	who, werr := rt.readRequesterFor(r)
	if werr != nil {
		rt.logger.Error("api: list spend budgets: resolve requester failed", "error", werr.Error())
		writeError(w, http.StatusInternalServerError, "could not resolve who is asking")
		return
	}
	items := make([]spendBudgetResource, 0, len(all))
	for _, b := range all {
		if visibleBudget(root, b, who) {
			items = append(items, toSpendBudgetResource(b))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handlePutSpendBudget creates or updates the spend budget of one scope and provider; a stale version is refused with 409.
func (rt *Router) handlePutSpendBudget(w http.ResponseWriter, r *http.Request) {
	st := rt.spendStore()
	if st == nil {
		writeError(w, http.StatusServiceUnavailable, "spend budgets are not available")
		return
	}
	req, ok := decodeJSON[spendBudgetPutRequest](w, r, 16<<10, decodeStrict())
	if !ok {
		return
	}
	b, msg := rt.spendBudgetFromRequest(r, req)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	_, actor, actorName, _ := rt.currentActor(r)
	if actor == "" {
		actor = actorName
	}
	now := time.Now()
	id, err := randomSpendID("bud_")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create spend budget")
		return
	}
	b.ID, b.Period, b.CreatedBy, b.UpdatedBy, b.CreatedAt, b.UpdatedAt = id, store.SpendPeriodMonthly, actor, actor, now, now
	saved, err := st.PutSpendBudget(r.Context(), b, req.Version)
	switch {
	case errors.Is(err, store.ErrSpendBudgetVersionConflict):
		writeError(w, http.StatusConflict, "this budget changed since you loaded it, reload and try again")
		return
	case err != nil:
		rt.logger.Error("api: save spend budget failed", "error", err.Error())
		writeError(w, http.StatusInternalServerError, "could not save spend budget")
		return
	}
	rt.recordSpendEvent(r.Context(), store.SpendBudgetEvent{BudgetID: saved.ID, Event: store.SpendEventChanged, Detail: auditDetailJSON(map[string]string{
		"action": "set", "amount": formatMicros(saved.AmountMicros), "currency": saved.Currency, "enforcement": saved.Enforcement, "version": strconv.Itoa(saved.Version), "actor": actor,
	})})
	rt.backfillUnpricedServers(r.Context(), saved)
	writeJSON(w, http.StatusOK, toSpendBudgetResource(saved))
}

// backfillUnpricedServers prices held servers that predate price snapshots from the provider's current size list, best effort: a server the provider cannot price stays unpriced.
func (rt *Router) backfillUnpricedServers(ctx context.Context, b store.SpendBudget) {
	setter, ok := rt.nodeProvisions.(interface {
		SetNodeProvisionPrice(ctx context.Context, id string, micros int64, currency string) error
	})
	if !ok {
		return
	}
	rows, err := rt.nodeProvisions.ListNodeProvisions(ctx)
	if err != nil {
		return
	}
	done := 0
	sizes := map[string][]provision.Size{}
	for _, p := range rows {
		if p.PriceMonthlyMicros > 0 || !rowInScope(b, p) || p.Provider == "" || p.Size == "" {
			continue
		}
		if done >= spendBackfillBatch {
			return
		}
		done++
		prov, ok, _, _ := rt.resolveProvisionerForRow(ctx, p)
		if !ok {
			continue
		}
		key := p.Provider + "\x00" + p.AccountID + "\x00" + p.Region
		list, seen := sizes[key]
		if !seen {
			list, err = prov.ListSizes(ctx, p.Region)
			if err != nil {
				list = nil
			}
			sizes[key] = list
		}
		if price := sizePriceOf(list, p.Size); price.Known {
			if err := setter.SetNodeProvisionPrice(ctx, p.ID, price.Micros, price.Currency); err != nil {
				rt.logger.Warn("api: spend backfill price failed", "provision_id", p.ID, "error", err.Error())
			}
		}
	}
}

// spendBudgetFromRequest validates a write and returns the budget or a message for the 400.
func (rt *Router) spendBudgetFromRequest(r *http.Request, req spendBudgetPutRequest) (store.SpendBudget, string) {
	var b store.SpendBudget
	b.ScopeType, b.ScopeID = strings.TrimSpace(req.ScopeType), strings.TrimSpace(req.ScopeID)
	switch b.ScopeType {
	case store.SpendScopeInstance:
		if b.ScopeID != "" {
			return b, "an instance budget takes no scope_id"
		}
	case store.SpendScopeTeam, store.SpendScopeUser:
		if b.ScopeID == "" || len(b.ScopeID) > 128 {
			return b, "scope_id is required for a team or user budget"
		}
	default:
		return b, "scope_type must be instance, team or user"
	}
	b.Provider = strings.TrimSpace(req.Provider)
	if len(b.Provider) > 64 || strings.ContainsAny(b.Provider, " \t\n/") {
		return b, "provider is not a valid provider id"
	}
	amount, ok := parseMicros(req.Amount)
	if !ok {
		return b, "amount must be a decimal number such as 150 or 49.90"
	}
	ceiling := rt.spendBudgetMaxMicros(r)
	if amount > ceiling {
		return b, "amount is above the highest allowed budget, see provision.budget_max_value"
	}
	b.AmountMicros = amount
	if strings.TrimSpace(req.MaxPricePerServer) != "" {
		m, ok := parseMicros(req.MaxPricePerServer)
		if !ok || m > ceiling {
			return b, "max_price_per_server must be a decimal number within the highest allowed budget"
		}
		b.MaxPricePerServerMicros = m
	}
	b.Currency = strings.ToUpper(strings.TrimSpace(req.Currency))
	if !validCurrency(b.Currency) {
		return b, "currency must be a 3 letter code such as USD"
	}
	b.Enforcement = strings.TrimSpace(req.Enforcement)
	if b.Enforcement == "" {
		b.Enforcement = store.SpendEnforcementLock
	}
	if b.Enforcement != store.SpendEnforcementLock && b.Enforcement != store.SpendEnforcementWarn {
		return b, "enforcement must be lock or warn"
	}
	if req.WarnThresholdPercent < 0 || req.WarnThresholdPercent > 100 {
		return b, "warn_threshold_percent must be between 0 and 100"
	}
	b.WarnThresholdPercent = req.WarnThresholdPercent
	if len(req.Note) > 500 {
		return b, "note is too long"
	}
	b.Note = req.Note
	if req.Version < 0 {
		return b, "version must not be negative"
	}
	return b, ""
}

// handleDeleteSpendBudget removes one spend budget by id.
func (rt *Router) handleDeleteSpendBudget(w http.ResponseWriter, r *http.Request) {
	st := rt.spendStore()
	if st == nil {
		writeError(w, http.StatusServiceUnavailable, "spend budgets are not available")
		return
	}
	id := r.PathValue("id")
	old, err := st.GetSpendBudget(r.Context(), id)
	if errors.Is(err, store.ErrSpendBudgetNotFound) {
		writeError(w, http.StatusNotFound, "spend budget not found")
		return
	}
	if err == nil {
		err = st.DeleteSpendBudget(r.Context(), id)
	}
	if err != nil && !errors.Is(err, store.ErrSpendBudgetNotFound) {
		rt.logger.Error("api: delete spend budget failed", "error", err.Error())
		writeError(w, http.StatusInternalServerError, "could not delete spend budget")
		return
	}
	rt.recordSpendEvent(r.Context(), store.SpendBudgetEvent{BudgetID: id, Event: store.SpendEventChanged, Detail: auditDetailJSON(map[string]string{
		"action": "delete", "scope_type": old.ScopeType, "scope_id": old.ScopeID, "provider": old.Provider,
	})})
	w.WriteHeader(http.StatusNoContent)
}

// handleSpendBudgetSummary returns committed spend, remaining room and state per visible scope, with the servers counted for scopes the caller may see.
func (rt *Router) handleSpendBudgetSummary(w http.ResponseWriter, r *http.Request) {
	out := spendSummaryResponse{Note: spendBudgetNote, Scopes: []spendSummaryRow{}}
	st := rt.spendStore()
	if st == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	all, err := st.ListSpendBudgets(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read spend budgets")
		return
	}
	rows, err := rt.nodeProvisions.ListNodeProvisions(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read servers")
		return
	}
	root := rt.callerHasAbility(r, AbilityRoot)
	who, werr := rt.readRequesterFor(r)
	if werr != nil {
		rt.logger.Error("api: spend summary: resolve requester failed", "error", werr.Error())
		writeError(w, http.StatusInternalServerError, "could not resolve who is asking")
		return
	}
	// The switcher narrows what is shown, never what a create is charged against.
	charged, werr := rt.provisionRequesterFor(r)
	if werr != nil {
		rt.logger.Error("api: spend summary: resolve requester failed", "error", werr.Error())
		writeError(w, http.StatusInternalServerError, "could not resolve who is asking")
		return
	}
	warnDefault := rt.tunableInt(r.Context(), runtimesettings.KeyProvisionBudgetWarnPercent, "APP_PROVISION_BUDGET_WARN_PERCENT", defaultBudgetWarnPercent)
	hasInstance := false
	for _, b := range all {
		if b.ScopeType == store.SpendScopeInstance && b.Provider == "" {
			hasInstance = true
		}
		if !visibleBudget(root, b, who) {
			continue
		}
		row := summaryRowFor(b, rows, warnDefault, root)
		row.Applies = budgetAppliesToCaller(b, charged)
		out.Scopes = append(out.Scopes, row)
	}
	if !hasInstance {
		out.Scopes = append(out.Scopes, spendSummaryRow{ScopeType: store.SpendScopeInstance, State: spendStateUnset, Applies: true, Servers: []spendServerResource{}, ServersRestricted: !root})
	}
	writeJSON(w, http.StatusOK, out)
}

// budgetAppliesToCaller checks every team of the caller, since a create may be charged to any of them.
func budgetAppliesToCaller(b store.SpendBudget, who spendRequester) bool {
	for _, t := range who.TeamIDs {
		who.TeamID = t
		if budgetApplies(b, b.Provider, who) {
			return true
		}
	}
	return budgetApplies(b, b.Provider, who)
}

func summaryRowFor(b store.SpendBudget, rows []store.NodeProvision, warnDefault int, root bool) spendSummaryRow {
	committed, unpriced, counted := committedMicros(b, rows)
	row := spendSummaryRow{
		BudgetID: b.ID, ScopeType: b.ScopeType, ScopeID: b.ScopeID, Provider: b.Provider,
		Amount: formatMicros(b.AmountMicros), Currency: b.Currency, Committed: formatMicros(committed),
		Enforcement: b.Enforcement, Version: b.Version, UnpricedServers: unpriced, Servers: []spendServerResource{},
	}
	remaining := b.AmountMicros - committed
	if remaining < 0 {
		remaining = 0
	}
	row.Remaining = formatMicros(remaining)
	row.Percent, row.State = budgetPercentState(b, committed, warnDefault)
	// Server detail of the whole instance is for admins; a team or user scope shows its own servers to its members.
	if b.ScopeType == store.SpendScopeInstance && !root {
		row.ServersRestricted = true
		return row
	}
	for _, p := range counted {
		row.Servers = append(row.Servers, spendServerResource{
			ID: p.ID, Name: p.Name, Size: p.Size, Provider: p.Provider, MonthlyPrice: formatMicros(p.PriceMonthlyMicros),
			Currency: p.PriceCurrency, CreatedAt: p.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
	return row
}

// budgetPercentState is the one place that turns committed spend into a percent and ok, warning or locked.
func budgetPercentState(b store.SpendBudget, committed int64, warnDefault int) (int, string) {
	percent := 0
	if b.AmountMicros > 0 {
		percent = int(committed * 100 / b.AmountMicros)
	}
	threshold := b.WarnThresholdPercent
	if threshold == 0 {
		threshold = warnDefault
	}
	switch {
	case committed >= b.AmountMicros:
		return percent, spendStateLocked
	case percent >= threshold:
		return percent, spendStateWarning
	}
	return percent, spendStateOK
}
