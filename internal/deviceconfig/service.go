package deviceconfig

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// CredentialKey is the secret holding a source's password, API secret or key.
const CredentialKey = "credential"

// SecretsService names the encrypted secrets of one source.
func SecretsService(id string) string { return "device-config:" + id }

// ErrBusy means this device is already being exported.
var ErrBusy = errors.New("deviceconfig: an export of this device is already running")

// Store is the persistence the service needs.
type Store interface {
	CreateDeviceConfigSource(ctx context.Context, s store.DeviceConfigSource) error
	ListDeviceConfigSources(ctx context.Context) ([]store.DeviceConfigSource, error)
	GetDeviceConfigSource(ctx context.Context, id string) (store.DeviceConfigSource, error)
	UpdateDeviceConfigSource(ctx context.Context, s store.DeviceConfigSource) error
	SetDeviceConfigRun(ctx context.Context, id, ranAt, lastError, changedAt string, unread bool) error
	AckDeviceConfigChange(ctx context.Context, id string) error
	DeleteDeviceConfigSource(ctx context.Context, id string) error
	AddDeviceConfigVersion(ctx context.Context, v store.DeviceConfigVersion) error
	ListDeviceConfigVersions(ctx context.Context, sourceID string) ([]store.DeviceConfigVersion, error)
	DeleteDeviceConfigVersion(ctx context.Context, id string) error
}

// Secrets encrypts credentials and exported configurations at rest.
type Secrets interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
	DeleteValue(ctx context.Context, serviceName, envKey string) error
	DeleteAll(ctx context.Context, serviceName string) error
}

// Limits are the live tunables.
type Limits struct {
	Timeout  time.Duration
	MaxBytes int64
}

// Service runs exports and keeps their versions.
type Service struct {
	Store   Store
	Secrets Secrets
	Limits  func(ctx context.Context) Limits
	Logger  *slog.Logger
	// Export is Fetch unless a test replaces it.
	Export func(ctx context.Context, s store.DeviceConfigSource, secret string, maxBytes int64) ([]byte, error)

	mu   sync.Mutex
	busy map[string]bool
}

// NewID returns a random identifier for a source or version.
func NewID(prefix string) (string, error) {
	// ref: 20ec2d38de30
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("deviceconfig: id: %w", err)
	}
	return prefix + hex.EncodeToString(raw), nil
}

// Create stores a source and its encrypted credential.
func (s *Service) Create(ctx context.Context, src store.DeviceConfigSource, credential string) error {
	if err := s.Secrets.SetValue(ctx, SecretsService(src.ID), CredentialKey, credential); err != nil {
		return fmt.Errorf("deviceconfig: store credential: %w", err)
	}
	if err := s.Store.CreateDeviceConfigSource(ctx, src); err != nil {
		_ = s.Secrets.DeleteAll(ctx, SecretsService(src.ID))
		return err
	}
	return nil
}

// Update saves changed settings; an empty credential keeps the stored one.
func (s *Service) Update(ctx context.Context, src store.DeviceConfigSource, credential string) error {
	if credential != "" {
		if err := s.Secrets.SetValue(ctx, SecretsService(src.ID), CredentialKey, credential); err != nil {
			return fmt.Errorf("deviceconfig: store credential: %w", err)
		}
	}
	return s.Store.UpdateDeviceConfigSource(ctx, src)
}

// Delete removes a source with its credential and every stored version.
func (s *Service) Delete(ctx context.Context, id string) error {
	if err := s.Store.DeleteDeviceConfigSource(ctx, id); err != nil {
		return err
	}
	return s.Secrets.DeleteAll(ctx, SecretsService(id))
}

// Content returns the decrypted export of one version.
func (s *Service) Content(ctx context.Context, sourceID, versionID string) ([]byte, error) {
	enc, err := s.Secrets.Resolve(ctx, SecretsService(sourceID), versionID)
	if err != nil {
		return nil, fmt.Errorf("deviceconfig: read version: %w", err)
	}
	return base64.StdEncoding.DecodeString(enc)
}

func (s *Service) claim(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy[id] {
		return false
	}
	if s.busy == nil {
		s.busy = map[string]bool{}
	}
	s.busy[id] = true
	return true
}

func (s *Service) release(id string) {
	s.mu.Lock()
	delete(s.busy, id)
	s.mu.Unlock()
}

// Run exports one device now and stores a new version only when it differs from the last.
func (s *Service) Run(ctx context.Context, id string) (changed bool, err error) {
	if !s.claim(id) {
		return false, ErrBusy
	}
	defer s.release(id)
	src, err := s.Store.GetDeviceConfigSource(ctx, id)
	if err != nil {
		return false, err
	}
	changed, first, err := s.export(ctx, src)
	now := time.Now().UTC().Format(time.RFC3339)
	msg, changedAt := "", ""
	if err != nil {
		msg = err.Error()
	}
	if changed {
		changedAt = now
	}
	// The first version is a baseline, not a change worth an alert.
	if rec := s.Store.SetDeviceConfigRun(context.WithoutCancel(ctx), id, now, msg, changedAt, changed && !first); rec != nil {
		return changed, errors.Join(err, rec)
	}
	return changed, err
}

func (s *Service) export(ctx context.Context, src store.DeviceConfigSource) (changed, first bool, err error) {
	secret, err := s.Secrets.Resolve(ctx, SecretsService(src.ID), CredentialKey)
	if err != nil {
		return false, false, errors.New("deviceconfig: the stored credential cannot be read")
	}
	lim := s.Limits(ctx)
	fetch := s.Export
	if fetch == nil {
		fetch = Fetch
	}
	fctx, cancel := context.WithTimeout(ctx, lim.Timeout)
	defer cancel()
	data, err := fetch(fctx, src, secret, lim.MaxBytes)
	if err != nil {
		return false, false, err
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	versions, err := s.Store.ListDeviceConfigVersions(ctx, src.ID)
	if err != nil {
		return false, false, err
	}
	if len(versions) > 0 && versions[0].SHA256 == hash {
		return false, false, nil
	}
	vid, err := NewID("dcv_")
	if err != nil {
		return false, false, err
	}
	if err := s.Secrets.SetValue(ctx, SecretsService(src.ID), vid, base64.StdEncoding.EncodeToString(data)); err != nil {
		return false, false, fmt.Errorf("deviceconfig: store version: %w", err)
	}
	v := store.DeviceConfigVersion{ID: vid, SourceID: src.ID, SHA256: hash, SizeBytes: int64(len(data)), CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	if err := s.Store.AddDeviceConfigVersion(ctx, v); err != nil {
		return false, false, err
	}
	s.prune(ctx, src, append([]store.DeviceConfigVersion{v}, versions...))
	return true, len(versions) == 0, nil
}

func (s *Service) prune(ctx context.Context, src store.DeviceConfigSource, newestFirst []store.DeviceConfigVersion) {
	if src.Retain <= 0 || len(newestFirst) <= src.Retain {
		return
	}
	for _, v := range newestFirst[src.Retain:] {
		err := s.Store.DeleteDeviceConfigVersion(ctx, v.ID)
		if err == nil {
			err = s.Secrets.DeleteValue(ctx, SecretsService(src.ID), v.ID)
		}
		if err != nil {
			s.Logger.Warn("device config: prune failed", slog.String("source", src.ID), slog.String("error", err.Error()))
		}
	}
}

// Tick exports every source whose interval has passed.
func (s *Service) Tick(ctx context.Context) error {
	sources, err := s.Store.ListDeviceConfigSources(ctx)
	if err != nil {
		return err
	}
	for _, src := range sources {
		if src.IntervalHours <= 0 {
			continue
		}
		last, err := time.Parse(time.RFC3339, src.LastRunAt)
		if err == nil && time.Since(last) < time.Duration(src.IntervalHours)*time.Hour {
			continue
		}
		if _, err := s.Run(ctx, src.ID); err != nil && !errors.Is(err, ErrBusy) {
			s.Logger.Warn("device config: export failed", slog.String("source", src.ID), slog.String("error", err.Error()))
		}
	}
	return nil
}
