package sandbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

// SecretService is the secrets-manager namespace that holds the account keys.
const SecretService = "instabox-hub" //nolint:gosec // a secrets-manager namespace name, not a credential

const (
	minTTLSeconds      = 60
	maxTTLSeconds      = 86400
	defaultExecSeconds = 60
	maxExecSeconds     = 600
	maxCommandBytes    = 32 << 10
	maxKeyBytes        = 512
	maxNameRunes       = 64
	cleanupBudget      = 30 * time.Second
	defaultLogLines    = 200
	maxLogLines        = 5000
	freeTier           = "free"
	// jobOnlyTemplate is for GitHub jobs and is never offered.
	jobOnlyTemplate = "ci"
)

var (
	boxIDPattern   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	boxNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	// snapshotNamePattern is the provider's rule.
	snapshotNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

// freeTemplates are what InstaBox documents for the free plan.
var freeTemplates = map[string]bool{"agent-browser": true, "android": true, "omarchy": true, "t3os": true, "hermes": true}

var (
	// ErrAccountNotFound means no connected account has that id.
	ErrAccountNotFound = errors.New("sandbox: no such sandbox account")
	// ErrAccountExists means another account already has that name.
	ErrAccountExists = errors.New("sandbox: a sandbox account with this name already exists")
)

// Account is one connected provider account. Its key lives in the secrets manager.
type Account struct {
	ID        string
	Provider  string
	Name      string
	Login     string
	CreatedAt time.Time
}

// Store holds the account rows. It is declared here so this package stays free of the database.
type Store interface {
	CreateSandboxAccount(ctx context.Context, a Account) error
	ListSandboxAccounts(ctx context.Context) ([]Account, error)
	GetSandboxAccount(ctx context.Context, id string) (*Account, error)
	DeleteSandboxAccount(ctx context.Context, id string) error
}

// Secrets keeps the API keys encrypted.
type Secrets interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
	DeleteValue(ctx context.Context, serviceName, envKey string) error
}

// Service manages the accounts and applies the ownership, lifetime and spend rules.
type Service struct {
	store   Store
	secrets Secrets
	open    func(key string) Provider

	mu sync.Mutex
	// creating holds one slot per account, so counting its boxes and creating one is a single step.
	creating map[string]chan struct{}
	calls    map[string][]time.Time
	execs    map[string]int
}

// NewService builds a Service; baseURL overrides the provider API in tests.
func NewService(s Store, sec Secrets, baseURL string) *Service {
	// ref: 27c8f644a4d4
	return &Service{store: s, secrets: sec, open: func(key string) Provider { return NewInstaBox(baseURL, key) },
		creating: map[string]chan struct{}{}, calls: map[string][]time.Time{}, execs: map[string]int{}}
}

// Allow counts one request against an account's per minute limit; "" is for calls with no account yet.
func (s *Service) Allow(account string, perMinute int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cut := time.Now().Add(-time.Minute)
	for k, calls := range s.calls {
		for len(calls) > 0 && calls[0].Before(cut) {
			calls = calls[1:]
		}
		if len(calls) == 0 {
			delete(s.calls, k)
			continue
		}
		s.calls[k] = calls
	}
	if len(s.calls[account]) >= perMinute {
		return ErrRateLimited
	}
	s.calls[account] = append(s.calls[account], time.Now())
	return nil
}

// lockCreate waits for the account's create slot, or until the caller gives up.
func (s *Service) lockCreate(ctx context.Context, account string) (func(), error) {
	s.mu.Lock()
	slot, ok := s.creating[account]
	if !ok {
		slot = make(chan struct{}, 1)
		s.creating[account] = slot
	}
	s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case slot <- struct{}{}:
		return func() { <-slot }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *Service) startExec(account string, maxRunning int) (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.execs[account] >= maxRunning {
		return nil, fmt.Errorf("%w: %d commands already run on this account, wait for one to finish", ErrRateLimited, maxRunning)
	}
	s.execs[account]++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.execs[account]--; s.execs[account] <= 0 {
			delete(s.execs, account)
		}
	}, nil
}

// Accounts lists the connected accounts.
func (s *Service) Accounts(ctx context.Context) ([]Account, error) {
	return s.store.ListSandboxAccounts(ctx)
}

// AddAccount verifies the key with the provider, then stores it encrypted.
func (s *Service) AddAccount(ctx context.Context, name, provider, key string) (Account, error) {
	name, key = strings.TrimSpace(name), strings.TrimSpace(key)
	switch {
	case provider != ProviderInstaBox:
		return Account{}, fmt.Errorf("%w: provider must be %q", ErrInvalid, ProviderInstaBox)
	case name == "" || len([]rune(name)) > maxNameRunes:
		return Account{}, fmt.Errorf("%w: name is required, at most %d characters", ErrInvalid, maxNameRunes)
	case key == "" || len(key) > maxKeyBytes || strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r > '~' }):
		return Account{}, fmt.Errorf("%w: api_key is empty or not a key", ErrInvalid)
	}
	login, err := s.open(key).Verify(ctx)
	if err != nil {
		return Account{}, err
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Account{}, fmt.Errorf("sandbox: account id: %w", err)
	}
	a := Account{ID: "sbx_" + hex.EncodeToString(b[:]), Provider: provider, Name: name, Login: login, CreatedAt: time.Now().UTC().Truncate(time.Second)}
	if err := s.store.CreateSandboxAccount(ctx, a); err != nil {
		return Account{}, err
	}
	if err := s.secrets.SetValue(ctx, SecretService, a.ID, key); err != nil {
		undo, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupBudget)
		defer cancel()
		_ = s.store.DeleteSandboxAccount(undo, a.ID)
		return Account{}, fmt.Errorf("sandbox: store key: %w", err)
	}
	return a, nil
}

// RemoveAccount forgets the account and its key. Its boxes keep their delete time at the provider.
func (s *Service) RemoveAccount(ctx context.Context, id string) error {
	if _, err := s.store.GetSandboxAccount(ctx, id); err != nil {
		return err
	}
	if err := s.secrets.DeleteValue(ctx, SecretService, id); err != nil {
		return fmt.Errorf("sandbox: delete key: %w", err)
	}
	return s.store.DeleteSandboxAccount(ctx, id)
}

func (s *Service) provider(ctx context.Context, account string) (Provider, error) {
	if _, err := s.store.GetSandboxAccount(ctx, account); err != nil {
		return nil, err
	}
	key, err := s.secrets.Resolve(ctx, SecretService, account)
	if err != nil {
		return nil, fmt.Errorf("sandbox: read key: %w", err)
	}
	return s.open(key), nil
}

// Plan reads the account's plan and usage.
func (s *Service) Plan(ctx context.Context, account string) (Plan, error) {
	p, err := s.provider(ctx, account)
	if err != nil {
		return Plan{}, err
	}
	return p.Plan(ctx)
}

// Templates lists the templates, each marked whether this account's plan can use it.
func (s *Service) Templates(ctx context.Context, account string) ([]Template, error) {
	p, err := s.provider(ctx, account)
	if err != nil {
		return nil, err
	}
	return templatesFor(ctx, p)
}

func templatesFor(ctx context.Context, p Provider) ([]Template, error) {
	all, err := p.Templates(ctx)
	if err != nil {
		return nil, err
	}
	tier, err := p.Tier(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Template, 0, len(all))
	for _, t := range all {
		if t.ID == jobOnlyTemplate || t.Hidden {
			continue
		}
		switch {
		case !t.Creatable:
			t.Reason = "not_creatable"
		case t.Restricted:
			t.Reason = "restricted"
		case tier == freeTier && !freeTemplates[t.ID]:
			t.Reason = "plan"
		default:
			t.Available = true
		}
		out = append(out, t)
	}
	return out, nil
}

func checkTemplate(ctx context.Context, p Provider, ref string) error {
	list, err := templatesFor(ctx, p)
	if err != nil {
		return err
	}
	known := false
	for _, t := range list {
		if ref == t.ID || ref == t.Ref() {
			if t.Available {
				return nil
			}
			known = true
		}
	}
	if known {
		return &ProviderError{Code: "template_not_allowed", Err: ErrTemplateNotAllowed}
	}
	return fmt.Errorf("%w: unknown template, pick one from the template list", ErrInvalid)
}

// Pause suspends a running box.
func (s *Service) Pause(ctx context.Context, account, box, confirm string) (Box, error) {
	p, err := s.owned(ctx, account, box, confirm)
	if err != nil {
		return Box{}, err
	}
	return p.Pause(ctx, box)
}

// Resume wakes a paused box.
func (s *Service) Resume(ctx context.Context, account, box, confirm string) (Box, error) {
	p, err := s.owned(ctx, account, box, confirm)
	if err != nil {
		return Box{}, err
	}
	return p.Resume(ctx, box)
}

// Logs reads a box's console tail; a zero tail means the default.
func (s *Service) Logs(ctx context.Context, account, box string, tail int, confirm string) (Logs, error) {
	if tail == 0 {
		tail = defaultLogLines
	}
	if tail < 1 || tail > maxLogLines {
		return Logs{}, fmt.Errorf("%w: tail must be from 1 to %d", ErrInvalid, maxLogLines)
	}
	p, err := s.owned(ctx, account, box, confirm)
	if err != nil {
		return Logs{}, err
	}
	return p.Logs(ctx, box, tail)
}

// Boxes lists the account's boxes.
func (s *Service) Boxes(ctx context.Context, account string) ([]Box, error) {
	p, err := s.provider(ctx, account)
	if err != nil {
		return nil, err
	}
	return p.List(ctx)
}

// CreateBox creates a box unless the account already holds maxBoxes of ours. A zero TTL means defaultTTL.
func (s *Service) CreateBox(ctx context.Context, account, name, template string, ttl, defaultTTL, maxBoxes int) (Box, error) {
	return s.create(ctx, account, CreateSpec{Name: name, TemplateID: template, TTLSeconds: ttl}, defaultTTL, maxBoxes)
}

// CreateBoxFromSnapshot is CreateBox starting from a snapshot. The snapshot's source box must still
// be one of ours, or confirm repeats the snapshot id.
func (s *Service) CreateBoxFromSnapshot(ctx context.Context, account, name, snapshot string, ttl, defaultTTL, maxBoxes int, confirm string) (Box, error) {
	if !boxIDPattern.MatchString(snapshot) {
		return Box{}, fmt.Errorf("%w: malformed snapshot id", ErrInvalid)
	}
	if confirm != snapshot {
		if err := s.ownedSnapshot(ctx, account, snapshot); err != nil {
			return Box{}, err
		}
	}
	return s.create(ctx, account, CreateSpec{Name: name, SnapshotID: snapshot, TTLSeconds: ttl}, defaultTTL, maxBoxes)
}

func (s *Service) create(ctx context.Context, account string, spec CreateSpec, defaultTTL, maxBoxes int) (Box, error) {
	var err error
	if spec.Name, spec.TTLSeconds, err = newBoxInput(spec.Name, spec.TTLSeconds, defaultTTL); err != nil {
		return Box{}, err
	}
	p, err := s.provider(ctx, account)
	if err != nil {
		return Box{}, err
	}
	if spec.TemplateID != "" {
		if err := checkTemplate(ctx, p, spec.TemplateID); err != nil {
			return Box{}, err
		}
	}
	unlock, err := s.reserveBox(ctx, p, account, maxBoxes)
	if err != nil {
		return Box{}, err
	}
	defer unlock()
	return p.Create(ctx, spec)
}

// Fork copies a box into a new one of ours, under the same limit and lifetime rules as a create.
func (s *Service) Fork(ctx context.Context, account, box, name string, ttl, defaultTTL, maxBoxes int, confirm string) (Box, error) {
	name, ttl, err := newBoxInput(name, ttl, defaultTTL)
	if err != nil {
		return Box{}, err
	}
	p, err := s.owned(ctx, account, box, confirm)
	if err != nil {
		return Box{}, err
	}
	unlock, err := s.reserveBox(ctx, p, account, maxBoxes)
	if err != nil {
		return Box{}, err
	}
	defer unlock()
	return p.Fork(ctx, box, ForkSpec{Name: name, TTLSeconds: ttl})
}

func newBoxInput(name string, ttl, defaultTTL int) (string, int, error) {
	if ttl == 0 {
		ttl = defaultTTL
	}
	if ttl < minTTLSeconds || ttl > maxTTLSeconds {
		return "", 0, fmt.Errorf("%w: ttl_seconds must be from %d to %d", ErrInvalid, minTTLSeconds, maxTTLSeconds)
	}
	name = strings.ToLower(strings.TrimSpace(name))
	if name != "" && !boxNamePattern.MatchString(name) {
		return "", 0, fmt.Errorf("%w: name must be 1 to 63 letters, digits or '-', starting with a letter or digit", ErrInvalid)
	}
	return name, ttl, nil
}

// reserveBox takes the account's create slot and checks our box limit; call unlock after the create.
func (s *Service) reserveBox(ctx context.Context, p Provider, account string, maxBoxes int) (func(), error) {
	unlock, err := s.lockCreate(ctx, account)
	if err != nil {
		return nil, err
	}
	boxes, err := p.List(ctx)
	if err != nil {
		unlock()
		return nil, err
	}
	ours := 0
	for _, b := range boxes {
		if b.Managed && b.Alive() {
			ours++
		}
	}
	if ours >= maxBoxes {
		unlock()
		return nil, fmt.Errorf("%w: %d of %d boxes exist, delete one or raise the limit in settings", ErrLimit, ours, maxBoxes)
	}
	return unlock, nil
}

// SaveSnapshot saves a box; one not created here needs confirm.
func (s *Service) SaveSnapshot(ctx context.Context, account, box, name, confirm string) (Snapshot, error) {
	name = strings.TrimSpace(name)
	if !snapshotNamePattern.MatchString(name) || strings.HasPrefix(name, "sn_") || strings.HasPrefix(name, "im_") {
		return Snapshot{}, fmt.Errorf("%w: name must be 1 to 128 letters, digits, '.', '_' or '-', starting with a letter or digit, not with sn_ or im_", ErrInvalid)
	}
	p, err := s.owned(ctx, account, box, confirm)
	if err != nil {
		return Snapshot{}, err
	}
	return p.SaveSnapshot(ctx, box, name)
}

// Snapshots lists the account's snapshots.
func (s *Service) Snapshots(ctx context.Context, account string) ([]Snapshot, error) {
	p, err := s.provider(ctx, account)
	if err != nil {
		return nil, err
	}
	return p.Snapshots(ctx)
}

// DeleteSnapshot needs confirm to repeat the id: a snapshot does not say whether it was made here.
func (s *Service) DeleteSnapshot(ctx context.Context, account, snapshot, confirm string) error {
	if !boxIDPattern.MatchString(snapshot) {
		return fmt.Errorf("%w: malformed snapshot id", ErrInvalid)
	}
	if confirm != snapshot {
		return ErrConfirmSnapshot
	}
	p, err := s.provider(ctx, account)
	if err != nil {
		return err
	}
	return p.DeleteSnapshot(ctx, snapshot)
}

// notSentError marks a failed pre-check: the change itself never reached the provider.
type notSentError struct{ err error }

func (e notSentError) Error() string { return e.err.Error() }

func (e notSentError) Unwrap() error { return e.err }

// Unconfirmed reports whether a change was sent and got no usable answer, so it may have happened.
func Unconfirmed(err error) bool {
	var notSent notSentError
	return errors.Is(err, ErrUnreachable) && !errors.As(err, &notSent)
}

// owned returns the provider once the box is one of ours, or confirm repeats its id.
func (s *Service) owned(ctx context.Context, account, box, confirm string) (Provider, error) {
	if !boxIDPattern.MatchString(box) {
		return nil, fmt.Errorf("%w: malformed box id", ErrInvalid)
	}
	p, err := s.provider(ctx, account)
	if err != nil {
		return nil, err
	}
	b, err := p.Get(ctx, box)
	if err != nil {
		return nil, notSentError{err}
	}
	if !b.Managed && confirm != box {
		return nil, ErrNotOurs
	}
	return p, nil
}

// ownedSnapshot fails unless the snapshot names a source box that is one of ours.
func (s *Service) ownedSnapshot(ctx context.Context, account, snapshot string) error {
	p, err := s.provider(ctx, account)
	if err != nil {
		return err
	}
	list, err := p.Snapshots(ctx)
	if err != nil {
		return err
	}
	for _, snap := range list {
		if snap.ID != snapshot || !boxIDPattern.MatchString(snap.SourceBoxID) {
			continue
		}
		b, err := p.Get(ctx, snap.SourceBoxID)
		if errors.Is(err, ErrNotFound) {
			break
		}
		if err != nil {
			return err
		}
		if b.Managed {
			return nil
		}
		break
	}
	return ErrSnapshotNotOurs
}

// Exec runs a command in a box, at most maxRunning at once on one account.
func (s *Service) Exec(ctx context.Context, account, box, command string, timeoutSeconds, maxRunning int, confirm string) (ExecResult, error) {
	if timeoutSeconds == 0 {
		timeoutSeconds = defaultExecSeconds
	}
	if strings.TrimSpace(command) == "" || len(command) > maxCommandBytes || timeoutSeconds < 1 || timeoutSeconds > maxExecSeconds {
		return ExecResult{}, fmt.Errorf("%w: command is required and timeout_seconds must be from 1 to %d", ErrInvalid, maxExecSeconds)
	}
	p, err := s.owned(ctx, account, box, confirm)
	if err != nil {
		return ExecResult{}, err
	}
	done, err := s.startExec(account, maxRunning)
	if err != nil {
		return ExecResult{}, err
	}
	defer done()
	return p.Exec(ctx, box, command, timeoutSeconds)
}

// Expose publishes a port; access is private unless public is asked for.
func (s *Service) Expose(ctx context.Context, account, box string, port int, access, confirm string) (Port, error) {
	if access == "" {
		access = "private"
	}
	if port < 1024 || port > 65535 || (access != "private" && access != "public") {
		return Port{}, fmt.Errorf("%w: port must be from 1024 to 65535 and access private or public", ErrInvalid)
	}
	p, err := s.owned(ctx, account, box, confirm)
	if err != nil {
		return Port{}, err
	}
	got, err := p.ExposePort(ctx, box, port, access)
	if errors.Is(err, ErrUnreachable) {
		closed := closePort(ctx, p, box, port) == nil
		state := "the port was closed again"
		if !closed {
			state = "closing failed, the port may still be open, unpublish it at InstaBox or delete the box"
		}
		return Port{Unconfirmed: true, Unpublished: closed}, fmt.Errorf("publish not confirmed, %s: %w", state, err)
	}
	if err != nil || access != "private" || got.Access == "private" {
		return got, err
	}
	refused := Port{Access: got.Access}
	if err := closePort(ctx, p, box, port); err != nil {
		return refused, fmt.Errorf("%w: it answered %q and unpublishing failed, the port may still be public, unpublish it at InstaBox or delete the box", ErrNotPrivate, got.Access)
	}
	refused.Unpublished = true
	return refused, fmt.Errorf("%w: it answered %q, so the port was unpublished again", ErrNotPrivate, got.Access)
}

// closePort takes a port down even when the caller has left.
func closePort(ctx context.Context, p Provider, box string, port int) error {
	undo, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupBudget)
	defer cancel()
	return p.ClosePort(undo, box, port)
}

// ClosePort stops publishing a port of a box.
func (s *Service) ClosePort(ctx context.Context, account, box string, port int, confirm string) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("%w: port must be from 1 to 65535", ErrInvalid)
	}
	p, err := s.owned(ctx, account, box, confirm)
	if err != nil {
		return err
	}
	return p.ClosePort(ctx, box, port)
}

// DeleteBox deletes a box.
func (s *Service) DeleteBox(ctx context.Context, account, box, confirm string) error {
	p, err := s.owned(ctx, account, box, confirm)
	if err != nil {
		return err
	}
	return p.Delete(ctx, box)
}
