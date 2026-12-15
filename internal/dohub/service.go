package dohub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/hubs"
)

// Secret slots: the token, and the last check kept beside it so no table is needed.
const (
	SecretService = "digitalocean-hub" //nolint:gosec // a secrets-manager namespace name, not a credential
	SecretKey     = "token"
	checkKey      = "check"
)

// TokensURL is where a person creates a personal access token.
const TokensURL = "https://cloud.digitalocean.com/account/api/tokens" //nolint:gosec // a console link, not a credential

const maxTokenLen = 256

// ErrEmptyToken means no token text was given.
var ErrEmptyToken = errors.New("token is required")

// ErrMalformedToken means the text cannot be a DigitalOcean API token.
var ErrMalformedToken = errors.New("this does not look like a DigitalOcean API token")

// ErrDomainRequired means domain_records was asked for without a domain.
var ErrDomainRequired = errors.New("domain is required for domain_records")

// NormalizeToken trims the input and refuses text that cannot be a token.
func NormalizeToken(raw string) (string, error) {
	// ref: c75642606cef
	t := strings.TrimSpace(raw)
	if t == "" {
		return "", ErrEmptyToken
	}
	if len(t) > maxTokenLen || strings.ContainsAny(t, " \t\r\n:@") {
		return "", ErrMalformedToken
	}
	return t, nil
}

// Secrets is the slice of the secrets manager the service needs.
type Secrets interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
	DeleteAll(ctx context.Context, serviceName string) error
}

// Check is the last inspection of the token. Readable and Missing name inventory kinds.
// Counts holds the totals the API reported while probing, so hub summaries need no live call.
type Check struct {
	Status          string         `json:"status"`
	Valid           bool           `json:"valid"`
	AccountReadable bool           `json:"account_readable"`
	AccountStatus   string         `json:"account_status,omitempty"`
	Readable        []string       `json:"readable_kinds"`
	Missing         []string       `json:"missing_kinds"`
	NotReadable     []string       `json:"not_readable_kinds"`
	Counts          map[string]int `json:"counts"`
	CheckedAt       time.Time      `json:"checked_at"`
}

// Check status values.
const (
	StatusActive  = "active"
	StatusLimited = "limited"
	StatusInvalid = "invalid"
)

// Help tells a person where to create the token and which scope is enough.
type Help struct {
	TokenURL string `json:"token_url"`
	Scope    string `json:"scope"`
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

func helpData() Help { return Help{TokenURL: TokensURL, Scope: "read"} }

// Service connects, rechecks and disconnects the token and serves inventory reads.
type Service struct {
	mu       sync.Mutex // serializes token writes so a failed rotation never restores over a newer one
	secrets  Secrets
	notFound error
	base     string
	sleep    func(context.Context, time.Duration)
}

// New returns a Service on the live API. notFound is the store's missing value
// error, passed in so this package stays off the secrets import graph.
func New(sec Secrets, notFound error) *Service {
	return &Service{secrets: sec, notFound: notFound, base: BaseURL}
}

// WithBase points the service at another API host, for tests.
func (s *Service) WithBase(base string) *Service { s.base = base; return s }

// WithSleep replaces the 429 wait, for tests.
func (s *Service) WithSleep(f func(context.Context, time.Duration)) *Service { s.sleep = f; return s }

func (s *Service) client(token string) *Client {
	c := NewClient(token).WithBase(s.base)
	if s.sleep != nil {
		c.WithSleep(s.sleep)
	}
	return c
}

func fatalProbe(err error) bool {
	return errors.Is(err, ErrUnreachable) || errors.Is(err, ErrRateLimited) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// Inspect proves the token and probes every list endpoint for what it may read.
// A scoped token may be refused the account; the regions probe then proves it works.
func (s *Service) Inspect(ctx context.Context, token string) (Check, error) {
	c := s.client(token)
	chk := Check{Readable: []string{}, Missing: []string{}, NotReadable: []string{KindSpaces}, Counts: map[string]int{}, CheckedAt: time.Now().UTC()}
	acct, err := c.accountStatus(ctx)
	switch {
	case err == nil:
		chk.AccountReadable, chk.AccountStatus = true, acct
	case errors.Is(err, ErrInvalidToken):
		chk.Status = StatusInvalid
		return chk, nil
	case errors.Is(err, ErrForbidden):
	default:
		if fatalProbe(err) {
			return Check{}, err
		}
	}
	for _, k := range Kinds() {
		path, ok := kindPath[k]
		if !ok {
			continue
		}
		total, err := c.probe(ctx, path)
		switch {
		case err == nil:
			chk.Readable = append(chk.Readable, k)
			chk.Counts[k] = total
			if k == KindDomains {
				chk.Readable = append(chk.Readable, KindDomainRecords)
			}
		case errors.Is(err, ErrInvalidToken):
			chk.Status = StatusInvalid
			chk.Valid, chk.Readable, chk.Missing = false, []string{}, []string{}
			return chk, nil
		case fatalProbe(err):
			return Check{}, err
		default:
			chk.Missing = append(chk.Missing, k)
			if k == KindDomains {
				chk.Missing = append(chk.Missing, KindDomainRecords)
			}
		}
	}
	chk.Valid = chk.AccountReadable || len(chk.Readable) > 0
	switch {
	case !chk.Valid:
		chk.Status = StatusInvalid
	case len(chk.Missing) > 0:
		chk.Status = StatusLimited
	default:
		chk.Status = StatusActive
	}
	return chk, nil
}

// Connect validates the token and stores it, refusing a narrower replacement.
func (s *Service) Connect(ctx context.Context, raw string) (Status, error) {
	return s.ConnectWith(ctx, raw, false)
}

// ConnectWith is Connect with the choice to let a narrower token replace the stored one.
func (s *Service) ConnectWith(ctx context.Context, raw string, allowNarrower bool) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	token, err := NormalizeToken(raw)
	if err != nil {
		return Status{}, err
	}
	chk, err := s.Inspect(ctx, token)
	if err != nil {
		return Status{}, err
	}
	if !chk.Valid {
		return Status{Help: helpData(), Check: &chk}, ErrInvalidToken
	}
	cur, curErr := s.Status(ctx)
	if curErr != nil && !allowNarrower {
		// Without the stored rights the narrower check cannot run.
		return Status{}, curErr
	}
	if curErr == nil && cur.Connected && cur.Check != nil {
		if err := hubs.Guard(cur.Check.Readable, chk.Readable, allowNarrower); err != nil {
			return Status{}, err
		}
	}
	rotated, err := hubs.Apply(ctx, hubs.Rotation{Secrets: s.secrets, Service: SecretService, Key: SecretKey, Token: token,
		Missing: func(e error) bool { return errors.Is(e, s.notFound) },
		Save:    func(ctx context.Context) error { return s.record(ctx, chk) }})
	if err != nil {
		return Status{Rotated: rotated}, err
	}
	st, err := s.Status(ctx)
	st.Rotated = rotated
	return st, err
}

// Recheck re-runs the inspection with the stored token, under the write lock so it
// never records an old token's check over a newer token.
func (s *Service) Recheck(ctx context.Context) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	token, err := s.token(ctx)
	if err != nil {
		return Status{}, err
	}
	chk, err := s.Inspect(ctx, token)
	if err != nil {
		return Status{}, err
	}
	if err := s.record(ctx, chk); err != nil {
		return Status{}, err
	}
	return s.Status(ctx)
}

func (s *Service) token(ctx context.Context) (string, error) {
	tok, err := s.secrets.Resolve(ctx, SecretService, SecretKey)
	if errors.Is(err, s.notFound) || (err == nil && tok == "") {
		return "", ErrNotConnected
	}
	return tok, err
}

func (s *Service) record(ctx context.Context, chk Check) error {
	raw, err := json.Marshal(chk)
	if err != nil {
		return fmt.Errorf("dohub: encode check: %w", err)
	}
	if err := s.secrets.SetValue(ctx, SecretService, checkKey, string(raw)); err != nil {
		return fmt.Errorf("dohub: save check: %w", err)
	}
	return nil
}

// Status returns the stored connection without calling DigitalOcean.
func (s *Service) Status(ctx context.Context) (Status, error) {
	if _, err := s.token(ctx); errors.Is(err, ErrNotConnected) {
		return Status{Help: helpData()}, nil
	} else if err != nil {
		return Status{}, err
	}
	var chk Check
	raw, err := s.secrets.Resolve(ctx, SecretService, checkKey)
	if err != nil && !errors.Is(err, s.notFound) {
		return Status{}, err
	}
	if json.Unmarshal([]byte(raw), &chk) != nil {
		chk = Check{Status: StatusInvalid}
	}
	return Status{Connected: true, Check: &chk, CheckedAt: chk.CheckedAt, Help: helpData()}, nil
}

// Disconnect deletes the token and the check. It is a no-op when nothing is connected.
func (s *Service) Disconnect(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.secrets.DeleteAll(ctx, SecretService); err != nil {
		return fmt.Errorf("dohub: delete token: %w", err)
	}
	return nil
}

// Inventory reads every row of one kind live; the API layer caches the answer.
func (s *Service) Inventory(ctx context.Context, kind, domain string) ([]Item, error) {
	if !ValidKind(kind) {
		return nil, fmt.Errorf("dohub: unknown kind %q", kind)
	}
	if kind == KindDomainRecords && strings.TrimSpace(domain) == "" {
		return nil, ErrDomainRequired
	}
	token, err := s.token(ctx)
	if err != nil {
		return nil, err
	}
	return s.client(token).Fetch(ctx, kind, domain)
}
