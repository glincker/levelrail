package hostconfig

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const secretsService = "host-config" //nolint:gosec // a namespace, not a credential

// Errors callers can match on.
var (
	ErrContained = errors.New("hostconfig: the control plane runs in a container and cannot see the server's files")
	ErrNotFound  = errors.New("hostconfig: not found in the snapshots")
)

// Store is the persistence the service needs.
type Store interface {
	AddHostConfigSnapshot(ctx context.Context, s store.HostConfigSnapshot) error
	ListHostConfigSnapshots(ctx context.Context) ([]store.HostConfigSnapshot, error)
	DeleteHostConfigSnapshot(ctx context.Context, id string) error
}

// Secrets encrypts snapshot contents at rest.
type Secrets interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
	DeleteValue(ctx context.Context, serviceName, envKey string) error
}

// Limits are the live tunables. Interval 0 turns scheduled captures off.
type Limits struct {
	Interval time.Duration
	Retain   int
	MaxFile  int64
}

// Service captures, compares and restores configuration files of this server.
type Service struct {
	Store   Store
	Secrets Secrets
	Limits  func(ctx context.Context) Limits
	Logger  *slog.Logger
	// Root is the server's filesystem root, "/" when empty.
	Root string

	mu   sync.Mutex
	last time.Time
}

func (s *Service) root() string {
	// ref: c697fbc9502b
	if s.Root == "" {
		return "/"
	}
	return s.Root
}

func (s *Service) contained() bool {
	for _, marker := range []string{".dockerenv", "run/.containerenv"} {
		if _, err := os.Stat(filepath.Join(s.root(), marker)); err == nil {
			return true
		}
	}
	return false
}

// Capture stores a snapshot when something differs from the newest one.
func (s *Service) Capture(ctx context.Context) (store.HostConfigSnapshot, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.capture(ctx)
}

func (s *Service) capture(ctx context.Context) (store.HostConfigSnapshot, bool, error) {
	var none store.HostConfigSnapshot
	if s.contained() {
		return none, false, ErrContained
	}
	lim := s.Limits(ctx)
	files, err := Collect(s.root(), lim.MaxFile)
	if err != nil {
		return none, false, err
	}
	raw, err := json.Marshal(files)
	if err != nil {
		return none, false, fmt.Errorf("hostconfig: encode: %w", err)
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	old, err := s.Store.ListHostConfigSnapshots(ctx)
	if err != nil {
		return none, false, err
	}
	s.last = time.Now()
	if len(old) > 0 && old[0].SHA256 == hash {
		return old[0], false, nil
	}
	id := make([]byte, 12)
	if _, err := rand.Read(id); err != nil {
		return none, false, fmt.Errorf("hostconfig: id: %w", err)
	}
	snap := store.HostConfigSnapshot{ID: "hcs_" + hex.EncodeToString(id), SHA256: hash, Files: len(files), CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	if err := s.Secrets.SetValue(ctx, secretsService, snap.ID, string(raw)); err != nil {
		return none, false, fmt.Errorf("hostconfig: store snapshot: %w", err)
	}
	if err := s.Store.AddHostConfigSnapshot(ctx, snap); err != nil {
		return none, false, err
	}
	if lim.Retain > 0 && len(old) >= lim.Retain {
		for _, v := range old[lim.Retain-1:] {
			err := s.Store.DeleteHostConfigSnapshot(ctx, v.ID)
			if err == nil {
				err = s.Secrets.DeleteValue(ctx, secretsService, v.ID)
			}
			if err != nil {
				s.Logger.Warn("host config: prune failed", slog.String("error", err.Error()))
			}
		}
	}
	return snap, true, nil
}

// Snapshots lists captures, newest first.
func (s *Service) Snapshots(ctx context.Context) ([]store.HostConfigSnapshot, error) {
	return s.Store.ListHostConfigSnapshots(ctx)
}

// Files returns the captured files of one snapshot.
func (s *Service) Files(ctx context.Context, id string) ([]File, error) {
	snaps, err := s.Store.ListHostConfigSnapshots(ctx)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(snaps, func(v store.HostConfigSnapshot) bool { return v.ID == id }) {
		return nil, ErrNotFound
	}
	raw, err := s.Secrets.Resolve(ctx, secretsService, id)
	if err != nil {
		return nil, fmt.Errorf("hostconfig: read snapshot: %w", err)
	}
	var files []File
	if err := json.Unmarshal([]byte(raw), &files); err != nil {
		return nil, fmt.Errorf("hostconfig: decode snapshot: %w", err)
	}
	return files, nil
}

// Compare returns the live content and the captured content of one file.
func (s *Service) Compare(ctx context.Context, id, rel string) (live string, captured File, err error) {
	files, err := s.Files(ctx, id)
	if err != nil {
		return "", File{}, err
	}
	i := slices.IndexFunc(files, func(f File) bool { return f.Path == rel })
	if i < 0 || !Listed(rel) {
		return "", File{}, ErrNotFound
	}
	if s.contained() {
		return "", File{}, ErrContained
	}
	cur, _, err := read(s.root(), rel, s.Limits(ctx).MaxFile)
	if err != nil {
		return "", File{}, err
	}
	return cur.Content, files[i], nil
}

// Restore writes one captured file back, after capturing the current state so it can be undone.
func (s *Service) Restore(ctx context.Context, id, rel string) error {
	_, f, err := s.Compare(ctx, id, rel)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, _, err := s.capture(ctx); err != nil {
		return fmt.Errorf("hostconfig: safety capture before restore: %w", err)
	}
	return write(s.root(), f)
}

// Tick captures when the interval has passed.
func (s *Service) Tick(ctx context.Context) error {
	every := s.Limits(ctx).Interval
	s.mu.Lock()
	defer s.mu.Unlock()
	if every <= 0 || (!s.last.IsZero() && time.Since(s.last) < every) {
		return nil
	}
	if _, _, err := s.capture(ctx); err != nil && !errors.Is(err, ErrContained) {
		return err
	}
	return nil
}
