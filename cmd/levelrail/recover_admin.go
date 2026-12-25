package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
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
}

// parseRecoverAdminArgs parses `levelrail recover-admin` flags. An empty
// returned password means the caller should generate one: there is no
// sentinel string for "generate," an empty flag value already means that.
func parseRecoverAdminArgs(args []string) (opts recoverAdminOptions, err error) {
	fs := flag.NewFlagSet("recover-admin", flag.ContinueOnError)
	usernameFlag := fs.String("username", defaultRecoverAdminUsername, "admin username to set")
	passwordFlag := fs.String("password", "", "admin password to set (generated if omitted)")
	reset2FA := fs.Bool("reset-2fa", false, "also remove two-factor authentication from this account")
	create := fs.Bool("create", false, "create a new root account when the username does not exist")
	if err := fs.Parse(args); err != nil {
		return recoverAdminOptions{}, err
	}
	return recoverAdminOptions{username: *usernameFlag, password: *passwordFlag, reset2FA: *reset2FA, create: *create}, nil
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
func recoverAdminUser(ctx context.Context, db *store.DB, username, password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	hashStr := string(hash)

	existing, err := db.GetUserByEmail(ctx, username)
	if err == nil {
		if err := db.UpdateUserPasswordHash(ctx, existing.ID, &hashStr); err != nil {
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
	}
	if err := db.CreateUser(ctx, user); err != nil {
		return fmt.Errorf("create user: %w", err)
	}
	return nil
}

// retireRecoveredSignIn drops what a recovered account's attacker could still
// hold: waiting or approved sign-ins, live codes, trusted browsers and
// signin:approve tokens.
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

const auditActionRecoverReset2FA = "account.2fa_reset_by_host"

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
	id, err := store.NewAuditEntryID()
	if err != nil {
		return fmt.Errorf("audit id: %w", err)
	}
	if err := db.SaveAuditEntry(ctx, store.AuditEntry{
		ID: id, ActorType: "host", ActorID: "recover-admin", ActorName: "recover-admin",
		Ability: api.AbilityRoot, Method: "CLI", Path: "recover-admin --reset-2fa/" + user.ID, StatusCode: 200,
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: "cli", Action: auditActionRecoverReset2FA,
	}); err != nil {
		return fmt.Errorf("two-factor removed but audit write failed: %w", err)
	}
	return nil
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
	if err := recoverAdminUser(ctx, db, username, password); err != nil {
		return err
	}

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
	_, _ = fmt.Fprintln(stdout, "pending sign-in requests, trusted browsers and signin:approve tokens for this account were cleared.")

	if opts.reset2FA {
		if err := resetRecoveredSecondFactor(ctx, db, username); err != nil {
			return changed(err)
		}
		_, _ = fmt.Fprintln(stdout, "two-factor authentication REMOVED from this account (authenticator and recovery codes). Passkeys are kept. Enable two-factor again after signing in.")
	} else {
		_, _ = fmt.Fprintln(stdout, "two-factor authentication was left unchanged. Lost your authenticator and recovery codes? Run again with --reset-2fa.")
	}

	logger.Warn("admin account recovered",
		slog.Bool("two_factor_reset", opts.reset2FA),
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

	return nil
}
