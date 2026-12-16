package awshub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/cloudconn"
	"github.com/glincker/levelrail/internal/hubs"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/secretsource"
)

// Secret slots: the credential bundle, and the last check kept beside it so no table is needed.
const (
	SecretService = "aws-hub"     //nolint:gosec // a secrets-manager namespace name, not a credential
	SecretKey     = "credentials" //nolint:gosec // a slot name, not a credential
	checkKey      = "check"
	ConsoleURL    = "https://console.aws.amazon.com/iam/home#/users" //nolint:gosec // a console link, not a credential
	maxFieldLen   = 2048
)

var (
	// ErrBadInput means the connect request cannot be a valid AWS credential.
	ErrBadInput = errors.New("aws credential is not valid")
	// ErrInvalidCredentials means AWS rejected the credential.
	ErrInvalidCredentials = errors.New("aws rejected the credential or it is not active")
	// ErrUnreachable means AWS could not be reached.
	ErrUnreachable = errors.New("aws could not be reached")
	// ErrNotConnected means no credential is stored.
	ErrNotConnected = errors.New("aws is not connected")
)

// Input is one connect request. With no keys the ambient credential chain of the server is used,
// optionally assuming RoleARN.
type Input struct {
	Region          string `json:"region"`
	AccessKeyID     string `json:"access_key_id,omitempty"`
	SecretAccessKey string `json:"secret_access_key,omitempty"`
	SessionToken    string `json:"session_token,omitempty"`
	RoleARN         string `json:"role_arn,omitempty"`
}

func (in Input) keys() bool { return in.AccessKeyID != "" || in.SecretAccessKey != "" }

// Normalize trims the input and refuses shapes that cannot be a credential.
func (in Input) Normalize() (Input, error) {
	// ref: d32e529eae18
	in.Region, in.AccessKeyID = strings.TrimSpace(in.Region), strings.TrimSpace(in.AccessKeyID)
	in.SecretAccessKey, in.SessionToken = strings.TrimSpace(in.SecretAccessKey), strings.TrimSpace(in.SessionToken)
	in.RoleARN = strings.TrimSpace(in.RoleARN)
	if in.Region == "" {
		return in, fmt.Errorf("%w: region is required", ErrBadInput)
	}
	if (in.AccessKeyID == "") != (in.SecretAccessKey == "") {
		return in, fmt.Errorf("%w: access_key_id and secret_access_key go together", ErrBadInput)
	}
	if in.SessionToken != "" && !in.keys() {
		return in, fmt.Errorf("%w: session_token needs access keys", ErrBadInput)
	}
	for _, v := range []string{in.Region, in.AccessKeyID, in.SecretAccessKey, in.SessionToken, in.RoleARN} {
		if len(v) > maxFieldLen || strings.ContainsAny(v, " \t\r\n") {
			return in, fmt.Errorf("%w: a field has spaces or is too long", ErrBadInput)
		}
	}
	return in, nil
}

// Secrets is the slice of the secrets manager the service needs.
type Secrets interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
	DeleteAll(ctx context.Context, serviceName string) error
}

// Check is the last inspection. Readable and Missing name inventory kinds; Counts feed the hub summary.
type Check struct {
	Status    string         `json:"status"`
	Valid     bool           `json:"valid"`
	Readable  []string       `json:"readable_kinds"`
	Missing   []string       `json:"missing_kinds"`
	Counts    map[string]int `json:"counts"`
	Account   string         `json:"account,omitempty"`
	CheckedAt time.Time      `json:"checked_at"`
}

// Check status values.
const (
	StatusActive  = "active"
	StatusLimited = "limited"
	StatusInvalid = "invalid"
)

// Help tells a person where to create the credential and which permission is enough.
type Help struct {
	TokenURL string `json:"token_url"`
	Scope    string `json:"scope"`
}

// Status is the secret-free view of the connection.
type Status struct {
	Connected bool      `json:"connected"`
	Region    string    `json:"region,omitempty"`
	Mode      string    `json:"mode,omitempty"`
	Check     *Check    `json:"check,omitempty"`
	CheckedAt time.Time `json:"checked_at,omitzero"`
	Help      Help      `json:"help"`
	// Rotated is set when a stored credential was replaced; it stays out of the JSON.
	Rotated bool `json:"-"`
}

func helpData() Help { return Help{TokenURL: ConsoleURL, Scope: "ReadOnlyAccess"} }

// Service connects, rechecks and disconnects the AWS credential and serves inventory reads.
type Service struct {
	mu      sync.Mutex // serializes credential writes so a failed rotation never restores over a newer one
	secrets Secrets
	prov    *cloudconn.AWSProvider
	readers Readers
}

// New returns a Service on the live SDK; pass a zero AWSOptions provider in production.
func New(sec Secrets, prov *cloudconn.AWSProvider) *Service {
	return &Service{secrets: sec, prov: prov, readers: LiveReaders}
}

// WithReaders replaces the SDK client factory, for tests.
func (s *Service) WithReaders(r Readers) *Service { s.readers = r; return s }

func (s *Service) target(in Input) (cloudconn.Target, string) {
	method := cloudconn.AuthOIDCFederation
	t := cloudconn.Target{Connection: cloudconn.Connection{
		Provider: cloudconn.ProviderAWS, CreatedBy: "aws-hub",
		Config: cloudconn.Config{Region: in.Region, RoleARN: in.RoleARN},
	}}
	if in.keys() {
		method = cloudconn.AuthStatic
		raw, _ := json.Marshal(map[string]string{"access_key_id": in.AccessKeyID, "secret_access_key": in.SecretAccessKey, "session_token": in.SessionToken})
		t.Credential = secretsource.NewValue(raw, "")
	}
	t.Connection.AuthMethod = method
	return t, method
}

func mode(in Input) string {
	if in.keys() {
		return "keys"
	}
	return "ambient"
}

type coded interface{ ErrorCode() string }

func denied(err error) bool {
	var ce coded
	if !errors.As(err, &ce) {
		return false
	}
	switch ce.ErrorCode() {
	case "AccessDenied", "AccessDeniedException", "UnauthorizedOperation", "UnauthorizedAccess", "AuthFailure":
		return true
	}
	return false
}

func readErr(kind string, err error) error {
	var ce coded
	if errors.As(err, &ce) {
		return fmt.Errorf("awshub: read %s failed (%s)", kind, ce.ErrorCode())
	}
	return fmt.Errorf("awshub: read %s failed", kind)
}

// Inspect proves the credential with STS and probes every kind, recording what it may read.
func (s *Service) Inspect(ctx context.Context, in Input) (Check, error) {
	t, method := s.target(in)
	if err := s.prov.ValidateConfig(t.Connection.Config, method); err != nil {
		return Check{}, fmt.Errorf("%w: %s", ErrBadInput, strings.TrimPrefix(err.Error(), "cloudconn: "))
	}
	chk := Check{Readable: []string{}, Missing: []string{}, Counts: map[string]int{}, CheckedAt: time.Now().UTC()}
	id, class, err := s.prov.Identity(ctx, t)
	if err != nil {
		switch class {
		case cloudconn.ClassAuthFailed, cloudconn.ClassCredentialUnresolved:
			chk.Status = StatusInvalid
			return chk, nil
		case cloudconn.ClassUnreachable:
			return Check{}, ErrUnreachable
		case cloudconn.ClassConfigInvalid:
			return Check{}, fmt.Errorf("%w: %s", ErrBadInput, strings.TrimPrefix(err.Error(), "cloudconn: "))
		}
		return Check{}, err
	}
	chk.Account = id.Account
	cfg, _, err := s.prov.SessionConfig(ctx, t)
	if err != nil {
		return Check{}, err
	}
	e, r := s.readers(cfg)
	for _, k := range Kinds() {
		rows, err := Fetch(ctx, e, r, k, in.Region)
		switch {
		case err == nil:
			chk.Readable = append(chk.Readable, k)
			chk.Counts[k] = len(rows)
		case denied(err):
			chk.Missing = append(chk.Missing, k)
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			return Check{}, ErrUnreachable
		default:
			return Check{}, readErr(k, err)
		}
	}
	chk.Valid = len(chk.Readable) > 0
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

// Connect validates the credential and stores it, refusing a narrower replacement.
func (s *Service) Connect(ctx context.Context, in Input) (Status, error) {
	return s.ConnectWith(ctx, in, false)
}

// ConnectWith is Connect with the choice to let a narrower credential replace the stored one.
func (s *Service) ConnectWith(ctx context.Context, raw Input, allowNarrower bool) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	in, err := raw.Normalize()
	if err != nil {
		return Status{}, err
	}
	chk, err := s.Inspect(ctx, in)
	if err != nil {
		return Status{}, err
	}
	if !chk.Valid {
		return Status{Help: helpData(), Check: &chk}, ErrInvalidCredentials
	}
	cur, curErr := s.Status(ctx)
	if curErr != nil && !allowNarrower {
		return Status{}, curErr
	}
	if curErr == nil && cur.Connected && cur.Check != nil {
		if err := hubs.Guard(cur.Check.Readable, chk.Readable, allowNarrower); err != nil {
			return Status{}, err
		}
	}
	blob, err := json.Marshal(in) //nolint:gosec // the bundle is stored encrypted in the secrets manager
	if err != nil {
		return Status{}, fmt.Errorf("awshub: encode credential: %w", err)
	}
	rotated, err := hubs.Apply(ctx, hubs.Rotation{Secrets: s.secrets, Service: SecretService, Key: SecretKey, Token: string(blob),
		Missing: func(e error) bool { return errors.Is(e, secrets.ErrValueNotFound) },
		Save:    func(ctx context.Context) error { return s.record(ctx, chk) }})
	if err != nil {
		return Status{Rotated: rotated}, err
	}
	st, err := s.Status(ctx)
	st.Rotated = rotated
	return st, err
}

// Recheck re-runs the inspection with the stored credential, under the write lock so it
// never records an old credential's check over a newer one.
func (s *Service) Recheck(ctx context.Context) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	in, err := s.stored(ctx)
	if err != nil {
		return Status{}, err
	}
	chk, err := s.Inspect(ctx, in)
	if err != nil {
		return Status{}, err
	}
	if err := s.record(ctx, chk); err != nil {
		return Status{}, err
	}
	return s.Status(ctx)
}

func (s *Service) stored(ctx context.Context) (Input, error) {
	raw, err := s.secrets.Resolve(ctx, SecretService, SecretKey)
	if errors.Is(err, secrets.ErrValueNotFound) || (err == nil && raw == "") {
		return Input{}, ErrNotConnected
	}
	if err != nil {
		return Input{}, err
	}
	var in Input
	if json.Unmarshal([]byte(raw), &in) != nil {
		return Input{}, errors.New("awshub: stored credential could not be read")
	}
	return in, nil
}

func (s *Service) record(ctx context.Context, chk Check) error {
	raw, err := json.Marshal(chk)
	if err != nil {
		return fmt.Errorf("awshub: encode check: %w", err)
	}
	if err := s.secrets.SetValue(ctx, SecretService, checkKey, string(raw)); err != nil {
		return fmt.Errorf("awshub: save check: %w", err)
	}
	return nil
}

// Status returns the stored connection without calling AWS.
func (s *Service) Status(ctx context.Context) (Status, error) {
	in, err := s.stored(ctx)
	if errors.Is(err, ErrNotConnected) {
		return Status{Help: helpData()}, nil
	} else if err != nil {
		return Status{}, err
	}
	var chk Check
	raw, err := s.secrets.Resolve(ctx, SecretService, checkKey)
	if err != nil && !errors.Is(err, secrets.ErrValueNotFound) {
		return Status{}, err
	}
	if json.Unmarshal([]byte(raw), &chk) != nil {
		chk = Check{Status: StatusInvalid}
	}
	return Status{Connected: true, Region: in.Region, Mode: mode(in), Check: &chk, CheckedAt: chk.CheckedAt, Help: helpData()}, nil
}

// Disconnect deletes the credential and the check. It is a no-op when nothing is connected.
func (s *Service) Disconnect(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.secrets.DeleteAll(ctx, SecretService); err != nil {
		return fmt.Errorf("awshub: delete credential: %w", err)
	}
	return nil
}

// Inventory reads every row of one kind live; the API layer caches the answer.
func (s *Service) Inventory(ctx context.Context, kind string) ([]Item, error) {
	if !ValidKind(kind) {
		return nil, fmt.Errorf("awshub: unknown kind %q", kind)
	}
	in, err := s.stored(ctx)
	if err != nil {
		return nil, err
	}
	t, _ := s.target(in)
	cfg, class, err := s.prov.SessionConfig(ctx, t)
	if err != nil {
		if class == cloudconn.ClassUnreachable {
			return nil, ErrUnreachable
		}
		return nil, ErrInvalidCredentials
	}
	e, r := s.readers(cfg)
	rows, err := Fetch(ctx, e, r, kind, in.Region)
	if err != nil {
		if denied(err) {
			return nil, ErrForbidden
		}
		return nil, readErr(kind, err)
	}
	return rows, nil
}

// ErrForbidden means the credential lacks the permission for the read.
var ErrForbidden = errors.New("aws credential is not allowed to read this")
