package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"
	"unicode"

	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// HostLoginLinkActor is the audit actor for links minted on the server host.
const HostLoginLinkActor = "host"

const hostOSUserMaxLen = 64

// hostMinterName is the audit name of a host-made link's creator.
func hostMinterName(osUser string) string {
	if osUser == "" {
		return HostLoginLinkActor
	}
	return HostLoginLinkActor + " (" + osUser + ")"
}

// cleanHostOSUser keeps an environment-supplied account name printable and short.
func cleanHostOSUser(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, name))
	if runes := []rune(name); len(runes) > hostOSUserMaxLen {
		return string(runes[:hostOSUserMaxLen])
	}
	return name
}

// HostLoginLinkMaxTTL is the hard ceiling for a host-minted link, whatever the setting says.
const HostLoginLinkMaxTTL = 15 * time.Minute

// Refusals from MintHostLoginLink.
var (
	// ErrHostLoginLinkDisabled means the auth.login_link_enabled setting is off.
	ErrHostLoginLinkDisabled = errors.New("one-time login links are turned off (setting auth.login_link_enabled)")
	// ErrHostLoginLinkLocked means the instance is under emergency lock.
	ErrHostLoginLinkLocked = errors.New("the instance is under emergency lock; lift it with emergency-unlock first")
	// ErrHostLoginLinkNoAdmin means setup has not made an instance admin yet.
	ErrHostLoginLinkNoAdmin = errors.New("no instance admin account exists yet; finish setup with setup-token")
	// ErrHostLoginLinkTTL means the requested lifetime is outside 1s to 15m.
	ErrHostLoginLinkTTL = errors.New("ttl must be between 1s and 15m")
	// ErrHostLoginLinkAccount means the target is disabled or must use single sign-on.
	ErrHostLoginLinkAccount = errors.New("this account is disabled or must sign in with single sign-on")
	// ErrHostLoginLinkPassword means the target must change its password first.
	ErrHostLoginLinkPassword = errors.New(passwordChangeRequiredMessage)
)

// HostLoginLinkStore is what minting a link from the host reads and writes.
type HostLoginLinkStore interface {
	AuthStore
	SSOStore
	EmergencyLockState(ctx context.Context) (store.EmergencyLock, error)
	CreateLoginLink(ctx context.Context, l store.LoginLink) error
	RevokeLoginLink(ctx context.Context, id string, now time.Time) error
	SaveAuditEntry(ctx context.Context, e store.AuditEntry) error
}

// HostLoginLinkSettings reads the live login link settings.
type HostLoginLinkSettings interface {
	Bool(ctx context.Context, key string) bool
	Limit(ctx context.Context, key string) int
}

// HostLoginLink is a freshly minted link; Token is shown once and never stored.
type HostLoginLink struct {
	ID        string
	Token     string
	UserID    string
	Email     string
	ExpiresAt time.Time
	TTL       time.Duration
}

// LoginLinkPath is the dashboard path for token; the fragment never reaches a server log.
func LoginLinkPath(token string) string {
	// ref: ee613ba0077e
	return "/login#link=" + token
}

// MintHostLoginLink mints a single-use login link with host authority: the
// caller proved it by opening the data directory. userRef empty means the setup admin.
// eng may be nil, as for a router without an auth engine.
func MintHostLoginLink(ctx context.Context, db HostLoginLinkStore, eng *authengine.Engine, settings HostLoginLinkSettings, userRef string, ttl time.Duration, now time.Time) (HostLoginLink, error) {
	return MintHostLoginLinkAs(ctx, db, eng, settings, userRef, "", ttl, now)
}

// MintHostLoginLinkAs also records hostUser, the OS account the host reports ran the command.
func MintHostLoginLinkAs(ctx context.Context, db HostLoginLinkStore, eng *authengine.Engine, settings HostLoginLinkSettings, userRef, hostUser string, ttl time.Duration, now time.Time) (HostLoginLink, error) {
	if ttl < 0 || (ttl > 0 && ttl < time.Second) || ttl > HostLoginLinkMaxTTL {
		return HostLoginLink{}, ErrHostLoginLinkTTL
	}
	if !settings.Bool(ctx, runtimesettings.KeyAuthLoginLinkEnabled) {
		return HostLoginLink{}, ErrHostLoginLinkDisabled
	}
	lock, err := db.EmergencyLockState(ctx)
	if err != nil {
		return HostLoginLink{}, fmt.Errorf("read emergency lock: %w", err)
	}
	if lock.Locked {
		return HostLoginLink{}, ErrHostLoginLinkLocked
	}
	users, err := db.ListUsers(ctx)
	if err != nil {
		return HostLoginLink{}, fmt.Errorf("list users: %w", err)
	}
	admin := hostLoginLinkAdmin(users)
	if admin == nil {
		return HostLoginLink{}, ErrHostLoginLinkNoAdmin
	}
	target := admin
	if ref := strings.TrimSpace(userRef); ref != "" {
		target = nil
		for i := range users {
			if users[i].ID == ref || strings.EqualFold(users[i].Email, ref) {
				target = &users[i]
				break
			}
		}
		if target == nil {
			return HostLoginLink{}, fmt.Errorf("no account %q: %w", ref, store.ErrUserNotFound)
		}
	}
	// Same target checks as the API mint, through the same router helpers, so no dead link is printed.
	rt := &Router{auth: db, sso: db, authEngine: eng, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if rt.ssoBlocksLocalSignIn(ctx, target.ID) {
		return HostLoginLink{}, ErrHostLoginLinkAccount
	}
	mustChange, err := rt.mustChangePassword(ctx, target.ID)
	if err != nil {
		return HostLoginLink{}, err
	}
	if mustChange {
		return HostLoginLink{}, ErrHostLoginLinkPassword
	}
	// The redeem check wants a root minter and lets a root sign in only as itself.
	minter := admin.ID
	if hasAbility(target.Abilities, AbilityRoot) {
		minter = target.ID
	}
	maxTTL := time.Duration(settings.Limit(ctx, runtimesettings.KeyAuthLoginLinkTTLSeconds)) * time.Second
	if maxTTL <= 0 || maxTTL > HostLoginLinkMaxTTL {
		maxTTL = HostLoginLinkMaxTTL
	}
	if ttl == 0 || ttl > maxTTL {
		ttl = maxTTL
	}
	plaintext, err := randomToken()
	if err != nil {
		return HostLoginLink{}, fmt.Errorf("generate token: %w", err)
	}
	id, err := randomOpaqueID(loginLinkIDPrefix)
	if err != nil {
		return HostLoginLink{}, err
	}
	osUser := cleanHostOSUser(hostUser)
	now = now.UTC()
	link := store.LoginLink{
		ID: id, TokenHash: hashToken(plaintext), UserID: target.ID, MintedBy: minter,
		MintedOnHost: true, HostOSUser: osUser,
		CreatedAt: now, ExpiresAt: now.Add(ttl),
	}
	if err := db.CreateLoginLink(ctx, link); err != nil {
		return HostLoginLink{}, fmt.Errorf("save login link: %w", err)
	}
	// A lock taken while this link was written must still win.
	if lock, err := db.EmergencyLockState(ctx); err != nil || lock.Locked {
		_ = db.RevokeLoginLink(ctx, id, now)
		if err != nil {
			return HostLoginLink{}, fmt.Errorf("read emergency lock: %w", err)
		}
		return HostLoginLink{}, ErrHostLoginLinkLocked
	}
	if err := auditHostLoginLink(ctx, db, link); err != nil {
		// An unaudited capability must not survive.
		_ = db.RevokeLoginLink(ctx, id, now)
		return HostLoginLink{}, err
	}
	return HostLoginLink{ID: id, Token: plaintext, UserID: target.ID, Email: target.Email, ExpiresAt: link.ExpiresAt, TTL: ttl}, nil
}

// hostLoginLinkAdmin picks the setup admin, else the oldest root account.
func hostLoginLinkAdmin(users []store.User) *store.User {
	var oldest *store.User
	for i := range users {
		if !hasAbility(users[i].Abilities, AbilityRoot) {
			continue
		}
		if users[i].IsFirstUser {
			return &users[i]
		}
		if oldest == nil || users[i].CreatedAt.Before(oldest.CreatedAt) {
			oldest = &users[i]
		}
	}
	return oldest
}

func auditHostLoginLink(ctx context.Context, db HostLoginLinkStore, link store.LoginLink) error {
	auditID, err := store.NewAuditEntryID()
	if err != nil {
		return fmt.Errorf("audit id: %w", err)
	}
	detail, err := json.Marshal(map[string]string{"user_id": link.UserID})
	if err != nil {
		return fmt.Errorf("audit detail: %w", err)
	}
	if err := db.SaveAuditEntry(ctx, store.AuditEntry{
		ID: auditID, ActorType: "system", ActorID: HostLoginLinkActor, ActorName: hostMinterName(link.HostOSUser),
		Ability: store.AuditActionLoginLinkMint, Action: store.AuditActionLoginLinkMint,
		Method: "CLI", Path: loginLinkAuditPrefix + link.ID, StatusCode: 201, RemoteAddr: HostLoginLinkActor,
		CreatedAt: store.FormatAuditTime(link.CreatedAt), ClientKind: auditClientKindSystem, Detail: string(detail),
	}); err != nil {
		return fmt.Errorf("save audit entry: %w", err)
	}
	return nil
}
