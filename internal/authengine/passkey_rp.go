package authengine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	theauth "github.com/glincker/theauth-go/v2"
)

// Why passkeys cannot work on this instance.
const (
	PasskeysOffNoURL     = "no_url"
	PasskeysOffIPAddress = "ip_address"
	PasskeysOffInvalid   = "invalid"
)

const passkeyLookupTimeout = 5 * time.Second

// DashboardURLSource reads the saved dashboard URL on every call.
func DashboardURLSource(db *sql.DB) func(ctx context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		var u sql.NullString
		err := db.QueryRowContext(ctx, `SELECT dashboard_url FROM ingress_settings WHERE id = 1`).Scan(&u)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", fmt.Errorf("authengine: read dashboard url: %w", err)
		}
		return u.String, nil
	}
}

// PasskeySetup is the relying party passkeys are bound to now, or why there is none.
type PasskeySetup struct {
	RPID      string
	OffReason string
}

// PasskeyImpact is what saving another dashboard URL does to registered passkeys.
type PasskeyImpact struct {
	Passkeys    int
	CurrentRPID string
	NewRPID     string
}

// passkeyHost runs passkey ceremonies on a library instance rebuilt when the
// dashboard URL changes, because the library fixes its relying party at construction.
type passkeyHost struct {
	base theauth.Config
	cfg  Config

	mu       sync.Mutex
	resolved bool
	url      string
	setup    PasskeySetup
	auth     *theauth.TheAuth
}

func newPasskeyHost(tcfg theauth.Config, cfg Config) *passkeyHost {
	// Only passkey ceremonies run here; account state and session settings stay as on the main instance.
	tcfg.APITokens = nil
	tcfg.Bootstrap = nil
	tcfg.EmailSender = nil
	tcfg.LoginThrottle = nil
	tcfg.OAuth = nil
	tcfg.ProviderResolver = nil
	tcfg.RBAC = nil
	tcfg.SAML = nil
	tcfg.SCIM = nil
	tcfg.SessionLinks = nil
	tcfg.TOTP = nil
	return &passkeyHost{base: tcfg, cfg: cfg}
}

// mfaConfigFor resolves the relying party for one dashboard URL, env overrides included.
func (h *passkeyHost) mfaConfigFor(dashboardURL string) MFAConfig {
	m := h.cfg.MFA
	m.RPOrigins = append([]string(nil), m.RPOrigins...)
	m.DashboardURL = effectiveURL(dashboardURL)
	return MFAConfigFromEnv(m)
}

func effectiveURL(saved string) string {
	if saved = strings.TrimSpace(saved); saved != "" {
		return saved
	}
	return strings.TrimSpace(os.Getenv(EnvDashboardURL))
}

func (h *passkeyHost) setupFor(dashboardURL string) PasskeySetup {
	m := h.mfaConfigFor(dashboardURL)
	if m.RPID != "" && len(m.RPOrigins) > 0 {
		return PasskeySetup{RPID: m.RPID}
	}
	if m.DashboardURL == "" {
		return PasskeySetup{OffReason: PasskeysOffNoURL}
	}
	if u, err := url.Parse(m.DashboardURL); err == nil && net.ParseIP(u.Hostname()) != nil {
		return PasskeySetup{OffReason: PasskeysOffIPAddress}
	}
	return PasskeySetup{OffReason: PasskeysOffInvalid}
}

// current returns the instance for the dashboard URL saved right now; nil means passkeys are off.
func (h *passkeyHost) current(ctx context.Context) (*theauth.TheAuth, PasskeySetup) {
	saved := h.cfg.MFA.DashboardURL
	var readErr error
	if src := h.cfg.MFA.LiveDashboardURL; src != nil {
		ctx, cancel := context.WithTimeout(ctx, passkeyLookupTimeout)
		defer cancel()
		saved, readErr = src(ctx)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if readErr != nil {
		slog.Warn("authengine: dashboard url lookup failed, keeping the last passkey host", slog.String("error", readErr.Error()))
		if !h.resolved {
			return nil, PasskeySetup{OffReason: PasskeysOffInvalid}
		}
		return h.auth, h.setup
	}
	if h.resolved && saved == h.url {
		return h.auth, h.setup
	}
	// Closing the old instance also voids its open challenges, so no ceremony finishes against the old origin.
	h.closeLocked()
	h.resolved, h.url, h.setup = true, saved, h.setupFor(saved)
	if h.setup.RPID == "" {
		return nil, h.setup
	}
	tcfg := h.base
	tcfg.WebAuthn = webAuthnConfig(h.mfaConfigFor(saved), h.cfg.TOTPIssuer)
	a, err := theauth.New(tcfg)
	if err != nil {
		slog.Error("authengine: passkeys stay off, relying party rejected", slog.String("rp_id", h.setup.RPID), slog.String("error", err.Error()))
		h.setup = PasskeySetup{OffReason: PasskeysOffInvalid}
		return nil, h.setup
	}
	h.auth = a
	return h.auth, h.setup
}

func (h *passkeyHost) closeLocked() {
	if h.auth != nil {
		h.auth.Close()
		h.auth = nil
	}
}

func (h *passkeyHost) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closeLocked()
	h.resolved = false
}

func webAuthnConfig(m MFAConfig, issuer string) *theauth.WebAuthnConfig {
	if m.RPDisplayName == "" {
		m.RPDisplayName = issuer
	}
	return &theauth.WebAuthnConfig{
		RPID:                    m.RPID,
		RPDisplayName:           m.RPDisplayName,
		RPOrigins:               m.RPOrigins,
		RequireUserVerification: m.RequireUserVerification,
		CloneWarning:            m.CloneWarning,
	}
}

// PasskeySetup reports the live relying party, or why passkeys are off.
func (m *MFA) PasskeySetup(ctx context.Context) PasskeySetup {
	_, s := m.passkeys.current(ctx)
	return s
}

// PasskeysAvailable reports whether a relying party could be derived.
func (m *MFA) PasskeysAvailable() bool {
	a, _ := m.passkeys.current(context.Background())
	return a != nil
}

// PasskeyImpact reports the passkeys that stop working if dashboardURL is saved.
// A zero Passkeys count means nothing is lost.
func (m *MFA) PasskeyImpact(ctx context.Context, dashboardURL string) (PasskeyImpact, error) {
	_, cur := m.passkeys.current(ctx)
	out := PasskeyImpact{CurrentRPID: cur.RPID, NewRPID: m.passkeys.setupFor(dashboardURL).RPID}
	if out.CurrentRPID == "" || strings.EqualFold(out.CurrentRPID, out.NewRPID) {
		return out, nil
	}
	if err := m.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM theauth_webauthn_credentials`).Scan(&out.Passkeys); err != nil {
		return out, fmt.Errorf("authengine: count passkeys: %w", err)
	}
	return out, nil
}
