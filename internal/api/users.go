package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/identity"
	"github.com/glincker/levelrail/internal/store"
)

// userResource is the wire shape for a user in list/create responses:
// never PasswordHash, only whether one is set.
type userResource struct {
	ID          string   `json:"id"`
	Email       string   `json:"email"`
	DisplayName string   `json:"display_name"`
	HasPassword bool     `json:"has_password"`
	Providers   []string `json:"providers"`
	Abilities   []string `json:"abilities"`
	Role        string   `json:"role,omitempty"`
	RoleID      string   `json:"role_id,omitempty"`
	IsFirstUser bool     `json:"is_first_user"`
	// RoleExpiresAt is when a temporary role grant ends and the prior role returns.
	RoleExpiresAt *time.Time `json:"role_expires_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	LastLoginAt   *time.Time `json:"last_login_at,omitempty"`
	Disabled      bool       `json:"disabled"`
	// MustChangePassword: sign-in is refused until a password reset completes.
	MustChangePassword bool `json:"must_change_password"`
}

// toUserResource sets Role from roleForAbilities: empty (omitted from
// the response) when Abilities doesn't exactly match a curated preset,
// the "Custom" case in the UI.
func toUserResource(u store.User, providers []string) userResource {
	role, _ := roleForAbilities(u.Abilities)
	return userResource{
		ID:          u.ID,
		Email:       u.Email,
		DisplayName: u.DisplayName,
		HasPassword: u.PasswordHash != nil,
		Providers:   providers,
		Abilities:   u.Abilities,
		Role:        role,
		IsFirstUser: u.IsFirstUser,
		CreatedAt:   u.CreatedAt,
		LastLoginAt: u.LastLoginAt,
	}
}

// handleListUsers lists the people who can sign in to this control plane.
//
// handleListUsers handles GET /api/v1/users. A root caller sees every
// account; any other caller sees only their own record, or its owner's for a
// token (the UI needs it to know its own role), so a read-scoped user or token cannot enumerate
// colleagues' emails and abilities.
func (rt *Router) handleListUsers(w http.ResponseWriter, r *http.Request) {
	principalType, principalID, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if err := rt.sweepRoleGrants(r.Context()); err != nil {
		rt.internalError(w, "api: list users: expire role grants failed", err)
		return
	}
	users, err := rt.auth.ListUsers(r.Context())
	if err != nil {
		rt.internalError(w, "api: list users failed", err)
		return
	}
	if !hasAbility(abilities, AbilityRoot) {
		ownID := principalID
		if principalType == store.PrincipalTypeToken {
			// A token stands for its owner. An ownerless or unknown one sees nobody.
			ownID, err = rt.offboardingCaller(r)
			if err != nil && !errors.Is(err, store.ErrAPITokenNotFound) {
				rt.internalError(w, "api: list users: resolve token owner failed", err)
				return
			}
		}
		own := make([]store.User, 0, 1)
		for _, u := range users {
			if ownID != "" && u.ID == ownID {
				own = append(own, u)
			}
		}
		users = own
	}

	lookup := rt.userListLookup(r.Context(), len(users))
	out := make([]userResource, 0, len(users))
	for _, u := range users {
		out = append(out, lookup(u))
	}
	rt.attachAccountStates(r.Context(), out)
	writeJSON(w, http.StatusOK, out)
}

type userListBatcher interface {
	ListUserRoleIDs(ctx context.Context) (map[string]string, error)
	ListActiveRoleGrantEnds(ctx context.Context) (map[string]time.Time, error)
}

type oauthProviderLister interface {
	ListOAuthProvidersByUser(ctx context.Context) (map[string][]string, error)
}

// userListLookup builds list rows from a fixed number of reads. One row, or a
// store without the batch reads, uses the per-user path.
func (rt *Router) userListLookup(ctx context.Context, n int) func(store.User) userResource {
	single := func(u store.User) userResource {
		return rt.userResourceFor(ctx, u, rt.userProviders(ctx, u.ID))
	}
	var roleReads any = rt.roles
	if memo, ok := rt.roles.(*memoRolesStore); ok {
		roleReads = memo.RoleStore // the memo only wraps writes, and would hide the batch reads
	}
	batch, bok := roleReads.(userListBatcher)
	oauth, ook := rt.oauthIdentities.(oauthProviderLister)
	if n <= 1 || !bok || !ook {
		return single
	}
	providers, perr := oauth.ListOAuthProvidersByUser(ctx)
	roleIDs, ierr := batch.ListUserRoleIDs(ctx)
	roles, rerr := rt.roles.ListRoles(ctx)
	ends, gerr := batch.ListActiveRoleGrantEnds(ctx)
	if err := errors.Join(perr, ierr, rerr, gerr); err != nil {
		rt.logger.Warn("api: list users: batch read failed", slog.String("error", err.Error()))
		return single
	}
	byID := make(map[string]store.Role, len(roles))
	for _, role := range roles {
		byID[role.ID] = role
	}
	return func(u store.User) userResource {
		linked := providers[u.ID]
		if linked == nil {
			linked = []string{}
		}
		res := toUserResource(u, linked)
		role, ok := byID[roleIDs[u.ID]]
		if !ok {
			return res
		}
		res.RoleID = role.ID
		if abilitySetsEqual(role.Abilities, u.Abilities) {
			res.Role = role.Name
		}
		if end, ok := ends[u.ID]; ok {
			res.RoleExpiresAt = &end
		}
		return res
	}
}

func (rt *Router) userProviders(ctx context.Context, userID string) []string {
	identities, err := rt.oauthIdentities.ListOAuthIdentitiesForUser(ctx, userID)
	if err != nil {
		rt.logger.Warn("api: list oauth identities for user failed", slog.String("user_id", userID), slog.String("error", err.Error()))
		identities = nil
	}
	providers := make([]string, 0, len(identities))
	for _, i := range identities {
		providers = append(providers, i.Provider)
	}
	return providers
}

// userResourceFor adds the stored role to toUserResource. A role whose abilities
// no longer match the user's (edited by hand since) is reported as Custom.
func (rt *Router) userResourceFor(ctx context.Context, u store.User, providers []string) userResource {
	res := toUserResource(u, providers)
	roleID, err := rt.roles.UserRoleID(ctx, u.ID)
	if err != nil || roleID == "" {
		return res
	}
	role, err := rt.roles.GetRole(ctx, roleID)
	if err != nil {
		return res
	}
	res.RoleID = role.ID
	if abilitySetsEqual(role.Abilities, u.Abilities) {
		res.Role = role.Name
	}
	if end, ok, err := rt.activeGrantEnd(ctx, u.ID); err == nil && ok {
		res.RoleExpiresAt = &end
	}
	return res
}

type createUserRequest struct {
	Email       string   `json:"email"`
	DisplayName string   `json:"display_name"`
	Password    string   `json:"password"`
	Abilities   []string `json:"abilities"`
	// Role, when non-empty, names a curated preset (roles.go) applied
	// instead of Abilities: a convenience for the common cases, not a
	// second permission model. Abilities is still required when Role is
	// empty, unchanged from before this field existed.
	Role string `json:"role,omitempty"`
	// RoleID names a stored role and wins over Role and Abilities.
	RoleID string `json:"role_id,omitempty"`
}

// handleCreateUser handles POST /api/v1/auth/users: how every user after
// the first gets created, now that POST /auth/register only ever creates
// the first (see that handler's doc comment). AbilityRoot-gated (see
// router.go's registration): the caller picks the new user's Abilities
// (directly, or via Role), so only a caller who already has every
// ability may hand out any subset of them. One of Abilities/Role is
// required, no default: the root caller must explicitly choose what the
// new account can do.
func (rt *Router) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req createUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Email == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "email and password are required")
		return
	}
	if msg := rt.passwordProblem(r.Context(), "password", req.Password, req.Email, req.DisplayName); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if req.RoleID != "" && !requireAccessRolesFeature(w) {
		return
	}
	abilities, role, err := rt.resolveStoredAbilities(r.Context(), req.RoleID, req.Role, req.Abilities)
	if err != nil {
		rt.writeResolveError(w, "create user", err)
		return
	}
	email, ok := cleanEmailInput(w, req.Email)
	if !ok {
		return
	}
	displayName := email
	if req.DisplayName != "" {
		if displayName, ok = cleanNameInput(w, "display name", req.DisplayName); !ok {
			return
		}
	}

	user, err := rt.createLocalUser(r.Context(), email, displayName, req.Password, abilities)
	if errors.Is(err, store.ErrUserEmailExists) {
		writeError(w, http.StatusConflict, "a user with this email already exists")
		return
	} else if err != nil {
		rt.internalError(w, "api: create user: save failed", err)
		return
	}

	if role != nil {
		if err := rt.roles.SetUserRole(r.Context(), user.ID, role.ID); err != nil {
			rt.internalError(w, "api: create user: assign role failed", err, slog.String("user_id", user.ID))
			return
		}
	}
	writeJSON(w, http.StatusCreated, rt.userResourceFor(r.Context(), user, nil))
}

// writeResolveError answers a role or ability resolution failure: 400 for the caller's mistakes, 500 for store errors.
func (rt *Router) writeResolveError(w http.ResponseWriter, op string, err error) {
	if isRoleSelectionError(err) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rt.internalError(w, "api: "+op+": resolve role failed", err)
}

// createLocalUser inserts a new local-password user: hash the password,
// mint an opaque ID, save the row. The one insertion path handleCreateUser
// and handleAcceptInvite (invites.go) both go through, so a user created
// via an accepted invite is indistinguishable from one an admin created
// directly. displayName falling back to email is this function's own
// default, not each caller's.
func (rt *Router) createLocalUser(ctx context.Context, email, displayName, password string, abilities []string) (store.User, error) {
	return rt.createLocalUserInTeam(ctx, email, displayName, password, abilities, "", "")
}

// createLocalUserInTeam is createLocalUser for a user joining teamID as role
// instead of the default team.
func (rt *Router) createLocalUserInTeam(ctx context.Context, email, displayName, password string, abilities []string, teamID, role string) (store.User, error) {
	email = identity.NormalizeEmail(email)
	hash, err := hashPassword(password)
	if err != nil {
		return store.User{}, fmt.Errorf("hash password: %w", err)
	}
	id, err := randomOpaqueID("user_")
	if err != nil {
		return store.User{}, fmt.Errorf("generate id: %w", err)
	}
	if displayName == "" {
		displayName = email
	}
	hashStr := string(hash)
	user := store.User{
		ID:           id,
		Email:        email,
		DisplayName:  displayName,
		PasswordHash: &hashStr,
		Abilities:    abilities,
		CreatedAt:    time.Now(),
		TeamID:       teamID,
		TeamRole:     role,
	}
	if err := rt.auth.CreateUser(ctx, user); err != nil {
		return store.User{}, err
	}
	return user, nil
}

type updateUserAbilitiesRequest struct {
	Abilities []string `json:"abilities"`
	// Role, when non-empty, names a curated preset (roles.go) applied
	// instead of Abilities, same as createUserRequest.Role.
	Role string `json:"role,omitempty"`
}

// callerIsAccount reports whether the request acts as account id, directly or through a
// token or session link that account owns.
func (rt *Router) callerIsAccount(r *http.Request, id string) bool {
	if _, pinned := rt.currentPinnedSession(r); pinned {
		rec, ok := rt.pinnedTokenFor(r)
		return ok && rec.OwnerUserID == id
	}
	owner := rt.callerOwnerID(r)
	return owner != "" && owner == id
}

// handleUpdateUserAbilities handles PUT /api/v1/users/{id}/abilities:
// AbilityRoot-gated (see router.go's registration). Refuses editing the
// caller's own abilities outright: this is the one rule that prevents a
// root user from ever locking themselves out, accidentally or via a bug
// elsewhere. Taking root from the last account that can still sign in is
// refused as well.
func (rt *Router) handleUpdateUserAbilities(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if rt.callerIsAccount(r, id) {
		writeError(w, http.StatusBadRequest, "you cannot change your own abilities: ask another root user")
		return
	}

	var req updateUserAbilitiesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	abilities, err := resolveAbilities(req.Role, req.Abilities)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	accountMutationMu.Lock()
	defer accountMutationMu.Unlock()
	if rt.refuseRemovingLastRoot(w, r, id, abilities) {
		return
	}
	if err := rt.auth.UpdateUserAbilities(r.Context(), id, abilities); errors.Is(err, store.ErrUserNotFound) {
		writeError(w, http.StatusNotFound, "user not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: update user abilities failed", err, slog.String("user_id", id))
		return
	}

	user, err := rt.auth.GetUserByID(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: update user abilities: reload failed", err, slog.String("user_id", id))
		return
	}
	writeJSON(w, http.StatusOK, toUserResource(*user, nil))
}

// handleDeleteUser handles DELETE /api/v1/users/{id}: AbilityRoot, same
// tier as node deletion. Refuses self-deletion (a footgun) and deleting
// the last remaining user (would lock everyone out). Session revocation
// happens only after the store delete succeeds.
func (rt *Router) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if rt.callerIsAccount(r, id) {
		writeError(w, http.StatusBadRequest, "cannot remove your own account")
		return
	}

	accountMutationMu.Lock()
	defer accountMutationMu.Unlock()
	n, err := rt.auth.CountUsers(r.Context())
	if err != nil {
		rt.internalError(w, "api: delete user: count users failed", err)
		return
	}
	if n <= 1 {
		writeError(w, http.StatusBadRequest, "cannot remove the last remaining user")
		return
	}
	// An unreadable user could be the last root, so the delete stops here.
	target, err := rt.auth.GetUserByID(r.Context(), id)
	if err != nil && !errors.Is(err, store.ErrUserNotFound) {
		rt.internalError(w, "api: delete user: load failed", err, slog.String("user_id", id))
		return
	}
	if err == nil && slices.Contains(target.Abilities, AbilityRoot) {
		covered, err := rt.anotherRootCanSignIn(r.Context(), id)
		if err != nil {
			rt.internalError(w, "api: delete user: count root users failed", err)
			return
		}
		if !covered {
			writeError(w, http.StatusConflict, "cannot remove the last remaining root user")
			return
		}
	}

	if err := rt.deleteUserAndTrust(r, id); errors.Is(err, store.ErrUserNotFound) {
		writeError(w, http.StatusNotFound, "user not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: delete user failed", err, slog.String("user_id", id))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
