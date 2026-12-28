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
	"net"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envEmergencyMaxTTL     = "APP_EMERGENCY_TOKEN_MAX_TTL"
	defaultEmergencyTTL    = time.Hour
	defaultEmergencyMaxTTL = 24 * time.Hour
	minEmergencyTTL        = time.Minute
	emergencyTokenName     = "emergency (host)"
	emergencyTokenPrefix   = "emergency"
)

var errEmergencyHelp = errors.New("usage: levelrail emergency-token [--username EMAIL] [--ttl 1h]")

// parseEmergencyTokenArgs validates the flags. The lifetime is capped so a
// forgotten emergency token cannot become a permanent root credential.
func parseEmergencyTokenArgs(args []string, lookupEnv func(string) (string, bool)) (username string, ttl time.Duration, err error) {
	fs := flag.NewFlagSet("emergency-token", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&username, "username", "", "admin account that owns the token (default: the first admin)")
	fs.DurationVar(&ttl, "ttl", defaultEmergencyTTL, "how long the token works, for example 30m or 4h")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return "", 0, errEmergencyHelp
		}
		return "", 0, fmt.Errorf("parse emergency-token args: %w", err)
	}
	maxTTL := defaultEmergencyMaxTTL
	if raw, ok := lookupEnv(envEmergencyMaxTTL); ok && raw != "" {
		d, perr := time.ParseDuration(raw)
		if perr != nil || d <= 0 {
			return "", 0, fmt.Errorf("%s %q is not a positive duration", envEmergencyMaxTTL, raw)
		}
		maxTTL = d
	}
	if ttl < minEmergencyTTL || ttl > maxTTL {
		return "", 0, fmt.Errorf("--ttl must be between %s and %s", minEmergencyTTL, maxTTL)
	}
	return strings.TrimSpace(username), ttl, nil
}

// pickEmergencyOwner finds the account the token acts as: the named one, or
// the first user holding the root ability.
func pickEmergencyOwner(ctx context.Context, db *store.DB, username string) (*store.User, error) {
	if username != "" {
		u, err := db.GetUserByEmail(ctx, username)
		if err != nil {
			return nil, fmt.Errorf("load user %q: %w", username, err)
		}
		// A token never exceeds its owner, so a root token for anyone else would do nothing.
		if !slices.Contains(u.Abilities, api.AbilityRoot) {
			return nil, fmt.Errorf("user %q is not an admin; name an admin account or run recover-admin first", username)
		}
		return u, nil
	}
	users, err := db.ListUsers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	for i := range users {
		if slices.Contains(users[i].Abilities, api.AbilityRoot) {
			return &users[i], nil
		}
	}
	return nil, errors.New("no admin account exists; run recover-admin first")
}

func randomEmergencyID(prefix string) (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate id: %w", err)
	}
	return prefix + base64.RawURLEncoding.EncodeToString(buf), nil
}

// emergencyAPIURL builds the CLI URL from the service's own listen address so the
// printed command works on a host that binds a non-default address.
func emergencyAPIURL(getenv func(string) string) string {
	host, port, err := net.SplitHostPort(resolveHTTPAddr(getenv, false))
	if err != nil {
		return "http://localhost:8080"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func emergencyClientName() string {
	b, err := loadBrand()
	if err != nil {
		return brand.DefaultClientCommand()
	}
	return b.ClientCommand()
}

// Needs the same host access as recover-admin; the secret is printed once and never stored in plaintext.
func runEmergencyToken(ctx context.Context, logger *slog.Logger, args []string, stdout io.Writer, openStore func(context.Context) (*store.DB, error)) error {
	username, ttl, err := parseEmergencyTokenArgs(args, os.LookupEnv)
	if err != nil {
		return err
	}
	db, err := openStore(ctx)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer func() { _ = db.Close() }()

	owner, err := pickEmergencyOwner(ctx, db, username)
	if err != nil {
		return err
	}
	eng, err := authengine.New(db.DB, authengine.Config{
		BaseURL:     "http://localhost",
		TokenPrefix: emergencyTokenPrefix,
		Directory:   authengine.NewDirectory(db.DB),
	})
	if err != nil {
		return fmt.Errorf("start auth engine: %w", err)
	}

	now := time.Now().UTC()
	revoked, err := revokeOldestEmergencyTokens(ctx, db, eng, emergencyMaxLive(ctx, db), now)
	if err != nil {
		return err
	}
	expires := now.Add(ttl)
	abilities := []string{api.AbilityRoot}
	raw, rec, err := eng.MintToken(ctx, authengine.MintInput{
		OwnerLegacyID: owner.ID, Name: emergencyTokenName, Abilities: abilities, ExpiresAt: &expires,
	})
	if err != nil {
		return fmt.Errorf("mint emergency token: %w", err)
	}
	legacyID, err := randomEmergencyID("tok_")
	if err != nil {
		return err
	}
	mirror := store.APIToken{
		ID: legacyID, Name: rec.Name, TokenHash: rec.HashHex, Abilities: abilities,
		CreatedAt: rec.CreatedAt, ExpiresAt: &expires, OwnerUserID: owner.ID,
	}
	if err := db.SaveAPIToken(ctx, mirror); err != nil {
		_ = eng.RevokeToken(ctx, rec.EngineID)
		return fmt.Errorf("save emergency token: %w", err)
	}
	if err := eng.LinkToken(ctx, legacyID, rec.EngineID); err != nil {
		return fmt.Errorf("link emergency token: %w", err)
	}
	auditID, err := randomEmergencyID("aud_")
	if err != nil {
		return err
	}
	if err := db.SaveAuditEntry(ctx, store.AuditEntry{
		ID: auditID, ActorType: "system", ActorID: "host", ActorName: "emergency-token",
		Ability: api.AbilityRoot, Method: "CLI", Path: "emergency-token " + owner.Email,
		StatusCode: 200, RemoteAddr: "host", Detail: fmt.Sprintf(`{"revoked_oldest":%d}`, revoked), CreatedAt: time.Now().UTC().Format(time.RFC3339), ClientKind: "system",
	}); err != nil {
		// Fail closed: a token with no audit trail must not stay valid.
		if rerr := eng.RevokeToken(ctx, rec.EngineID); rerr != nil {
			logger.Error("emergency token revoke after audit failure failed", slog.String("error", rerr.Error()))
		}
		_ = db.RevokeAPIToken(ctx, legacyID)
		return fmt.Errorf("audit emergency token: %w", err)
	}
	logger.Warn("emergency token minted", slog.String("owner", owner.Email), slog.String("token_id", legacyID), slog.Time("expires_at", expires))

	_, _ = fmt.Fprintf(stdout, "emergency token for %q (root), valid until %s:\n\n  %s\n\n", owner.Email, expires.Format(time.RFC3339), raw)
	_, _ = fmt.Fprintf(stdout, "shown once. Use it with the CLI:\n  APP_API_URL=%s APP_API_TOKEN=<token> %s <command>\n", emergencyAPIURL(os.Getenv), emergencyClientName())
	_, _ = fmt.Fprintln(stdout, "It expires on its own; revoke it earlier under Settings, CLI Access.")
	if revoked > 0 {
		_, _ = fmt.Fprintf(stdout, "revoked %d older emergency tokens to stay within tokens.emergency_max_live\n", revoked)
	}
	return nil
}
