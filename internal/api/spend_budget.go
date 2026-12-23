package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Stable refusal codes of the spend lock.
const (
	spendCodeExceeded       = "budget_exceeded"
	spendCodePriceUnknown   = "budget_price_unknown"
	spendCodeCurrency       = "budget_currency_mismatch"
	spendCodeRateLimited    = "create_rate_limited"
	spendCodeRequired       = "budget_required"
	spendCodeServerPrice    = "budget_server_price_exceeded"
	spendCodeUnpriced       = "budget_unpriced_servers"
	spendCodeTeamRequired   = "team_required"
	spendCodeTeamForbidden  = "team_forbidden"
	spendCodeRequesterFail  = "spend_requester_unresolved"
	auditActionSpendRefused = "node_provision.budget_refused"
	auditActionSpendCreated = "node_provision.created_priced"

	defaultBudgetWarnPercent       = 80
	defaultMaxCreatesPerHour       = 10
	defaultBudgetMaxValue          = "100000"
	spendMicros              int64 = 1_000_000
)

// spendBudgetStore is what the spend lock needs from the store, asserted off the provision store.
type spendBudgetStore interface {
	PutSpendBudget(ctx context.Context, b store.SpendBudget, expectVersion int) (store.SpendBudget, error)
	AddSpendBudgetEvent(ctx context.Context, e store.SpendBudgetEvent) error
	GetSpendBudget(ctx context.Context, id string) (store.SpendBudget, error)
	ListSpendBudgets(ctx context.Context) ([]store.SpendBudget, error)
	DeleteSpendBudget(ctx context.Context, id string) error
}

func (rt *Router) spendStore() spendBudgetStore {
	// ref: 47c1e1e72e45
	s, _ := rt.nodeProvisions.(spendBudgetStore)
	return s
}

// parseMicros reads a plain non-negative decimal into millionths, rounding half up past six places, so money never touches a float.
func parseMicros(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 18 {
		return 0, false
	}
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" && frac == "" {
		return 0, false
	}
	for _, part := range []string{whole, frac} {
		for _, c := range part {
			if c < '0' || c > '9' {
				return 0, false
			}
		}
	}
	w := int64(0)
	if whole != "" {
		n, err := strconv.ParseInt(whole, 10, 64)
		// One unit of headroom keeps the fraction and the rounding step from overflowing.
		if err != nil || n > math.MaxInt64/spendMicros-1 {
			return 0, false
		}
		w = n
	}
	round := false
	if len(frac) > 6 {
		round = frac[6] >= '5'
		frac = frac[:6]
	}
	for len(frac) < 6 {
		frac += "0"
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, false
	}
	total := w*spendMicros + f
	if round {
		total++
	}
	return total, true
}

// formatMicros renders millionths as a decimal string with no trailing zeros.
func formatMicros(v int64) string {
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	s := fmt.Sprintf("%s%d.%06d", sign, v/spendMicros, v%spendMicros)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

// sizePrice is the listed monthly price of the chosen size, known only when positive.
type sizePrice struct {
	Known    bool
	Micros   int64
	Currency string
}

func randomSpendID(prefix string) (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate %sid: %w", prefix, err)
	}
	return prefix + base64.RawURLEncoding.EncodeToString(buf), nil
}

func (rt *Router) lookupSizePrice(ctx context.Context, p NodeProvisioner, region, size string) sizePrice {
	sizes, err := p.ListSizes(ctx, region)
	if err != nil {
		return sizePrice{}
	}
	return sizePriceOf(sizes, size)
}

func sizePriceOf(sizes []provision.Size, id string) sizePrice {
	for _, s := range sizes {
		if s.ID != id {
			continue
		}
		m, ok := parseMicros(s.PriceMonthly)
		cur := strings.ToUpper(strings.TrimSpace(s.Currency))
		if !ok || m <= 0 || cur == "" {
			return sizePrice{}
		}
		return sizePrice{Known: true, Micros: m, Currency: cur}
	}
	return sizePrice{}
}

// spendRequester is who asked for a server, resolved once per request.
type spendRequester struct {
	// ActorType and ActorID are the stable identity stored on the row; a token owned by a user is recorded as that user.
	ActorType string
	ActorID   string
	// TeamID is the team the create is charged to once resolved; TeamIDs is every team the caller belongs to.
	TeamID  string
	TeamIDs []string
	// PrincipalType and PrincipalID are the authenticated caller as seen, kept for the audit trail.
	PrincipalType string
	PrincipalID   string
	// Narrowed is true when the caller's token or team switcher hid some of their teams, so reads must not fall back to "own" rows.
	Narrowed bool
}

// userID is the user a user scoped budget charges, empty for a token with no owner or the worker.
func (w spendRequester) userID() string {
	if w.ActorType == store.PrincipalTypeUser {
		return w.ActorID
	}
	return ""
}

// spendRefusalBody is the typed 409 body: stable code, the scope that blocked, and numbers only.
type spendRefusalBody struct {
	Error     string `json:"error"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	ScopeType string `json:"scope_type,omitempty"`
	ScopeID   string `json:"scope_id,omitempty"`
	BudgetID  string `json:"budget_id,omitempty"`
	Provider  string `json:"provider,omitempty"`
	Currency  string `json:"currency,omitempty"`
	Committed string `json:"committed,omitempty"`
	Budget    string `json:"budget,omitempty"`
	Projected string `json:"projected,omitempty"`
	Unpriced  int    `json:"unpriced_servers,omitempty"`
	RequestID string `json:"request_id,omitempty"`
}

func (b spendRefusalBody) failure() *provisionFailure {
	return &provisionFailure{Status: http.StatusConflict, Msg: b.Message, Body: b, Code: b.Code}
}

// budgetApplies reports whether a budget covers this create.
func budgetApplies(b store.SpendBudget, provider string, who spendRequester) bool {
	if b.Provider != "" && b.Provider != provider {
		return false
	}
	switch b.ScopeType {
	case store.SpendScopeInstance:
		return true
	case store.SpendScopeTeam:
		return who.TeamID != "" && b.ScopeID == who.TeamID
	case store.SpendScopeUser:
		return who.userID() != "" && b.ScopeID == who.userID()
	}
	// A project scope is reserved: no budget carries it yet, so it never applies.
	return false
}

// rowInScope reports whether a held server counts toward a budget.
func rowInScope(b store.SpendBudget, p store.NodeProvision) bool {
	if !spendHeld(p) {
		return false
	}
	if b.Provider != "" && b.Provider != p.Provider {
		return false
	}
	switch b.ScopeType {
	case store.SpendScopeTeam:
		return p.TeamID == b.ScopeID
	case store.SpendScopeUser:
		return p.ActorType == store.PrincipalTypeUser && p.ActorID == b.ScopeID
	}
	return true
}

// committedMicros sums the price snapshots of the held servers of a budget; servers with no usable snapshot are counted apart.
func committedMicros(b store.SpendBudget, rows []store.NodeProvision) (sum int64, unpriced int, counted []store.NodeProvision) {
	for _, p := range rows {
		if !rowInScope(b, p) {
			continue
		}
		counted = append(counted, p)
		m := p.PriceMonthlyMicros
		if m <= 0 || !strings.EqualFold(p.PriceCurrency, b.Currency) {
			unpriced++
			continue
		}
		sum += m
	}
	return sum, unpriced, counted
}

// spendHeld reports whether a row still counts as spend: a server exists or may exist. Only a confirmed gone row is released.
func spendHeld(p store.NodeProvision) bool {
	if !p.ReleasedAt.IsZero() {
		return false
	}
	if p.Status == store.NodeProvisionStatusFailed && strings.HasSuffix(p.FailureReason, store.NodeProvisionOutcomeUnknownNote) {
		return true
	}
	return provisionCountsAgainstCap(p)
}

func builtinProvider(provider string) bool { return isKnownNodeProvider(provider) }

// spendVerdict is the outcome of every applicable budget for one create.
type spendVerdict struct {
	Refusal *provisionFailure
	Notices []string
	// Events are the warn and locked crossings this create causes, written once the row is saved.
	Events []store.SpendBudgetEvent
}

// checkSpendBudgets applies every budget that covers the create. The most restrictive refusal wins and names its scope.
// The caller holds nodeProvisionGuardMu so the check and the insert are one step.
func (rt *Router) checkSpendBudgets(ctx context.Context, provider string, price sizePrice, who spendRequester) (spendVerdict, error) {
	var budgets []store.SpendBudget
	if st := rt.spendStore(); st != nil {
		all, err := st.ListSpendBudgets(ctx)
		if err != nil {
			return spendVerdict{}, fmt.Errorf("list spend budgets: %w", err)
		}
		for _, b := range all {
			if budgetApplies(b, provider, who) {
				budgets = append(budgets, b)
			}
		}
	}
	instance := false
	for _, b := range budgets {
		if b.ScopeType == store.SpendScopeInstance {
			instance = true
		}
	}
	if !instance && !builtinProvider(provider) {
		return spendVerdict{Refusal: spendRefusalBody{
			Error: "no spend budget set", Code: spendCodeRequired, Provider: provider,
			Message: "this provider has no spend budget: set an instance budget for it before creating servers",
		}.failure()}, nil
	}
	if len(budgets) == 0 {
		return spendVerdict{}, nil
	}
	rows, err := rt.nodeProvisions.ListNodeProvisions(ctx)
	if err != nil {
		return spendVerdict{}, fmt.Errorf("list node provisions: %w", err)
	}
	now := time.Now()
	limit := rt.tunableInt(ctx, runtimesettings.KeyProvisionMaxCreatesPerHour, "APP_PROVISION_MAX_CREATES_PER_HOUR", defaultMaxCreatesPerHour)
	recent := 0
	for _, p := range rows {
		if now.Sub(p.CreatedAt) < time.Hour {
			recent++
		}
	}
	var v spendVerdict
	if recent >= limit {
		return spendVerdict{Refusal: spendRefusalBody{
			Error: "too many creates", Code: spendCodeRateLimited,
			Message: fmt.Sprintf("%d servers were created in the last hour, the limit is %d, wait or raise provision.max_creates_per_hour", recent, limit),
		}.failure()}, nil
	}
	var worst *spendRefusalBody
	worstRank, worstOver := -1, int64(-1)
	consider := func(r spendRefusalBody, rank int, over int64) {
		if rank > worstRank || (rank == worstRank && over > worstOver) {
			rr := r
			worst, worstRank, worstOver = &rr, rank, over
		}
	}
	for _, b := range budgets {
		base := spendRefusalBody{BudgetID: b.ID, ScopeType: b.ScopeType, ScopeID: b.ScopeID, Provider: b.Provider, Currency: b.Currency}
		lock := b.Enforcement != store.SpendEnforcementWarn
		deny := func(code, msg string, rank int, over int64, mut func(*spendRefusalBody)) {
			r := base
			r.Error, r.Code, r.Message = msg, code, msg
			if mut != nil {
				mut(&r)
			}
			if lock {
				consider(r, rank, over)
				return
			}
			v.Notices = append(v.Notices, code+":"+b.ScopeType)
		}
		if _, unpriced, _ := committedMicros(b, rows); unpriced > 0 {
			deny(spendCodeUnpriced, fmt.Sprintf("%d held servers have no usable price, so the committed spend is unknown", unpriced), 4, 0, func(r *spendRefusalBody) { r.Unpriced = unpriced })
			continue
		}
		if !price.Known {
			deny(spendCodePriceUnknown, "the provider lists no usable price for this size, so the budget cannot be checked", 3, 0, nil)
			continue
		}
		if !strings.EqualFold(price.Currency, b.Currency) {
			deny(spendCodeCurrency, fmt.Sprintf("the size is priced in %s but the budget is in %s", price.Currency, b.Currency), 2, 0, nil)
			continue
		}
		if capM := b.MaxPricePerServerMicros; capM > 0 && price.Micros > capM {
			deny(spendCodeServerPrice, fmt.Sprintf("one server costs %s per month, above the per server limit of %s", formatMicros(price.Micros), formatMicros(capM)), 1, price.Micros-capM, func(r *spendRefusalBody) {
				r.Budget = formatMicros(capM)
				r.Projected = formatMicros(price.Micros)
			})
		}
		committed, _, _ := committedMicros(b, rows)
		projected := committed + price.Micros
		if projected > b.AmountMicros {
			deny(spendCodeExceeded, fmt.Sprintf("%s budget reached: %s committed of %s %s per month", describeScope(b), formatMicros(committed), formatMicros(b.AmountMicros), b.Currency), 0, projected-b.AmountMicros, func(r *spendRefusalBody) {
				r.Committed, r.Budget, r.Projected = formatMicros(committed), formatMicros(b.AmountMicros), formatMicros(projected)
			})
			continue
		}
		threshold := b.WarnThresholdPercent
		if threshold == 0 {
			threshold = rt.tunableInt(ctx, runtimesettings.KeyProvisionBudgetWarnPercent, "APP_PROVISION_BUDGET_WARN_PERCENT", defaultBudgetWarnPercent)
		}
		switch {
		case projected == b.AmountMicros:
			v.Events = append(v.Events, spendEventFor(b, store.SpendEventLocked, committed, projected))
		case b.AmountMicros > 0 && projected*100/b.AmountMicros >= int64(threshold) && committed*100/b.AmountMicros < int64(threshold):
			v.Events = append(v.Events, spendEventFor(b, store.SpendEventWarn, committed, projected))
		}
	}
	if worst != nil {
		v.Refusal = worst.failure()
	}
	sort.Strings(v.Notices)
	return v, nil
}

func spendEventFor(b store.SpendBudget, event string, committed, projected int64) store.SpendBudgetEvent {
	detail := map[string]string{"committed": formatMicros(committed), "projected": formatMicros(projected), "budget": formatMicros(b.AmountMicros), "currency": b.Currency}
	return store.SpendBudgetEvent{BudgetID: b.ID, Event: event, Detail: auditDetailJSON(detail)}
}

func describeScope(b store.SpendBudget) string {
	switch b.ScopeType {
	case store.SpendScopeTeam:
		return "team " + b.ScopeID
	case store.SpendScopeUser:
		return "user " + b.ScopeID
	}
	if b.Provider != "" {
		return "instance " + b.Provider
	}
	return "instance"
}

// provisionRequesterFor resolves who asked and every team they belong to. An error means the identity could not be resolved, so a budget must not be skipped.
func (rt *Router) provisionRequesterFor(r *http.Request) (spendRequester, error) {
	ptype, id, _, ok := rt.currentActor(r)
	if !ok {
		return spendRequester{}, nil
	}
	who := spendRequester{ActorType: ptype, ActorID: id, PrincipalType: ptype, PrincipalID: id}
	if ptype == store.PrincipalTypeToken && rt.tokens != nil {
		// A token owned by a user is charged to that user, an ownerless one stays a token.
		rec, err := rt.tokens.GetAPITokenByID(r.Context(), id)
		if err != nil {
			return who, fmt.Errorf("look up token owner: %w", err)
		}
		if rec != nil && rec.OwnerUserID != "" {
			who.ActorType, who.ActorID = store.PrincipalTypeUser, rec.OwnerUserID
		}
	}
	db := rt.teamDB()
	if db == nil || who.userID() == "" {
		return who, nil
	}
	roles, err := db.UserTeamRoles(r.Context(), who.userID())
	if err != nil {
		return who, fmt.Errorf("look up teams: %w", err)
	}
	if len(roles) == 0 {
		return who, nil
	}
	ids := make([]string, 0, len(roles))
	for t := range roles {
		ids = append(ids, t)
	}
	sort.Slice(ids, func(i, j int) bool {
		if (ids[i] == store.DefaultTeamID) != (ids[j] == store.DefaultTeamID) {
			return ids[j] == store.DefaultTeamID
		}
		return ids[i] < ids[j]
	})
	who.TeamIDs, who.TeamID = ids, ids[0]
	return who, nil
}

// readRequesterFor is provisionRequesterFor limited to the teams the caller's token or switcher allows, for read paths.
func (rt *Router) readRequesterFor(r *http.Request) (spendRequester, error) {
	who, err := rt.provisionRequesterFor(r)
	if err != nil {
		return who, err
	}
	scope, ok := callerTeamScope(r.Context())
	if !ok || scope == nil || scope.allTeams {
		return who, nil
	}
	kept := make([]string, 0, len(who.TeamIDs))
	for _, t := range who.TeamIDs {
		if scope.roleOfTeam(t) != "" {
			kept = append(kept, t)
		}
	}
	if len(kept) != len(who.TeamIDs) {
		who.Narrowed = true
	}
	who.TeamIDs = kept
	if len(kept) > 0 {
		who.TeamID = kept[0]
	} else {
		who.TeamID = ""
	}
	return who, nil
}

// requesterOrRefuse resolves the requester for a create; a failed lookup refuses it when any spend budget could apply.
func (rt *Router) requesterOrRefuse(ctx context.Context, r *http.Request, provider string) (spendRequester, *provisionFailure) {
	who, err := rt.provisionRequesterFor(r)
	if err == nil {
		return who, nil
	}
	rt.logger.Error("api: resolve spend requester failed", "error", err.Error())
	if st := rt.spendStore(); st != nil {
		all, lerr := st.ListSpendBudgets(ctx)
		if lerr == nil {
			applies := false
			for _, b := range all {
				if b.Provider == "" || b.Provider == provider {
					applies = true
				}
			}
			if !applies {
				return who, nil
			}
		}
		return who, &provisionFailure{Status: http.StatusInternalServerError, Msg: "could not resolve who is asking", Body: spendRefusalBody{
			Error: "could not resolve who is asking", Code: spendCodeRequesterFail, Message: "could not resolve who is asking, so the spend budgets cannot be checked",
		}, Code: spendCodeRequesterFail}
	}
	return who, nil
}

// resolveChargedTeam picks the team a create is charged to: the requested one when the caller belongs to it, else the only team with an applicable budget.
func (rt *Router) resolveChargedTeam(ctx context.Context, provider, requested string, who spendRequester) (string, *provisionFailure, error) {
	if requested != "" {
		for _, t := range who.TeamIDs {
			if t == requested {
				return requested, nil, nil
			}
		}
		return "", &provisionFailure{Status: http.StatusForbidden, Msg: "you do not belong to that team", Code: spendCodeTeamForbidden, Body: spendRefusalBody{
			Error: "you do not belong to that team", Code: spendCodeTeamForbidden, Message: "you do not belong to that team",
		}}, nil
	}
	st := rt.spendStore()
	if st == nil || len(who.TeamIDs) < 2 {
		return who.TeamID, nil, nil
	}
	all, err := st.ListSpendBudgets(ctx)
	if err != nil {
		return "", nil, fmt.Errorf("list spend budgets: %w", err)
	}
	var withBudget []string
	for _, t := range who.TeamIDs {
		for _, b := range all {
			if b.ScopeType == store.SpendScopeTeam && b.ScopeID == t && (b.Provider == "" || b.Provider == provider) {
				withBudget = append(withBudget, t)
				break
			}
		}
	}
	switch len(withBudget) {
	case 0:
		return who.TeamID, nil, nil
	case 1:
		return withBudget[0], nil, nil
	}
	msg := "this account belongs to several teams with a spend budget, pass team_id to choose which one is charged"
	return "", &provisionFailure{Status: http.StatusConflict, Msg: msg, Code: spendCodeTeamRequired, Body: spendRefusalBody{Error: msg, Code: spendCodeTeamRequired, Message: msg}}, nil
}

// auditSpend writes one lifecycle audit row; the detail holds codes and numbers, never a credential.
func (rt *Router) auditSpend(ctx context.Context, action, actor string, who spendRequester, detail map[string]string) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	typ, actorID := "system", who.userID()
	switch who.PrincipalType {
	case store.PrincipalTypeUser:
		typ, actorID = auditActorSession, who.PrincipalID
	case store.PrincipalTypeToken:
		typ, actorID = "token", who.PrincipalID
	}
	status := http.StatusCreated
	if action == auditActionSpendRefused {
		status = http.StatusConflict
	}
	entry := store.AuditEntry{
		ID: id, ActorType: typ, ActorID: actorID, ActorName: actor, Ability: AbilityRoot, Method: http.MethodPost,
		Path: "/api/v1/nodes/provision", StatusCode: status, CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: "system", Action: action, Detail: auditDetailJSON(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: spend audit failed", "action", action, "error", err.Error())
	}
}

func (rt *Router) auditSpendRefusal(ctx context.Context, in provisionInput, f *provisionFailure) {
	detail := map[string]string{"provider": in.Req.Provider, "size": in.Req.Size, "code": f.Code}
	if b, ok := f.Body.(spendRefusalBody); ok {
		detail["scope_type"], detail["scope_id"], detail["budget_provider"] = b.ScopeType, b.ScopeID, b.Provider
		detail["committed"], detail["budget"], detail["projected"] = b.Committed, b.Budget, b.Projected
	}
	rt.auditSpend(ctx, auditActionSpendRefused, in.Actor, in.Requester, detail)
	var budgetID string
	if b, ok := f.Body.(spendRefusalBody); ok {
		budgetID = b.BudgetID
	}
	rt.recordSpendEvent(ctx, store.SpendBudgetEvent{BudgetID: budgetID, Event: store.SpendEventRefused, Detail: auditDetailJSON(detail)})
}

func (rt *Router) auditSpendCreated(ctx context.Context, in provisionInput, rec store.NodeProvision, notices []string, events []store.SpendBudgetEvent) {
	if in.Notices != nil {
		*in.Notices = notices
	}
	detail := map[string]string{
		"provision_id": rec.ID, "provider": rec.Provider, "size": rec.Size,
		"price_monthly": formatMicros(rec.PriceMonthlyMicros), "price_currency": rec.PriceCurrency, "team_id": rec.TeamID,
	}
	if len(notices) > 0 {
		detail["warnings"] = strings.Join(notices, ",")
	}
	rt.auditSpend(ctx, auditActionSpendCreated, in.Actor, in.Requester, detail)
	for _, e := range events {
		rt.recordSpendEvent(ctx, e)
	}
}

// recordSpendEvent stores one state change or refusal, best effort so history never blocks a create.
func (rt *Router) recordSpendEvent(ctx context.Context, e store.SpendBudgetEvent) {
	st := rt.spendStore()
	if st == nil {
		return
	}
	id, err := randomSpendID("sev_")
	if err != nil {
		return
	}
	e.ID, e.CreatedAt = id, time.Now()
	if err := st.AddSpendBudgetEvent(ctx, e); err != nil {
		rt.logger.Warn("api: record spend event failed", "event", e.Event, "error", err.Error())
	}
}
