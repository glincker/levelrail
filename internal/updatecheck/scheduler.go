// Package updatecheck periodically checks the configured update channel's
// latest release against the running build, when an operator has opted
// into auto-update checking (update_settings.auto_update_enabled,
// migrations/0258_update_settings.sql). It only checks and records the
// result; it never applies an update itself.
package updatecheck

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/version"
	"github.com/glincker/levelrail/kit/upgrade"
)

// Store is the narrow store surface Scheduler needs. *store.DB satisfies
// this structurally, the same "consumer defines its own narrow
// interface" convention internal/backup.ScheduleStore already
// establishes for its own store dependency.
type Store interface {
	GetUpdateSettings(ctx context.Context) (store.UpdateSettings, error)
}

// Announcer is polled by Tick for the signed announcement feed; it decides
// itself whether a fetch is due and never fetches while its setting is off.
type Announcer interface {
	Poll(ctx context.Context) error
}

// ReleaseNotifier tells channels about a new release, once per version.
type ReleaseNotifier interface {
	Wanted(ctx context.Context) bool
	Notify(ctx context.Context, current, latest, url string) error
}

// Result is the outcome of the most recently completed check.
type Result struct {
	Channel         string
	CurrentVersion  string
	LatestVersion   string
	UpdateAvailable bool
	ReleaseURL      string
	CheckedAt       time.Time
}

// Scheduler checks, on its own tick, whether update_settings has
// auto-update enabled and, if so, fetches the configured channel's
// latest release via Fetchers (kit/upgrade), the identical
// lookup+comparison logic GET /api/v1/updates itself uses
// (internal/api/updates.go's handleGetUpdates). Run's own tick-forever
// shape mirrors backup.Scheduler.Run/alerting.Engine.Run.
type Scheduler struct {
	Store    Store
	Fetchers upgrade.Fetchers
	Logger   *slog.Logger
	// Announcements, when set, is polled on every tick regardless of auto_update_enabled.
	Announcements Announcer
	// Releases, when it wants notices, also turns the check on.
	Releases ReleaseNotifier

	mu     sync.Mutex
	result Result
}

// NewScheduler builds a Scheduler ready to Tick or Run. logger defaults
// to slog.Default() if nil, the same convention backup.NewScheduler
// already establishes.
func NewScheduler(st Store, logger *slog.Logger, repo string) *Scheduler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Scheduler{Store: st, Fetchers: upgrade.DefaultFetchers(repo), Logger: logger}
}

func (s *Scheduler) log() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

// Result returns the outcome of the last completed check, the zero
// Result if none has run yet (or auto-update has never been enabled).
func (s *Scheduler) Result() Result {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.result
}

// Tick reads update_settings and, only when auto_update_enabled is set,
// fetches the configured channel's latest release and records it.
// A disabled setting is not an error: Tick is simply a no-op until an
// operator opts in, the same "absence is a real, valid state" stance
// this codebase takes elsewhere (e.g. IngressSettings.PrimaryDomain).
func (s *Scheduler) Tick(ctx context.Context) error {
	// Before the auto-update gate: security notices must not depend on update checks being on.
	if s.Announcements != nil {
		if err := s.Announcements.Poll(ctx); err != nil {
			s.log().Debug("updatecheck: announcements poll failed", slog.String("error", err.Error()))
		}
	}
	settings, err := s.Store.GetUpdateSettings(ctx)
	if err != nil {
		return fmt.Errorf("updatecheck: get update settings: %w", err)
	}
	if !settings.AutoUpdateEnabled && (s.Releases == nil || !s.Releases.Wanted(ctx)) {
		return nil
	}

	channel := settings.Channel
	if !upgrade.ValidChannel(channel) {
		channel = upgrade.ChannelStable
	}

	release, err := s.Fetchers.LatestForChannel(ctx, channel)
	if err != nil {
		return fmt.Errorf("updatecheck: fetch latest release for channel %q: %w", channel, err)
	}

	result := Result{Channel: channel, CurrentVersion: version.Version, CheckedAt: time.Now()}
	if release != nil {
		result.LatestVersion = release.Tag
		result.ReleaseURL = release.URL
		result.UpdateAvailable = upgrade.UpdateAvailable(version.Version, release)
	}

	s.mu.Lock()
	s.result = result
	s.mu.Unlock()

	if result.UpdateAvailable {
		s.log().Info("updatecheck: update available",
			slog.String("channel", channel), slog.String("current_version", version.Version), slog.String("latest_version", result.LatestVersion))
		if s.Releases != nil {
			if err := s.Releases.Notify(ctx, version.Version, result.LatestVersion, result.ReleaseURL); err != nil {
				s.log().Warn("updatecheck: release notice failed", slog.String("error", err.Error()))
			}
		}
	}
	return nil
}

// Run calls Tick on interval until ctx is done.
func (s *Scheduler) Run(ctx context.Context, interval time.Duration) error {
	return footprint.Every(ctx, "updatecheck", interval, s.log(), s.Tick)
}
