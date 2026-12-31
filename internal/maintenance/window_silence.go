package maintenance

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

// WindowCreatorPrefix marks a silence owned by a scheduled window; the rest of CreatedBy is the window id.
const WindowCreatorPrefix = "window:"

const (
	// orphanGrace keeps a tick from lifting a silence whose window is still being saved.
	orphanGrace = 2 * DefaultInterval
	// noAppsPlaceholder is no valid app name. An empty app list would match every app.
	noAppsPlaceholder = "(no apps)"
)

// KindGroup is a set of alert kinds people think of as one thing.
type KindGroup struct {
	Group string   `json:"group"`
	Kinds []string `json:"kinds"`
}

type windowKinds struct {
	group string
	// perApp kinds carry an app, so a window on one app or project can mute them alone.
	perApp []alerting.Kind
	// shared kinds watch the whole server, so only a window for everything mutes them.
	shared []alerting.Kind
}

// quietKinds is the fixed list a window mutes. A kind missing here always fires.
var quietKinds = []windowKinds{
	{"down", []alerting.Kind{alerting.KindAppUnhealthy}, []alerting.Kind{alerting.KindDatabaseDown}},
	{"domain", []alerting.Kind{alerting.KindDomainHealth, alerting.KindDomainNotResolving, alerting.KindDomainTrafficDrop}, nil},
	{"certificate", nil, []alerting.Kind{alerting.KindCertExpiry, alerting.KindCertExpiring, alerting.KindCertRenewalStalled}},
	// Threshold rules are narrowed to request-path metrics by the matcher.
	{"request", []alerting.Kind{alerting.KindThreshold}, nil},
	{"crash_loop", []alerting.Kind{alerting.KindCrashloop}, []alerting.Kind{alerting.KindDatabaseCrashLoop}},
	{"monitor", nil, []alerting.Kind{alerting.KindMonitorDown}},
}

// firingKinds are the alerts people ask about that a window never mutes.
var firingKinds = []windowKinds{
	{"backup", []alerting.Kind{alerting.KindBackupFailed, alerting.KindBackupMissing, alerting.KindBackupUnprotected, alerting.KindBackupCopyBehind,
		alerting.KindBackupSizeAnomaly, alerting.KindControlPlaneBackupStale, alerting.KindDatabaseBackupFailing, alerting.KindDatabaseBackupMissing,
		alerting.KindDatabaseBackupStale, alerting.KindRestoreDrillFailed, alerting.KindBackupDuration}, nil},
	{"disk", []alerting.Kind{alerting.KindNodeDiskSpace, alerting.KindNodeHostGuardrail, alerting.KindVolumeUsage, alerting.KindDatabaseDisk,
		alerting.KindDatabaseDiskGrowth}, nil},
	{"resource", []alerting.Kind{alerting.KindNodeCPU, alerting.KindNodeMemory, alerting.KindNodeResourceUsage, alerting.KindCPUPressure, alerting.KindOOMKilled}, nil},
	{"server", []alerting.Kind{alerting.KindNodeOffline, alerting.KindMeshLinkDown, alerting.KindReconcilerLagging}, nil},
	{"audit", []alerting.Kind{alerting.KindAuditChainBroken}, nil},
	{"secret", []alerting.Kind{alerting.KindSecretRefFailing, alerting.KindSecretExpiring, alerting.KindDNSCredentialFailing}, nil},
	{"advisory", []alerting.Kind{alerting.KindAdvisoryMatch, alerting.KindVulnNewCritical}, nil},
	{"job", []alerting.Kind{alerting.KindJobFailing, alerting.KindScheduledTaskFailure, alerting.KindScheduledTaskMissed}, nil},
}

func appendGroup(out []KindGroup, group string, kinds []alerting.Kind) []KindGroup {
	// ref: 3a09ba5949f3
	if len(kinds) == 0 {
		return out
	}
	names := make([]string, len(kinds))
	for i, k := range kinds {
		names[i] = string(k)
	}
	return append(out, KindGroup{Group: group, Kinds: names})
}

// WindowQuiet lists the kinds a window of scope mutes, those only a window for everything would
// mute, and the well known ones that always fire.
func WindowQuiet(scope string) (quiet, onlyForAll, firing []KindGroup) {
	quiet, onlyForAll, firing = []KindGroup{}, []KindGroup{}, []KindGroup{}
	for _, g := range quietKinds {
		if scope == store.MaintenanceScopeAll {
			quiet = appendGroup(quiet, g.group, slices.Concat(g.perApp, g.shared))
			continue
		}
		quiet = appendGroup(quiet, g.group, g.perApp)
		onlyForAll = appendGroup(onlyForAll, g.group, g.shared)
	}
	for _, g := range firingKinds {
		firing = appendGroup(firing, g.group, g.perApp)
	}
	return quiet, onlyForAll, firing
}

// WindowApps names the services a window covers, sorted. An app that is a stack covers its members.
func WindowApps(scope, target string, svcs []store.DesiredService) []string {
	out := []string{}
	for i := range svcs {
		s := &svcs[i]
		switch scope {
		case store.MaintenanceScopeAll:
			out = append(out, s.Name)
		case store.MaintenanceScopeApp:
			if s.Name == target || (target != "" && s.AppID == target) {
				out = append(out, s.Name)
			}
		case store.MaintenanceScopeProject:
			if target != "" && s.ProjectID == target {
				out = append(out, s.Name)
			}
		}
	}
	slices.Sort(out)
	return out
}

// WindowMatcher is the matcher a window's silence must carry. It always names kinds, and every
// scope but "all" also names apps, so it never widens to every alert.
func WindowMatcher(scope string, apps []string) alerting.SilenceMatcher {
	quiet, _, _ := WindowQuiet(scope)
	m := alerting.SilenceMatcher{Metrics: alerting.RequestPathMetrics()}
	for _, g := range quiet {
		m.Kinds = append(m.Kinds, g.Kinds...)
	}
	if scope == store.MaintenanceScopeAll {
		return m
	}
	m.Apps = apps
	if len(apps) == 0 {
		m.Apps = []string{noAppsPlaceholder}
	}
	return m
}

// SilenceWindow returns the scheduled window a silence belongs to.
func SilenceWindow(createdBy string) (string, bool) {
	return strings.CutPrefix(createdBy, WindowCreatorPrefix)
}

// WindowStore is what the silencer reads about windows. *store.DB satisfies it.
type WindowStore interface {
	ListMaintenanceWindows(ctx context.Context, since time.Time) ([]store.MaintenanceWindow, error)
	ListDesiredServices(ctx context.Context) ([]store.DesiredService, error)
}

// WindowSilencer keeps the alert silence of each scheduled window that asked for one. The silence row
// is the only record of that wish, so it is saved before the window and replaced before it is lifted.
type WindowSilencer struct {
	Silences SilenceStore
	Windows  WindowStore
	Now      func() time.Time
}

func (s *WindowSilencer) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Open creates the silence for w.
func (s *WindowSilencer) Open(ctx context.Context, w store.MaintenanceWindow, now time.Time) error {
	m, err := s.matcher(ctx, w)
	if err != nil {
		return err
	}
	_, err = s.create(ctx, w, m, now)
	return err
}

func (s *WindowSilencer) matcher(ctx context.Context, w store.MaintenanceWindow) (alerting.SilenceMatcher, error) {
	if w.Scope == store.MaintenanceScopeAll {
		return WindowMatcher(w.Scope, nil), nil
	}
	svcs, err := s.Windows.ListDesiredServices(ctx)
	if err != nil {
		return alerting.SilenceMatcher{}, fmt.Errorf("maintenance: list apps for window %s: %w", w.ID, err)
	}
	return WindowMatcher(w.Scope, WindowApps(w.Scope, w.Target, svcs)), nil
}

func (s *WindowSilencer) create(ctx context.Context, w store.MaintenanceWindow, m alerting.SilenceMatcher, now time.Time) (string, error) {
	id, err := alerting.NewSilenceID()
	if err != nil {
		return "", fmt.Errorf("maintenance: %w", err)
	}
	sil := alerting.Silence{ID: id, Matchers: m, StartsAt: w.StartsAt, EndsAt: w.EndsAt,
		CreatedBy: WindowCreatorPrefix + w.ID, Reason: "Planned maintenance: " + w.Title, CreatedAt: now}
	if err := s.Silences.CreateSilence(ctx, sil); err != nil {
		return "", fmt.Errorf("maintenance: silence alerts for window %s: %w", w.ID, err)
	}
	return id, nil
}

// Apply makes the silence of a live window match it. A window that never asked for one stays loud.
func (s *WindowSilencer) Apply(ctx context.Context, w store.MaintenanceWindow, now time.Time) error {
	owned, err := s.owned(ctx, now)
	if err != nil {
		return err
	}
	return s.align(ctx, w, owned[w.ID], now)
}

// Lift ends every silence of a window that is over or gone.
func (s *WindowSilencer) Lift(ctx context.Context, windowID string, now time.Time) error {
	owned, err := s.owned(ctx, now)
	if err != nil {
		return err
	}
	return s.liftAll(ctx, owned[windowID], "", now)
}

// Silenced reports the windows whose alerts are, or will be, muted.
func (s *WindowSilencer) Silenced(ctx context.Context, now time.Time) (map[string]bool, error) {
	owned, err := s.owned(ctx, now)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(owned))
	for id, list := range owned {
		out[id] = wantsSilence(list)
	}
	return out, nil
}

// Tick heals a crash between the window and silence writes, follows apps that join or leave a
// project, and lifts silences whose window ended or was removed.
func (s *WindowSilencer) Tick(ctx context.Context) error {
	now := s.now()
	owned, err := s.owned(ctx, now)
	if err != nil || len(owned) == 0 {
		return err
	}
	windows, err := s.Windows.ListMaintenanceWindows(ctx, now)
	if err != nil {
		return fmt.Errorf("maintenance: list windows for silences: %w", err)
	}
	live := map[string]bool{}
	var errs []error
	for _, w := range windows {
		if len(owned[w.ID]) == 0 || StateAt(w, now) == StateEnded {
			continue
		}
		live[w.ID] = true
		errs = append(errs, s.align(ctx, w, owned[w.ID], now))
	}
	for id, list := range owned {
		if live[id] {
			continue
		}
		stale := slices.DeleteFunc(slices.Clone(list), func(sil alerting.Silence) bool {
			return now.Sub(sil.CreatedAt) < orphanGrace
		})
		errs = append(errs, s.liftAll(ctx, stale, "", now))
	}
	return errors.Join(errs...)
}

func (s *WindowSilencer) align(ctx context.Context, w store.MaintenanceWindow, owned []alerting.Silence, now time.Time) error {
	if !wantsSilence(owned) {
		return s.liftAll(ctx, owned, "", now)
	}
	want, err := s.matcher(ctx, w)
	if err != nil {
		return err
	}
	keep := ""
	for _, sil := range owned {
		if sil.Status(now) != alerting.SilenceExpired && sil.StartsAt.Equal(w.StartsAt) && sil.EndsAt.Equal(w.EndsAt) &&
			reflect.DeepEqual(sil.Matchers, want) {
			keep = sil.ID
			break
		}
	}
	if keep == "" {
		if keep, err = s.create(ctx, w, want, now); err != nil {
			return err
		}
	}
	return s.liftAll(ctx, owned, keep, now)
}

func (s *WindowSilencer) liftAll(ctx context.Context, list []alerting.Silence, keep string, now time.Time) error {
	var errs []error
	for _, sil := range list {
		if sil.ID == keep || sil.Status(now) == alerting.SilenceExpired {
			continue
		}
		if _, err := s.Silences.ExpireSilence(ctx, sil.ID, now); err != nil {
			errs = append(errs, fmt.Errorf("maintenance: lift silence %s: %w", sil.ID, err))
		}
	}
	return errors.Join(errs...)
}

// wantsSilence is true unless the newest silence of the window was lifted by hand. One that only ran
// out still counts, so a window extended at the last second stays quiet.
func wantsSilence(list []alerting.Silence) bool {
	var newest *alerting.Silence
	for i := range list {
		sil := &list[i]
		if newest == nil || sil.CreatedAt.After(newest.CreatedAt) || (sil.CreatedAt.Equal(newest.CreatedAt) && sil.ExpiredAt == nil) {
			newest = sil
		}
	}
	return newest != nil && newest.ExpiredAt == nil
}

func (s *WindowSilencer) owned(ctx context.Context, now time.Time) (map[string][]alerting.Silence, error) {
	all, err := s.Silences.ListSilences(ctx, now, true, silenceListLimit)
	if err != nil {
		return nil, fmt.Errorf("maintenance: list window silences: %w", err)
	}
	out := map[string][]alerting.Silence{}
	for _, sil := range all {
		if id, ok := SilenceWindow(sil.CreatedBy); ok {
			out[id] = append(out[id], sil)
		}
	}
	return out, nil
}
