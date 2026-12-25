package cloudflarehub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/hubs"
	"github.com/glincker/levelrail/internal/store"
)

// SecretService and SecretKey name the primary token inside the secrets manager.
const (
	SecretService = "cloudflare-hub" //nolint:gosec // a secrets-manager namespace name, not a credential
	SecretKey     = "token"
)

// TokensURL is where a person creates or edits an API token.
const TokensURL = profileTokensURL

var (
	// ErrGlobalKey means the input looks like a Global API Key, which the hub refuses.
	ErrGlobalKey = errors.New("this looks like a Global API Key (or an email and key pair); create a scoped API token instead")
	// ErrEmptyToken means no token text was given.
	ErrEmptyToken = errors.New("token is required")
	// ErrInvalidToken means Cloudflare did not accept the token as active.
	ErrInvalidToken = errors.New("cloudflare rejected the token or it is not active")
	// ErrNotConnected means no token is stored.
	ErrNotConnected = errors.New("cloudflare is not connected")
)

var globalKeyRE = regexp.MustCompile(`^[0-9a-fA-F]{37}$`)

// NormalizeToken trims the input and refuses anything that looks like a Global API Key.
func NormalizeToken(raw string) (string, error) {
	// ref: 66d60fcdcda1
	t := strings.TrimSpace(raw)
	if t == "" {
		return "", ErrEmptyToken
	}
	if strings.ContainsAny(t, "@: \t\r\n") || globalKeyRE.MatchString(t) {
		return "", ErrGlobalKey
	}
	return t, nil
}

// Store is the persistence the service needs.
type Store interface {
	GetCloudflareHub(ctx context.Context) (*store.CloudflareHub, error)
	GetCloudflareAccount(ctx context.Context, id string) (*store.CloudflareAccount, error)
	ListCloudflareAccounts(ctx context.Context) ([]store.CloudflareAccount, error)
	SaveCloudflareAccount(ctx context.Context, a store.CloudflareAccount) error
	RenameCloudflareAccount(ctx context.Context, id, name string) error
	SetCloudflareAccountZones(ctx context.Context, id string, zones []string, at time.Time) error
	DeleteCloudflareAccount(ctx context.Context, id string) error
	SetSecretExpiry(ctx context.Context, app, key string, expiresAt *time.Time) error
}

// Secrets is the slice of the secrets manager the service needs.
type Secrets interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
	DeleteValue(ctx context.Context, serviceName, envKey string) error
	DeleteAll(ctx context.Context, serviceName string) error
}

// Status is the token-free view of the connection.
type Status struct {
	Connected bool      `json:"connected"`
	Check     *Check    `json:"check,omitempty"`
	CheckedAt time.Time `json:"checked_at,omitzero"`
	Help      Help      `json:"help"`
	// Rotated is set when a stored token was replaced; it stays out of the JSON.
	Rotated bool `json:"-"`
}

// Service connects, rechecks and disconnects Cloudflare tokens. Methods without an account act on the primary one.
type Service struct {
	mu        sync.Mutex // serializes token writes (connect, roll, disconnect) and lookups by zone
	store     Store
	secrets   Secrets
	inspector *Inspector
	notFound  error
	zonesTTL  func(context.Context) time.Duration
	// zonesRetry spaces out listings for unknown domains and failing accounts.
	zonesRetry func(context.Context) time.Duration
	// listing lets one lookup list zones at a time; missAt and zoneFails are guarded by mu.
	listing   chan struct{}
	missAt    time.Time
	zoneFails map[string]zoneFailure
}

// WithSecretNotFound sets the store's missing value error, so a rotation can tell an
// absent token from an unreadable one without importing the secrets package.
func (s *Service) WithSecretNotFound(err error) *Service {
	s.notFound = err
	return s
}

// New returns a Service. A nil inspector uses the live API.
func New(s Store, sec Secrets, in *Inspector) *Service {
	if in == nil {
		in = NewInspector()
	}
	return &Service{store: s, secrets: sec, inspector: in, listing: make(chan struct{}, 1), zoneFails: map[string]zoneFailure{}}
}

// Connect validates the token and stores it, refusing a narrower replacement.
func (s *Service) Connect(ctx context.Context, raw string) (Status, error) {
	return s.ConnectWith(ctx, raw, false)
}

// rights lists what a check lets the token do: enabled features plus write scopes when readable.
func rights(c Check) []string {
	out := []string{}
	for _, f := range c.Features {
		if f.Enabled {
			out = append(out, f.Feature)
		}
	}
	if c.PermissionsReadable {
		for _, g := range c.PermissionGroups {
			if strings.HasSuffix(g, " Write") {
				out = append(out, "write: "+g)
			}
		}
	}
	return out
}

// ConnectWith is Connect with the choice to let a narrower token replace the stored one.
func (s *Service) ConnectWith(ctx context.Context, raw string, allowNarrower bool) (Status, error) {
	st, err := s.connectPrimary(ctx, raw, allowNarrower)
	if err == nil {
		s.listNewAccounts(ctx)
	}
	return st, err
}

func (s *Service) connectPrimary(ctx context.Context, raw string, allowNarrower bool) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, rotated, err := s.connectLocked(ctx, store.CloudflarePrimaryAccountID, "", raw, allowNarrower)
	if err != nil {
		st.Rotated = rotated
		return st, err
	}
	st, err = s.Status(ctx)
	st.Rotated = rotated
	return st, err
}

// connectLocked checks the token and stores it for one account. The status is only filled for a
// refused token.
func (s *Service) connectLocked(ctx context.Context, id, name, raw string, allowNarrower bool) (Status, bool, error) {
	token, err := NormalizeToken(raw)
	if err != nil {
		return Status{}, false, err
	}
	chk, err := s.inspector.Inspect(ctx, token)
	if err != nil {
		return Status{}, false, err
	}
	if !chk.Valid {
		return Status{Help: HelpData(), Check: &chk}, false, ErrInvalidToken
	}
	prev, prevErr := s.store.GetCloudflareAccount(ctx, id)
	missing := errors.Is(prevErr, store.ErrCloudflareAccountNotFound)
	switch {
	case prevErr != nil && !missing && !allowNarrower:
		// The stored rights cannot be read, so the narrower check cannot run either.
		return Status{}, false, fmt.Errorf("cloudflarehub: read stored hub: %w", prevErr)
	case prevErr == nil:
		var old Check
		if err := json.Unmarshal([]byte(prev.LastCheck), &old); err != nil {
			if prev.LastCheck != "" && !allowNarrower {
				return Status{}, false, fmt.Errorf("cloudflarehub: stored check is unreadable, recheck first or allow a narrower token: %w", err)
			}
		} else if err := hubs.Guard(rights(old), rights(chk), allowNarrower); err != nil {
			return Status{}, false, err
		}
	}
	key := accountSecretKey(id)
	rotated, err := hubs.Apply(ctx, hubs.Rotation{Secrets: accountSlot{Secrets: s.secrets, key: key}, Service: SecretService, Key: key, Token: token,
		// Without the sentinel, only a hub with no row counts as having no token, so a read
		// failure on a connected hub stops the rotation instead of wiping the token.
		Missing: func(e error) bool {
			if s.notFound != nil {
				return errors.Is(e, s.notFound)
			}
			return missing
		},
		Save: func(ctx context.Context) error { return s.record(ctx, id, name, chk) },
		Undo: func(ctx context.Context) error {
			if prevErr != nil {
				return nil
			}
			var exp *time.Time
			if !prev.ExpiresAt.IsZero() {
				exp = &prev.ExpiresAt
			}
			if err := s.store.SaveCloudflareAccount(ctx, *prev); err != nil {
				return err
			}
			return s.store.SetSecretExpiry(ctx, SecretService, key, exp)
		}})
	if err != nil && missing && !rotated {
		// The token is gone again, so a row written before the failure must not stay.
		if derr := s.store.DeleteCloudflareAccount(context.WithoutCancel(ctx), id); derr != nil {
			err = errors.Join(err, derr)
		}
	}
	return Status{}, rotated, err
}

// Recheck re-runs the inspection with the stored token. It holds the write lock so a
// slow check of an old token never records over a newer token's check.
func (s *Service) Recheck(ctx context.Context) (Status, error) {
	s.mu.Lock()
	st, err := s.recheckLocked(ctx)
	s.mu.Unlock()
	if err == nil {
		s.listNewAccounts(ctx)
	}
	return st, err
}

func (s *Service) recheckLocked(ctx context.Context) (Status, error) {
	if _, err := s.store.GetCloudflareHub(ctx); err != nil {
		return Status{}, mapNotFound(err)
	}
	token, err := s.secrets.Resolve(ctx, SecretService, SecretKey)
	if err != nil || token == "" {
		return Status{}, ErrNotConnected
	}
	chk, err := s.inspector.Inspect(ctx, token)
	if err != nil {
		return Status{}, err
	}
	if err := s.record(ctx, store.CloudflarePrimaryAccountID, "", chk); err != nil {
		return Status{}, err
	}
	return s.Status(ctx)
}

func mapNotFound(err error) error {
	if errors.Is(err, store.ErrCloudflareHubNotFound) {
		return ErrNotConnected
	}
	return err
}

// record saves the check and feeds the expiry into the existing secret expiry alerts. An empty
// name keeps the stored one.
func (s *Service) record(ctx context.Context, id, name string, chk Check) error {
	raw, err := json.Marshal(chk)
	if err != nil {
		return fmt.Errorf("cloudflarehub: encode check: %w", err)
	}
	key := accountSecretKey(id)
	h := store.CloudflareHub{SecretRef: SecretService + "/" + key, TokenType: chk.TokenType, AccountID: chk.AccountID,
		LastCheck: string(raw), CheckedAt: chk.CheckedAt}
	if chk.ExpiresAt != nil {
		h.ExpiresAt = *chk.ExpiresAt
	}
	if chk.NotBefore != nil {
		h.NotBefore = *chk.NotBefore
	}
	if err := s.store.SaveCloudflareAccount(ctx, store.CloudflareAccount{ID: id, Name: name, CloudflareHub: h}); err != nil {
		return err
	}
	// A new token deserves a new try.
	delete(s.zoneFails, id)
	if err := s.store.SetSecretExpiry(ctx, SecretService, key, chk.ExpiresAt); err != nil {
		return fmt.Errorf("cloudflarehub: set token expiry: %w", err)
	}
	return nil
}

// Status returns the stored connection without calling Cloudflare.
func (s *Service) Status(ctx context.Context) (Status, error) {
	h, err := s.store.GetCloudflareHub(ctx)
	if errors.Is(err, store.ErrCloudflareHubNotFound) {
		return Status{Help: HelpData()}, nil
	}
	if err != nil {
		return Status{}, err
	}
	var chk Check
	if err := json.Unmarshal([]byte(h.LastCheck), &chk); err != nil {
		chk = Check{}
	}
	return Status{Connected: true, Check: &chk, CheckedAt: h.CheckedAt, Help: HelpData()}, nil
}

// Disconnect deletes the secret and the record. It is a no-op when nothing is connected.
func (s *Service) Disconnect(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.removeLocked(ctx, store.CloudflarePrimaryAccountID)
}

// TokenFor returns the hub token when a feature's own credential is empty. It answers ""
// when nothing is connected, the token is not active, or the last check did not enable the feature.
func (s *Service) TokenFor(ctx context.Context, feature string) (string, error) {
	if s == nil {
		return "", nil
	}
	h, err := s.store.GetCloudflareHub(ctx)
	if errors.Is(err, store.ErrCloudflareHubNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return s.usableToken(ctx, *h, SecretKey, feature)
}

// usableToken resolves the token under key when the last check allows the feature, "" otherwise.
func (s *Service) usableToken(ctx context.Context, h store.CloudflareHub, key, feature string) (string, error) {
	var chk Check
	if json.Unmarshal([]byte(h.LastCheck), &chk) != nil || !chk.Valid {
		return "", nil
	}
	if !h.ExpiresAt.IsZero() && time.Now().After(h.ExpiresAt) {
		return "", nil
	}
	for _, f := range chk.Features {
		if f.Feature == feature && f.Enabled {
			return s.secrets.Resolve(ctx, SecretService, key)
		}
	}
	return "", nil
}
