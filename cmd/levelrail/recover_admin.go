package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/store"
)

const defaultRecoverAdminUsername = "admin"

type recoverAdminOptions struct {
	username, password string
	reset2FA, create   bool
	// permanent keeps a typed --password, for scripts that sign in with it.
	permanent bool
	// revokeAccess also ends what signs in without the password. Off by default, so CI survives a reset.
	revokeAccess bool
}

// parseRecoverAdminArgs parses `levelrail recover-admin` flags. An empty
// returned password means the caller should generate one: there is no
// sentinel string for "generate," an empty flag value already means that.
func parseRecoverAdminArgs(args []string) (opts recoverAdminOptions, err error) {
	fs := flag.NewFlagSet("recover-admin", flag.ContinueOnError)
	usernameFlag := fs.String("username", defaultRecoverAdminUsername, "admin username to set")
	passwordFlag := fs.String("password", "", "admin password to set (generated if omitted)")
	reset2FA := fs.Bool("reset-2fa", false, "also remove two-factor authentication (without it a reset keeps two-factor and passkeys)")
	create := fs.Bool("create", false, "create a new root account when the username does not exist")
	permanent := fs.Bool("no-password-change", false, "with --password, do not ask for a new password at the next sign-in")
	revokeAccess := fs.Bool("revoke-access", false, "also revoke this account's API tokens, agents and connected apps, and remove its passkeys and linked sign-ins (kept if omitted)")
	if err := fs.Parse(args); err != nil {
		return recoverAdminOptions{}, err
	}
	if *permanent && *passwordFlag == "" {
		return recoverAdminOptions{}, errors.New("--no-password-change needs --password: a generated password is always temporary")
	}
	return recoverAdminOptions{username: *usernameFlag, password: *passwordFlag, reset2FA: *reset2FA, create: *create, permanent: *permanent, revokeAccess: *revokeAccess}, nil
}

// generateRandomPassword returns a URL-safe password built from 24 random bytes.
func generateRandomPassword() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate random password: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// recoverAdminUser writes a bcrypt hash straight to the users table, bypassing the API. It resets an existing user or creates a root account.
// Root because this is disaster recovery: a recovered account with no abilities could log in but do nothing.
// A temporary password must be replaced at the next sign-in.
func recoverAdminUser(ctx context.Context, db *store.DB, username, password string, temporary bool) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	hashStr := string(hash)

	existing, err := db.GetUserByEmail(ctx, username)
	if err == nil {
		if temporary {
			err = db.SetTemporaryPasswordHash(ctx, existing.ID, hashStr)
		} else {
			err = db.UpdateUserPasswordHash(ctx, existing.ID, &hashStr)
		}
		if err != nil {
			return fmt.Errorf("update user password: %w", err)
		}
		return nil
	}
	if !errors.Is(err, store.ErrUserNotFound) {
		return fmt.Errorf("look up existing user: %w", err)
	}

	id, err := newRecoveredUserID()
	if err != nil {
		return fmt.Errorf("generate user id: %w", err)
	}
	user := store.User{
		ID:           id,
		Email:        username,
		DisplayName:  username,
		PasswordHash: &hashStr,
		Abilities:    []string{api.AbilityRoot},
		CreatedAt:    time.Now(),

		PasswordChangeDue: temporary,
	}
	if err := db.CreateUser(ctx, user); err != nil {
		return fmt.Errorf("create user: %w", err)
	}
	return nil
}

// retireRecoveredSignIn drops what a recovered account's attacker could still
// hold: waiting or approved sign-ins, live codes and links, trusted browsers
// and signin:approve tokens. Nothing here depends on the password being
// temporary, so --no-password-change is covered too.
func retireRecoveredSignIn(ctx context.Context, db *store.DB, username string) error {
	user, err := db.GetUserByEmail(ctx, username)
	if err != nil {
		return fmt.Errorf("load recovered user: %w", err)
	}
	now := time.Now()
	if _, err := db.SupersedeLoginApprovals(ctx, user.ID, now); err != nil {
		return fmt.Errorf("retire login approvals: %w", err)
	}
	if _, err := db.LockLoginCodesForUser(ctx, user.ID, now); err != nil {
		return fmt.Errorf("lock login codes: %w", err)
	}
	if _, err := db.RevokeAllTrustedDevices(ctx, user.ID, now); err != nil {
		return fmt.Errorf("revoke trusted devices: %w", err)
	}
	if err := db.RevokeLoginLinksForUser(ctx, user.ID, now); err != nil {
		return fmt.Errorf("revoke login links: %w", err)
	}
	if _, err := db.RevokeCLIPairingCodes(ctx, user.ID, now); err != nil {
		return fmt.Errorf("revoke cli pairing codes: %w", err)
	}
	if _, err := db.RetireApprovedCodes(ctx, user.ID, now); err != nil {
		return fmt.Errorf("retire approved codes: %w", err)
	}
	if err := authengine.DropResetTokens(ctx, db.DB, user.ID); err != nil {
		return fmt.Errorf("drop password reset links: %w", err)
	}
	if _, err := db.DeleteCalendarFeed(ctx, user.ID); err != nil {
		return fmt.Errorf("end calendar feed: %w", err)
	}
	ids, err := authengine.RevokeOwnerTokensWithAbility(ctx, db.DB, user.ID, api.AbilitySignInApprove)
	if err != nil {
		return fmt.Errorf("revoke signin:approve tokens: %w", err)
	}
	for _, id := range ids {
		if err := db.RevokeAPIToken(ctx, id); err != nil && !errors.Is(err, store.ErrAPITokenNotFound) {
			return fmt.Errorf("revoke signin:approve token mirror: %w", err)
		}
	}
	return nil
}

// endRecoveredSessions ends every session of the account, library and token-pinned alike.
func endRecoveredSessions(ctx context.Context, db *store.DB, userID string) error {
	if err := authengine.EndSessions(ctx, db.DB, userID); err != nil {
		return err
	}
	return db.DeletePinnedSessionsFor(ctx, userID)
}

// keptAccess is what still signs in or acts as the account without its password.
type keptAccess struct {
	tokens, agents, grants []string
	authengine.SignInMethods
}

func (k keptAccess) String() string {
	return fmt.Sprintf("%d API tokens, %d agents, %d connected apps, %d passkeys, %d linked sign-ins",
		len(k.tokens), len(k.agents), len(k.grants), k.Passkeys, k.Identities)
}

// recoveredAccess reviews what a recovered account still holds and, with revoke, ends all of it. The
// result is what was found before anything was revoked.
func recoveredAccess(ctx context.Context, db *store.DB, username string, revoke bool) (keptAccess, error) {
	user, err := db.GetUserByEmail(ctx, username)
	if err != nil {
		return keptAccess{}, fmt.Errorf("load recovered user: %w", err)
	}
	eng, err := authengine.New(db.DB, authengine.Config{BaseURL: "http://localhost", Directory: authengine.NewDirectory(db.DB)})
	if err != nil {
		return keptAccess{}, fmt.Errorf("open auth library: %w", err)
	}
	defer eng.Close()
	now := time.Now()
	var kept keptAccess
	if kept.tokens, err = liveOwnedTokens(ctx, db, eng, user.ID, now); err != nil {
		return keptAccess{}, err
	}
	agents, err := db.ListAgents(ctx, user.ID)
	if err != nil {
		return keptAccess{}, fmt.Errorf("list agents: %w", err)
	}
	for _, a := range agents {
		if a.Status != store.AgentStatusRevoked && a.ExpiresAt.After(now) {
			kept.agents = append(kept.agents, a.ID)
		}
	}
	if kept.grants, err = db.LiveMCPOAuthGrantIDs(ctx, user.ID, now.Unix()); err != nil {
		return keptAccess{}, err
	}
	if kept.SignInMethods, err = authengine.CountSignInMethods(ctx, db.DB, user.ID); err != nil {
		return keptAccess{}, err
	}
	if !revoke {
		return kept, nil
	}
	// Whatever could mint a new token goes before the token loop: agents, grants, and the passkeys and
	// linked sign-ins with the sessions they opened.
	for _, id := range kept.agents {
		if err := db.SetAgentStatus(ctx, id, store.AgentStatusRevoked, "host"); err != nil && !errors.Is(err, store.ErrAgentNotFound) {
			return kept, fmt.Errorf("revoke agent: %w", err)
		}
	}
	for _, id := range kept.grants {
		if _, err := db.RevokeMCPOAuthGrant(ctx, id, now.Unix()); err != nil {
			return kept, err
		}
	}
	if err := authengine.RemoveSignInMethods(ctx, db.DB, user.ID); err != nil {
		return kept, err
	}
	if err := endRecoveredSessions(ctx, db, user.ID); err != nil {
		return kept, err
	}
	tokens, err := liveOwnedTokens(ctx, db, eng, user.ID, now)
	if err != nil {
		return kept, err
	}
	for _, id := range tokens {
		if err := eng.RevokeToken(ctx, id); err != nil && !errors.Is(err, authengine.ErrTokenUnknown) {
			return kept, fmt.Errorf("revoke api token: %w", err)
		}
		if err := db.RevokeAPIToken(ctx, id); err != nil && !errors.Is(err, store.ErrAPITokenNotFound) {
			return kept, fmt.Errorf("revoke api token mirror: %w", err)
		}
	}
	return kept, nil
}

// liveOwnedTokens lists the usable tokens of one user. Tokens from before the sign-in library live only
// in the platform table until their first use.
func liveOwnedTokens(ctx context.Context, db *store.DB, eng *authengine.Engine, userID string, now time.Time) ([]string, error) {
	lib, err := eng.ListTokens(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list api tokens: %w", err)
	}
	old, err := db.ListAPITokens(ctx)
	if err != nil {
		return nil, fmt.Errorf("list platform api tokens: %w", err)
	}
	live := func(revoked, expires *time.Time) bool {
		return revoked == nil && (expires == nil || expires.After(now))
	}
	var ids []string
	known := map[string]bool{}
	for _, t := range lib {
		known[t.ID] = true
		if live(t.RevokedAt, t.ExpiresAt) {
			ids = append(ids, t.ID)
		}
	}
	for _, t := range old {
		if t.OwnerUserID == userID && !known[t.ID] && live(t.RevokedAt, t.ExpiresAt) {
			ids = append(ids, t.ID)
		}
	}
	return ids, nil
}

const (
	auditActionRecoverPassword = "account.password_reset_by_host"
	auditActionRecoverReset2FA = "account.2fa_reset_by_host"
	auditActionRecoverAccess   = "account.access_revoked_by_host"
)

// auditRecovery records one host recovery step on the account. detail is optional JSON.
func auditRecovery(ctx context.Context, db *store.DB, action, path, detail string) error {
	id, err := store.NewAuditEntryID()
	if err != nil {
		return fmt.Errorf("audit id: %w", err)
	}
	return db.SaveAuditEntry(ctx, store.AuditEntry{
		ID: id, ActorType: "host", ActorID: "recover-admin", ActorName: "recover-admin",
		Ability: api.AbilityRoot, Method: "CLI", Path: path, StatusCode: 200,
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: "cli", Action: action, Detail: detail,
	})
}

// auditRecoveredPassword records who was recovered and what was asked for, never the password. It is
// written before the clean-up, so --revoke-access gets its own entry once it is done.
func auditRecoveredPassword(ctx context.Context, db *store.DB, opts recoverAdminOptions, created bool) error {
	user, err := db.GetUserByEmail(ctx, opts.username)
	if err != nil {
		return fmt.Errorf("load recovered user: %w", err)
	}
	detail, err := json.Marshal(map[string]bool{
		"created": created, "temporary": !opts.permanent, "two_factor_reset": opts.reset2FA, "revoke_access_requested": opts.revokeAccess,
	})
	if err != nil {
		return fmt.Errorf("audit detail: %w", err)
	}
	return auditRecovery(ctx, db, auditActionRecoverPassword, "recover-admin/"+user.ID, string(detail))
}

// auditRevokedAccess records how much --revoke-access ended.
func auditRevokedAccess(ctx context.Context, db *store.DB, username string, access keptAccess) error {
	user, err := db.GetUserByEmail(ctx, username)
	if err != nil {
		return fmt.Errorf("load recovered user: %w", err)
	}
	detail, err := json.Marshal(map[string]int{
		"api_tokens": len(access.tokens), "agents": len(access.agents), "connected_apps": len(access.grants),
		"passkeys": access.Passkeys, "linked_sign_ins": access.Identities,
	})
	if err != nil {
		return fmt.Errorf("audit detail: %w", err)
	}
	return auditRecovery(ctx, db, auditActionRecoverAccess, "recover-admin --revoke-access/"+user.ID, string(detail))
}

// finishRecoveredSessions is the last step: a passkey, code or token used while the recovery ran may have
// opened a session after the first clean-up.
func finishRecoveredSessions(ctx context.Context, db *store.DB, username string) error {
	user, err := db.GetUserByEmail(ctx, username)
	if err != nil {
		return fmt.Errorf("load recovered user: %w", err)
	}
	return endRecoveredSessions(ctx, db, user.ID)
}

// resetRecoveredSecondFactor removes the account's second factor and audits it.
// Host only: no HTTP route reaches this.
func resetRecoveredSecondFactor(ctx context.Context, db *store.DB, username string) error {
	user, err := db.GetUserByEmail(ctx, username)
	if err != nil {
		return fmt.Errorf("load recovered user: %w", err)
	}
	if err := authengine.RemoveSecondFactor(ctx, db.DB, user.ID); err != nil {
		return fmt.Errorf("remove two-factor authentication: %w", err)
	}
	if err := auditRecovery(ctx, db, auditActionRecoverReset2FA, "recover-admin --reset-2fa/"+user.ID, ""); err != nil {
		return fmt.Errorf("two-factor removed but audit write failed: %w", err)
	}
	return nil
}

// recoveredSecondFactorLine says whether the next sign-in also asks for a code.
func recoveredSecondFactorLine(ctx context.Context, db *store.DB, username string) (string, error) {
	user, err := db.GetUserByEmail(ctx, username)
	if err != nil {
		return "", fmt.Errorf("load recovered user: %w", err)
	}
	since, err := authengine.AuthenticatorSince(ctx, db.DB, user.ID)
	if err != nil {
		return "", err
	}
	if since.IsZero() {
		return "two-factor authentication is OFF for this account: sign-in asks for the password only.", nil
	}
	return fmt.Sprintf("two-factor authentication is ON (since %s) and was kept: sign-in also asks for an authenticator or recovery code. Lost both? Run again with --reset-2fa.", since.Format(time.DateOnly)), nil
}

// checkRecoverTarget reports whether username exists. A typo must not mint a
// second root account, so an unknown name needs create.
func checkRecoverTarget(ctx context.Context, db *store.DB, username string, create bool) (exists bool, err error) {
	_, err = db.GetUserByEmail(ctx, username)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, store.ErrUserNotFound) {
		return false, fmt.Errorf("look up existing user: %w", err)
	}
	if create {
		return false, nil
	}
	users, err := db.ListUsers(ctx)
	if err != nil {
		return false, fmt.Errorf("list users: %w", err)
	}
	var admins []string
	for _, u := range users {
		if slices.Contains(u.Abilities, api.AbilityRoot) {
			admins = append(admins, strconv.Quote(u.Email))
		}
	}
	if len(admins) == 0 {
		return false, fmt.Errorf("no account named %q and no admin account exists; add --create to create it", username)
	}
	return false, fmt.Errorf("no account named %q. Admin accounts: %s. Use one of these with --username, or add --create to create a new root account", username, strings.Join(admins, ", "))
}

// newRecoveredUserID mints an opaque ID matching internal/api's own
// randomOpaqueID shape, duplicated here since that helper isn't exported.
func newRecoveredUserID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "user_" + base64.RawURLEncoding.EncodeToString(buf), nil
}

// runRecoverAdmin takes openStore as a parameter so tests can use an isolated store.
// The auth library revokes the account's sessions in the shared database, so no restart is needed.
func runRecoverAdmin(ctx context.Context, logger *slog.Logger, args []string, stdout io.Writer, openStore func(context.Context) (*store.DB, error)) error {
	opts, err := parseRecoverAdminArgs(args)
	if err != nil {
		return fmt.Errorf("parse recover-admin args: %w", err)
	}
	username, password := opts.username, opts.password

	generated := password == ""
	if generated {
		password, err = generateRandomPassword()
		if err != nil {
			return err
		}
	}
	// Refused here, before any write: the library would only refuse it after the old password is gone.
	if err := authengine.CheckPassword(password); err != nil {
		return err
	}
	if !generated {
		if msg := api.WeakPasswordWarning(password, username); msg != "" {
			_, _ = fmt.Fprintf(stdout, "warning: weak password (%s). Change it after signing in.\n", msg)
		}
	}

	db, err := openStore(ctx)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer func() {
		_ = db.Close()
	}()

	exists, err := checkRecoverTarget(ctx, db, username, opts.create)
	if err != nil {
		return err
	}
	if err := recoverAdminUser(ctx, db, username, password, !opts.permanent); err != nil {
		return err
	}
	// Written before the clean-up so an unfinished run leaves a trace. A failed write is reported at the
	// end: stopping here would lose the new password and keep the old sessions.
	auditErr := auditRecoveredPassword(ctx, db, opts, !exists)

	// The old password is already gone, so a later failure must say so.
	changed := func(err error) error {
		return fmt.Errorf("the password was changed but the recovery did not finish, run it again: %w", err)
	}
	if err := recoverAdminLibrary(ctx, db, username, password, stdout); err != nil {
		return changed(err)
	}

	if err := retireRecoveredSignIn(ctx, db, username); err != nil {
		return changed(err)
	}
	_, _ = fmt.Fprintln(stdout, "pending sign-in requests, sign-in and password reset links, pairing codes, the calendar feed, trusted browsers and signin:approve tokens for this account were cleared.")

	secondFactor := "two-factor authentication is OFF for this account: sign-in asks for the password only."
	if opts.reset2FA {
		if err := resetRecoveredSecondFactor(ctx, db, username); err != nil {
			return changed(err)
		}
		_, _ = fmt.Fprintln(stdout, "two-factor authentication REMOVED from this account (authenticator and recovery codes). Enable two-factor again after signing in.")
	} else {
		if secondFactor, err = recoveredSecondFactorLine(ctx, db, username); err != nil {
			return changed(err)
		}
	}

	access, err := recoveredAccess(ctx, db, username, opts.revokeAccess)
	if err != nil {
		return changed(err)
	}
	if opts.revokeAccess {
		auditErr = errors.Join(auditErr, auditRevokedAccess(ctx, db, username, access))
		_, _ = fmt.Fprintf(stdout, "access REVOKED for this account: %s.\n", access)
	} else {
		_, _ = fmt.Fprintf(stdout, "access KEPT for this account: %s. These work without the password. Do not recognize them? Run again with --revoke-access.\n", access)
	}
	if err := finishRecoveredSessions(ctx, db, username); err != nil {
		return changed(err)
	}

	logger.Warn("admin account recovered",
		slog.Bool("two_factor_reset", opts.reset2FA),
		slog.Bool("access_revoked", opts.revokeAccess),
		slog.String("username", username),
		slog.Bool("password_generated", generated),
	)

	// stdout write failures are ignored on purpose: the recovery already succeeded and was logged.
	if exists {
		_, _ = fmt.Fprintf(stdout, "reset existing account %q.\n", username)
	} else {
		_, _ = fmt.Fprintf(stdout, "created root account %q.\n", username)
	}
	if generated {
		_, _ = fmt.Fprintf(stdout, "generated password: %s\n", password)
	}
	if !opts.permanent {
		_, _ = fmt.Fprintln(stdout, "this password is temporary: the next dashboard sign-in asks for a new one before anything else opens.")
	}
	_, _ = fmt.Fprintln(stdout, secondFactor)
	if url, err := db.GetDashboardURL(ctx); err == nil && url != "" {
		_, _ = fmt.Fprintf(stdout, "sign in at %s\n", url)
	}
	if auditErr != nil {
		return fmt.Errorf("the recovery finished but an audit entry was not written: %w", auditErr)
	}
	return nil
}
