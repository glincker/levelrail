package cloudflarehub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// SecretService and SecretKey name the token inside the secrets manager.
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
	SaveCloudflareHub(ctx context.Context, h store.CloudflareHub) error
	DeleteCloudflareHub(ctx context.Context) error
	SetSecretExpiry(ctx context.Context, app, key string, expiresAt *time.Time) error
}

// Secrets is the slice of the secrets manager the service needs.
type Secrets interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
	DeleteAll(ctx context.Context, serviceName string) error
}

// Status is the token-free view of the connection.
type Status struct {
	Connected bool      `json:"connected"`
	Check     *Check    `json:"check,omitempty"`
	CheckedAt time.Time `json:"checked_at,omitzero"`
	Help      Help      `json:"help"`
}

// Service connects, rechecks and disconnects the Cloudflare token.
type Service struct {
	store     Store
	secrets   Secrets
	inspector *Inspector
}

// New returns a Service. A nil inspector uses the live API.
func New(s Store, sec Secrets, in *Inspector) *Service {
	if in == nil {
		in = NewInspector()
	}
	return &Service{store: s, secrets: sec, inspector: in}
}

// Connect validates the token, stores it in the secrets manager and records the check.
func (s *Service) Connect(ctx context.Context, raw string) (Status, error) {
	token, err := NormalizeToken(raw)
	if err != nil {
		return Status{}, err
	}
	chk, err := s.inspector.Inspect(ctx, token)
	if err != nil {
		return Status{}, err
	}
	if !chk.Valid {
		return Status{Help: HelpData(), Check: &chk}, ErrInvalidToken
	}
	if err := s.secrets.SetValue(ctx, SecretService, SecretKey, token); err != nil {
		return Status{}, fmt.Errorf("cloudflarehub: save token: %w", err)
	}
	if err := s.record(ctx, chk); err != nil {
		_ = s.secrets.DeleteAll(ctx, SecretService)
		return Status{}, err
	}
	return s.Status(ctx)
}

// Recheck re-runs the inspection with the stored token.
func (s *Service) Recheck(ctx context.Context) (Status, error) {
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
	if err := s.record(ctx, chk); err != nil {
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

// record saves the check and feeds the expiry into the existing secret expiry alerts.
func (s *Service) record(ctx context.Context, chk Check) error {
	raw, err := json.Marshal(chk)
	if err != nil {
		return fmt.Errorf("cloudflarehub: encode check: %w", err)
	}
	h := store.CloudflareHub{SecretRef: SecretService + "/" + SecretKey, TokenType: chk.TokenType, AccountID: chk.AccountID,
		LastCheck: string(raw), CheckedAt: chk.CheckedAt}
	if chk.ExpiresAt != nil {
		h.ExpiresAt = *chk.ExpiresAt
	}
	if chk.NotBefore != nil {
		h.NotBefore = *chk.NotBefore
	}
	if err := s.store.SaveCloudflareHub(ctx, h); err != nil {
		return err
	}
	if err := s.store.SetSecretExpiry(ctx, SecretService, SecretKey, chk.ExpiresAt); err != nil {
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
	if err := s.secrets.DeleteAll(ctx, SecretService); err != nil {
		return fmt.Errorf("cloudflarehub: delete token: %w", err)
	}
	return s.store.DeleteCloudflareHub(ctx)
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
	var chk Check
	if json.Unmarshal([]byte(h.LastCheck), &chk) != nil || !chk.Valid {
		return "", nil
	}
	if !h.ExpiresAt.IsZero() && time.Now().After(h.ExpiresAt) {
		return "", nil
	}
	for _, f := range chk.Features {
		if f.Feature == feature && f.Enabled {
			return s.secrets.Resolve(ctx, SecretService, SecretKey)
		}
	}
	return "", nil
}
