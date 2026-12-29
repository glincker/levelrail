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
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	offboardBlockOwnAccount = "own_account"
	offboardBlockSCIM       = "scim_managed"
	offboardBlockSSO        = "sso_managed"

	offboardStepSignIn      = "sign_in"
	offboardStepTokens      = "tokens"
	offboardStepSessions    = "sessions"
	offboardStepInvites     = "invites"
	offboardStepMemberships = "memberships"
	offboardStepAccount     = "account"
	offboardStepMailboxes   = "mailboxes"

	offboardDone    = "done"
	offboardNothing = "nothing_to_do"
	offboardFailed  = "failed"
	offboardNotRun  = "not_run"
	offboardPending = "pending"

	offboardRemoved    = "removed"
	offboardDisabled   = "disabled"
	offboardIncomplete = "incomplete"

	auditActionOffboardPrefix = "user.offboard."
	offboardReason            = "user_offboarded"
	offboardUsersPath         = "/settings/users"
)

// offboardingNotTracked names work the store keeps without saying whose access it uses.
// A server join command records its creator only when that person added a personal builder.
var offboardingNotTracked = []string{"scheduled_tasks", "event_webhooks", "shared_tokens", "node_join_tokens"}

type offboardingUser struct {
	ID          string   `json:"id"`
	Email       string   `json:"email"`
	DisplayName string   `json:"display_name"`
	Abilities   []string `json:"abilities"`
	Disabled    bool     `json:"disabled"`
}

type offboardingMembership struct {
	TeamID   string `json:"team_id"`
	TeamName string `json:"team_name"`
	Role     string `json:"role"`
}

type offboardingCredential struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
}

type offboardingSession struct {
	ID         string    `json:"id"`
	Browser    string    `json:"browser"`
	Device     string    `json:"device"`
	Address    string    `json:"address"`
	LastSeenAt time.Time `json:"last_seen_at"`
}

type offboardingMailbox struct {
	Address string `json:"address"`
	TeamID  string `json:"team_id"`
}

type offboardingItem struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Target string `json:"target,omitempty"`
	// ViaToken is the id of the API token it runs with, absent when it runs as the person.
	ViaToken string `json:"via_token_id,omitempty"`
}

type offboardingBlocker struct {
	deleteBlocker
	// RemovalOnly blockers stop deleting the account but not disabling it.
	RemovalOnly bool `json:"removal_only"`
}

type offboardingPlan struct {
	User        offboardingUser         `json:"user"`
	Memberships []offboardingMembership `json:"memberships"`
	Tokens      []offboardingCredential `json:"tokens"`
	Sessions    []offboardingSession    `json:"sessions"`
	Invites     []offboardingItem       `json:"invites"`
	Mailboxes   []offboardingMailbox    `json:"mailboxes"`
	Stops       []offboardingItem       `json:"stops"`
	Stays       []offboardingItem       `json:"stays"`
	NotTracked  []string                `json:"not_tracked"`
	Blockers    []offboardingBlocker    `json:"blockers"`
	CanRemove   bool                    `json:"can_remove"`
	CanDisable  bool                    `json:"can_disable"`
	PlanHash    string                  `json:"plan_hash"`
}

type offboardUserRequest struct {
	PlanHash string `json:"plan_hash"`
	KeepUser bool   `json:"keep_user"`
}

type offboardStep struct {
	Step   string `json:"step"`
	Status string `json:"status"`
	Count  int    `json:"count"`
	Error  string `json:"error,omitempty"`
}

type offboardUserResult struct {
	UserID  string         `json:"user_id"`
	Email   string         `json:"email"`
	Outcome string         `json:"outcome"`
	Steps   []offboardStep `json:"steps"`
	// PendingMailboxes still accept sign-in; the suspend is retried on the next mail call.
	PendingMailboxes []string `json:"pending_mailboxes,omitempty"`
}

type offboardingStore interface {
	ListOffboardingAutomations(ctx context.Context, userID string, tokenIDs []string) ([]store.OffboardingRow, error)
	ListOffboardingLeftovers(ctx context.Context, userID, displayName string, tokenIDs []string) ([]store.OffboardingRow, error)
	ListOffboardingInvites(ctx context.Context, userID string, now time.Time) ([]store.OffboardingRow, error)
	ListOffboardingSAML(ctx context.Context, userID string) ([]string, error)
	OffboardingDirectoryAccount(ctx context.Context, userID, deactivatedAction, deactivatedPath string) (bool, error)
}

func (rt *Router) offboardingDB() (offboardingStore, error) {
	// ref: a89fe4705cf2
	if s, ok := rt.apps.(offboardingStore); ok {
		return s, nil
	}
	return nil, errors.New("offboarding store is not available")
}

// handleGetUserOffboarding lists everything the person
// holds, what stops and what stays when they leave, and what has to be fixed first. It never
// returns a token value.
func (rt *Router) handleGetUserOffboarding(w http.ResponseWriter, r *http.Request) {
	user, ok := rt.offboardingTarget(w, r)
	if !ok {
		return
	}
	plan, err := rt.planOffboarding(r, user)
	if err != nil {
		rt.internalError(w, "api: offboarding plan failed", err, slog.String("user_id", user.ID))
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

// handleOffboardUser blocks sign-in, revokes the
// person's tokens, ends their sessions, closes the invites they sent, removes their team memberships,
// then removes the account unless keep_user is set, which leaves it disabled. plan_hash must come
// from the GET. It stops at the first step that fails and answers with the result of each step.
// Linked mailboxes are suspended last; one the mail server did not take is reported as pending.
func (rt *Router) handleOffboardUser(w http.ResponseWriter, r *http.Request) {
	var req offboardUserRequest
	if err := decodeJSONBodyLimit(r, &req, stepUpBodyLimit); err != nil {
		writeError(w, http.StatusBadRequest, msgInvalidBody)
		return
	}
	if req.PlanHash == "" {
		writeCodedError(w, http.StatusBadRequest, "plan_hash_required", "read the offboarding plan first and send its plan_hash")
		return
	}
	if rt.authEngine == nil {
		writeError(w, http.StatusNotImplemented, errSSOUnavailable.Error())
		return
	}
	// A caller who goes away must not leave the run half done.
	r = r.WithContext(context.WithoutCancel(r.Context()))
	res, boxes, ok := rt.offboardLocked(w, r, req)
	if !ok {
		return
	}
	rt.offboardFinishMailboxes(r, &res, boxes)
	writeJSON(w, http.StatusOK, res)
}

// offboardLocked checks the plan and runs the account steps under accountMutationMu. It returns the
// mailboxes to suspend once the lock is gone, or writes the refusal itself.
func (rt *Router) offboardLocked(w http.ResponseWriter, r *http.Request, req offboardUserRequest) (res offboardUserResult, boxes []store.Mailbox, ok bool) {
	accountMutationMu.Lock()
	defer accountMutationMu.Unlock()
	user, ok := rt.offboardingTarget(w, r)
	if !ok {
		return res, nil, false
	}
	plan, err := rt.planOffboarding(r, user)
	if err != nil {
		rt.internalError(w, "api: offboard user: plan failed", err, slog.String("user_id", user.ID))
		return res, nil, false
	}
	if (req.KeepUser && !plan.CanDisable) || (!req.KeepUser && !plan.CanRemove) {
		codes := make([]string, 0, len(plan.Blockers))
		for _, b := range plan.Blockers {
			if !req.KeepUser || !b.RemovalOnly {
				codes = append(codes, b.Code)
			}
		}
		writeCodedError(w, http.StatusConflict, "offboarding_blocked", "this person cannot be offboarded yet: "+strings.Join(codes, ", "))
		return res, nil, false
	}
	if req.PlanHash != plan.PlanHash {
		writeCodedError(w, http.StatusConflict, "plan_changed", "the plan changed since you reviewed it, review it again")
		return res, nil, false
	}
	// Read before the first step: leaving a team or the account can lose the link to the person.
	if boxes, err = rt.offboardingMailboxes(r.Context(), user.ID); err != nil {
		rt.internalError(w, "api: offboard user: list mailboxes failed", err, slog.String("user_id", user.ID))
		return res, nil, false
	}
	return rt.runOffboarding(r, user, plan, req.KeepUser), boxes, true
}

func (rt *Router) offboardingTarget(w http.ResponseWriter, r *http.Request) (*store.User, bool) {
	id := r.PathValue("id")
	user, err := rt.auth.GetUserByID(r.Context(), id)
	if errors.Is(err, store.ErrUserNotFound) {
		writeError(w, http.StatusNotFound, "user not found")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: offboarding: load user failed", err, slog.String("user_id", id))
		return nil, false
	}
	return user, true
}

func (rt *Router) planOffboarding(r *http.Request, user *store.User) (offboardingPlan, error) {
	ctx := r.Context()
	plan := offboardingPlan{NotTracked: offboardingNotTracked}
	db, err := rt.offboardingDB()
	if err != nil {
		return plan, err
	}
	disabled, err := rt.readAccountDisabled(ctx, user.ID)
	if err != nil {
		return plan, fmt.Errorf("read disabled state: %w", err)
	}
	plan.User = offboardingUser{ID: user.ID, Email: user.Email, DisplayName: user.DisplayName, Abilities: nonNilStrings(user.Abilities), Disabled: disabled}
	if plan.Memberships, err = rt.offboardingMemberships(ctx, user.ID); err != nil {
		return plan, err
	}
	live, owned, err := rt.offboardingTokens(ctx, user.ID)
	if err != nil {
		return plan, err
	}
	plan.Tokens = make([]offboardingCredential, 0, len(live))
	liveIDs := make([]string, 0, len(live))
	for _, t := range live {
		plan.Tokens = append(plan.Tokens, offboardingCredential{ID: t.ID, Name: t.Name, Kind: tokenKind(t), LastUsedAt: t.LastUsedAt, ExpiresAt: t.ExpiresAt})
		liveIDs = append(liveIDs, t.ID)
	}
	sessions, err := rt.libSessions.ListUserSessions(ctx, user.ID, "")
	if err != nil {
		return plan, fmt.Errorf("list sessions: %w", err)
	}
	plan.Sessions = make([]offboardingSession, 0, len(sessions))
	for _, s := range sessions {
		plan.Sessions = append(plan.Sessions, offboardingSession{ID: s.ID, Browser: browserLabel(s.UserAgent), Device: deviceClassFromUserAgent(s.UserAgent), Address: safeSignInIP(s.IP), LastSeenAt: s.LastSeenAt})
	}
	invites, err := db.ListOffboardingInvites(ctx, user.ID, time.Now())
	if err != nil {
		return plan, err
	}
	stops, err := db.ListOffboardingAutomations(ctx, user.ID, liveIDs)
	if err != nil {
		return plan, err
	}
	stays, err := db.ListOffboardingLeftovers(ctx, user.ID, user.DisplayName, owned)
	if err != nil {
		return plan, err
	}
	plan.Invites, plan.Stops, plan.Stays = offboardingItems(invites), offboardingItems(stops), offboardingItems(stays)
	boxes, err := rt.offboardingMailboxes(ctx, user.ID)
	if err != nil {
		return plan, err
	}
	plan.Mailboxes = make([]offboardingMailbox, 0, len(boxes))
	for _, m := range boxes {
		plan.Mailboxes = append(plan.Mailboxes, offboardingMailbox{Address: m.Address, TeamID: m.TeamID})
	}
	if plan.Blockers, err = rt.offboardingBlockers(r, user, db); err != nil {
		return plan, err
	}
	plan.CanRemove = len(plan.Blockers) == 0
	plan.CanDisable = !slices.ContainsFunc(plan.Blockers, func(b offboardingBlocker) bool { return !b.RemovalOnly })
	plan.PlanHash, err = offboardingPlanHash(plan)
	return plan, err
}

func offboardingItems(rows []store.OffboardingRow) []offboardingItem {
	out := make([]offboardingItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, offboardingItem(r))
	}
	return out
}

// offboardingPlanHash covers roles, teams, blockers and the account state. Tokens, sessions, invites,
// names and what depends on them are left out: the person could keep changing those to stop the run,
// and it closes whatever it finds anyway.
func offboardingPlanHash(p offboardingPlan) (string, error) {
	facts := [][]string{{"user", p.User.ID, strconv.FormatBool(p.User.Disabled)}}
	for _, a := range p.User.Abilities {
		facts = append(facts, []string{"ability", a})
	}
	for _, m := range p.Memberships {
		facts = append(facts, []string{"member", m.TeamID, m.Role})
	}
	for _, b := range p.Blockers {
		what := b.ResourceID
		if what == "" {
			what = b.ResourceName
		}
		facts = append(facts, []string{"blocker", b.Code, what})
	}
	slices.SortFunc(facts, slices.Compare[[]string])
	b, err := json.Marshal(facts)
	if err != nil {
		return "", fmt.Errorf("hash plan: %w", err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

func (rt *Router) offboardingMemberships(ctx context.Context, userID string) ([]offboardingMembership, error) {
	out := []offboardingMembership{}
	ta := rt.teamAdmin()
	if ta == nil {
		return out, nil
	}
	roles, err := ta.UserTeamRoles(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("team roles: %w", err)
	}
	names := map[string]string{}
	if rt.organizations != nil && len(roles) > 0 {
		orgs, err := rt.organizations.ListOrganizations(ctx)
		if err != nil {
			return nil, fmt.Errorf("team names: %w", err)
		}
		for _, o := range orgs {
			names[o.ID] = o.Name
		}
	}
	for id, role := range roles {
		out = append(out, offboardingMembership{TeamID: id, TeamName: names[id], Role: role})
	}
	slices.SortFunc(out, func(a, b offboardingMembership) int { return strings.Compare(a.TeamID, b.TeamID) })
	return out, nil
}

// offboardingTokens returns the person's usable tokens and the ids of every token they ever owned.
// Tokens from before the sign-in library live only in the platform table until their first use.
func (rt *Router) offboardingTokens(ctx context.Context, userID string) (live []tokenResource, owned []string, err error) {
	lib, err := rt.libraryListTokens(ctx, userID, false)
	if err != nil {
		return nil, nil, fmt.Errorf("list tokens: %w", err)
	}
	old, err := rt.tokens.ListAPITokens(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list platform tokens: %w", err)
	}
	for _, t := range old {
		if t.OwnerUserID == userID && !slices.ContainsFunc(lib, func(l tokenResource) bool { return l.ID == t.ID }) {
			lib = append(lib, toTokenResource(t))
		}
	}
	for _, t := range lib {
		if t.OwnerUserID != userID {
			continue
		}
		owned = append(owned, t.ID)
		if t.Status == tokenStatusActive {
			live = append(live, t)
		}
	}
	slices.SortFunc(live, func(a, b tokenResource) int { return strings.Compare(a.ID, b.ID) })
	return live, owned, nil
}

// offboardingCaller is the account behind the request: the signed-in user or the owner of the token.
func (rt *Router) offboardingCaller(r *http.Request) (string, error) {
	kind, id, _, err := rt.callerPrincipal(r)
	if err != nil {
		return "", fmt.Errorf("resolve caller: %w", err)
	}
	if kind != store.PrincipalTypeToken {
		return id, nil
	}
	rec, err := rt.tokens.GetAPITokenByID(r.Context(), id)
	if err != nil {
		return "", fmt.Errorf("resolve caller token: %w", err)
	}
	return rec.OwnerUserID, nil
}

func (rt *Router) offboardingBlockers(r *http.Request, user *store.User, db offboardingStore) ([]offboardingBlocker, error) {
	ctx := r.Context()
	out := []offboardingBlocker{}
	caller, err := rt.offboardingCaller(r)
	if err != nil {
		return nil, err
	}
	if caller == user.ID {
		out = append(out, offboardingBlocker{deleteBlocker: deleteBlocker{Code: offboardBlockOwnAccount, FixPath: offboardUsersPath}})
	}
	base, err := rt.deleteBlockers(ctx, user)
	if err != nil {
		return nil, err
	}
	for _, b := range base {
		out = append(out, offboardingBlocker{deleteBlocker: b})
	}
	managed, err := rt.offboardingSCIMManaged(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	if managed {
		out = append(out, offboardingBlocker{deleteBlocker: deleteBlocker{Code: offboardBlockSCIM, FixPath: offboardUsersPath}, RemovalOnly: true})
	}
	names, err := rt.offboardingRecreatedBy(ctx, user.ID, db)
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		out = append(out, offboardingBlocker{deleteBlocker: deleteBlocker{Code: offboardBlockSSO, ResourceName: n, FixPath: offboardUsersPath}, RemovalOnly: true})
	}
	return out, nil
}

// offboardingSCIMManaged reports whether a directory still provisions this account and would create it again.
func (rt *Router) offboardingSCIMManaged(ctx context.Context, userID string) (bool, error) {
	if active, err := rt.scimActive(ctx); err != nil || !active {
		return false, err
	}
	engineID, err := rt.libSessions.EngineIDFor(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("library user: %w", err)
	}
	if engineID == "" {
		return false, nil
	}
	du, found, err := rt.authEngine.DirectoryUser(ctx, engineID)
	if err != nil {
		return false, err
	}
	return found && du.Member, nil
}

// scimActive reports whether any directory can still provision accounts.
func (rt *Router) scimActive(ctx context.Context) (bool, error) {
	if rt.authEngine == nil {
		return false, nil
	}
	tokens, err := rt.authEngine.ListSCIMTokens(ctx)
	if err != nil {
		return false, fmt.Errorf("list scim tokens: %w", err)
	}
	for _, t := range tokens {
		if t.RevokedAt == nil {
			return true, nil
		}
	}
	return false, nil
}

// offboardingRecreatedBy names the sign-in providers that would create the account again at the next sign-in.
func (rt *Router) offboardingRecreatedBy(ctx context.Context, userID string, db offboardingStore) ([]string, error) {
	out, err := db.ListOffboardingSAML(ctx, userID)
	if err != nil {
		return nil, err
	}
	if rt.oauthIdentities == nil || rt.oauthSettings == nil {
		return out, nil
	}
	ids, err := rt.oauthIdentities.ListOAuthIdentitiesForUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list linked identities: %w", err)
	}
	for _, i := range ids {
		s, err := rt.oauthSettings.GetOAuthProviderSettings(ctx, i.Provider)
		if err != nil {
			return nil, fmt.Errorf("read provider %q: %w", i.Provider, err)
		}
		if s.Enabled && s.SSOPolicy.JITProvisioning {
			out = append(out, i.Provider)
		}
	}
	return out, nil
}

// runOffboarding blocks sign-in, runs the steps from the widest access to the account itself and stops
// at the first failure. The caller holds accountMutationMu.
func (rt *Router) runOffboarding(r *http.Request, user *store.User, plan offboardingPlan, keep bool) offboardUserResult {
	res := offboardUserResult{UserID: user.ID, Email: user.Email, Outcome: offboardRemoved}
	if keep {
		res.Outcome = offboardDisabled
	}
	type runStep struct {
		name string
		run  func() (int, error)
	}
	steps := []runStep{
		{offboardStepSignIn, func() (int, error) { return rt.offboardBlockSignIn(r.Context(), user.ID, plan.User.Disabled) }},
		{offboardStepTokens, func() (int, error) { return rt.offboardRevokeTokens(r.Context(), user.ID, plan.Tokens) }},
		{offboardStepSessions, func() (int, error) { return rt.offboardEndSessions(r, user.ID, len(plan.Sessions)) }},
		{offboardStepInvites, func() (int, error) { return rt.offboardCloseInvites(r.Context(), user.ID) }},
		{offboardStepMemberships, func() (int, error) { return rt.offboardLeaveTeams(r, user.ID, plan.Memberships) }},
	}
	if !keep {
		steps = append(steps, runStep{offboardStepAccount, func() (int, error) { return rt.offboardAccount(r, user.ID) }})
	}
	stopped := false
	for _, s := range steps {
		if stopped {
			res.Steps = append(res.Steps, offboardStep{Step: s.name, Status: offboardNotRun})
			continue
		}
		n, err := s.run()
		out := offboardStep{Step: s.name, Status: offboardDone, Count: n}
		switch {
		case err != nil:
			rt.logger.Error("api: offboard user: step failed", slog.String("step", s.name), slog.String("user_id", user.ID), slog.String("error", err.Error()))
			out.Status, out.Error = offboardFailed, "this step failed, the server log has the reason"
			stopped, res.Outcome = true, offboardIncomplete
		case n == 0:
			out.Status = offboardNothing
		}
		res.Steps = append(res.Steps, out)
		rt.auditOffboardStep(r, user.ID, out)
	}
	return res
}

func (rt *Router) auditOffboardStep(r *http.Request, userID string, s offboardStep) {
	status := http.StatusOK
	switch s.Status {
	case offboardFailed:
		status = http.StatusInternalServerError
	case offboardPending:
		status = http.StatusServiceUnavailable
	}
	rt.recordAuthAudit(r, rt.accessActor(r).id, auditActionOffboardPrefix+s.Step, status, map[string]string{
		"target_user_id": userID, "result": s.Status, "count": strconv.Itoa(s.Count),
	})
}

// offboardRevokeTokens revokes every token the person ever owned, not only the live ones: disabling
// already revoked the library's copy, and an older copy outside it must not work again once the
// account is enabled. It counts those that were usable, now or in planned.
func (rt *Router) offboardRevokeTokens(ctx context.Context, userID string, planned []offboardingCredential) (int, error) {
	rt.awaitRedeems()
	live, owned, err := rt.offboardingTokens(ctx, userID)
	if err != nil {
		return 0, err
	}
	usable := map[string]bool{}
	for _, t := range live {
		usable[t.ID] = true
	}
	for _, t := range planned {
		usable[t.ID] = true
	}
	n := 0
	for _, id := range owned {
		if err := rt.libraryRevokeToken(ctx, id); err != nil && !isTokenGone(err) {
			return n, fmt.Errorf("revoke token %s: %w", id, err)
		}
		// Sessions opened with a token are keyed by the token, not by its owner.
		if err := rt.sessions.revokeAll(id); err != nil {
			return n, fmt.Errorf("end sessions of token %s: %w", id, err)
		}
		if usable[id] {
			n++
		}
	}
	return n, nil
}

// offboardEndSessions reports the planned number, since disabling the account already closed most of them.
func (rt *Router) offboardEndSessions(r *http.Request, userID string, planned int) (int, error) {
	ctx := r.Context()
	if err := rt.sessions.revokeAll(userID); err != nil {
		return 0, fmt.Errorf("end sessions: %w", err)
	}
	rt.resetSignInTrust(ctx, r, userID, offboardReason)
	rt.sec.posture.invalidate()
	return planned, nil
}

func (rt *Router) offboardCloseInvites(ctx context.Context, userID string) (int, error) {
	db, err := rt.offboardingDB()
	if err != nil {
		return 0, err
	}
	now := time.Now()
	rows, err := db.ListOffboardingInvites(ctx, userID, now)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, inv := range rows {
		if err := rt.offboardCloseInvite(ctx, inv, now); err != nil {
			return n, fmt.Errorf("close %s %s: %w", inv.Kind, inv.ID, err)
		}
		n++
	}
	return n, nil
}

func (rt *Router) offboardCloseInvite(ctx context.Context, inv store.OffboardingRow, now time.Time) error {
	switch inv.Kind {
	case store.OffboardInstanceInvite:
		err := rt.invites.RevokeInvite(ctx, inv.ID)
		if errors.Is(err, store.ErrInviteNotFound) || errors.Is(err, store.ErrInviteAlreadyRevoked) || errors.Is(err, store.ErrInviteAlreadyAccepted) {
			return nil
		}
		return err
	case store.OffboardTeamInvite:
		ta := rt.teamAdmin()
		if ta == nil {
			return errors.New("teams are not available")
		}
		if err := ta.RevokeTeamInvite(ctx, inv.Target, inv.ID, now); err != nil && !errors.Is(err, store.ErrTeamInviteInvalid) {
			return err
		}
		return nil
	case store.OffboardNodeJoin:
		adm, ok := rt.nodes.(joinTokenAdmin)
		// An empty id would expire every pending join token.
		if !ok || inv.ID == "" {
			return errors.New("join tokens are not available")
		}
		_, err := adm.RevokePendingNodeJoinTokens(ctx, inv.ID, now)
		return err
	}
	return fmt.Errorf("unknown invite kind %q", inv.Kind)
}

func (rt *Router) offboardLeaveTeams(r *http.Request, userID string, teams []offboardingMembership) (int, error) {
	if len(teams) == 0 {
		return 0, nil
	}
	ta := rt.teamAdmin()
	if ta == nil {
		return 0, errors.New("teams are not available")
	}
	ctx := r.Context()
	actor, err := rt.offboardingCaller(r)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, m := range teams {
		before, err := rt.auth.GetUserByID(ctx, userID)
		if err != nil {
			return n, fmt.Errorf("read user: %w", err)
		}
		err = ta.RemoveTeamMember(ctx, m.TeamID, userID)
		switch {
		case errors.Is(err, store.ErrTeamMemberNotFound):
			continue
		case errors.Is(err, store.ErrLastTeamOwner):
			// Only an empty team gets here, a team in use is a blocker. It keeps its owner until the account goes.
			continue
		case err != nil:
			return n, fmt.Errorf("leave team %s: %w", m.TeamID, err)
		}
		n++
		rt.recordTeamEvent(r, m.TeamID, actor, "member.removed", userID, m.Role)
		if err := rt.offboardKeepSmaller(ctx, userID, before.Abilities); err != nil {
			return n, err
		}
	}
	return n, nil
}

// offboardKeepSmaller drops abilities the person did not hold before leaving a team. Leaving
// recomputes them from the teams left, which can add some when the old set was cut by hand.
func (rt *Router) offboardKeepSmaller(ctx context.Context, userID string, before []string) error {
	now, err := rt.auth.GetUserByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("read user: %w", err)
	}
	kept := slices.DeleteFunc(slices.Clone(now.Abilities), func(a string) bool { return !hasAbility(before, a) })
	if len(kept) == len(now.Abilities) {
		return nil
	}
	if err := rt.auth.UpdateUserAbilities(ctx, userID, kept); err != nil {
		return fmt.Errorf("limit abilities: %w", err)
	}
	return nil
}

// offboardBlockSignIn disables the account first, so the person cannot come back in while the rest runs.
// It also runs for a disabled account, because an earlier attempt may have stopped halfway.
func (rt *Router) offboardBlockSignIn(ctx context.Context, userID string, disabled bool) (int, error) {
	if err := rt.guardLastRoot(ctx, userID); err != nil {
		return 0, err
	}
	if err := rt.authEngine.DisableUser(ctx, userID); err != nil {
		return 0, err
	}
	if err := rt.sessions.revokeAll(userID); err != nil {
		return 0, fmt.Errorf("end sessions: %w", err)
	}
	rt.dropCloudGrantsFor(ctx, store.CloudPrincipalUser, userID)
	rt.dropPushSubscriptions(ctx, userID)
	if disabled {
		return 0, nil
	}
	return 1, nil
}

func (rt *Router) offboardAccount(r *http.Request, userID string) (int, error) {
	err := rt.guardLastRoot(r.Context(), userID)
	if err == nil {
		err = rt.deleteUserAndTrust(r, userID)
	}
	if errors.Is(err, store.ErrUserNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return 1, nil
}

// offboardingMailboxes lists the person's mailboxes that still accept sign-in, also in teams they
// already left, so one owed from an earlier run is seen again.
func (rt *Router) offboardingMailboxes(ctx context.Context, userID string) ([]store.Mailbox, error) {
	if rt.mail.boxes == nil {
		return nil, nil
	}
	all, err := rt.mail.boxes.ListMailboxes(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("list mailboxes: %w", err)
	}
	return slices.DeleteFunc(all, func(m store.Mailbox) bool { return m.LinkedUserID != userID || m.Suspended }), nil
}

// offboardFinishMailboxes suspends the mailboxes and reports the ones the mail server did not take.
// The caller must not hold accountMutationMu: a mail server that hangs would block every account change.
func (rt *Router) offboardFinishMailboxes(r *http.Request, res *offboardUserResult, boxes []store.Mailbox) {
	step := offboardStep{Step: offboardStepMailboxes, Status: offboardNothing}
	if res.Steps[0].Status == offboardFailed {
		step.Status = offboardNotRun
		res.Steps = append(res.Steps, step)
		return
	}
	step.Count, res.PendingMailboxes = rt.suspendMailboxes(r, boxes)
	switch {
	case len(res.PendingMailboxes) > 0:
		step.Status, step.Error = offboardPending, "the mail server did not take it, these mailboxes still accept sign-in"
	case step.Count > 0:
		step.Status = offboardDone
	}
	res.Steps = append(res.Steps, step)
	rt.auditOffboardStep(r, res.UserID, step)
}
