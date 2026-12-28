// Package outage records when the server or its uplink was gone and what was missed meanwhile.
package outage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

// Outage kinds: the host rebooted, the control plane was down, or the uplink was.
const (
	KindReboot  = "reboot"
	KindRestart = "restart"
	KindUplink  = "uplink"
)

const (
	keepOutages = 50
	dialTimeout = 5 * time.Second
)

// Store is the persistence and job listing a report needs.
type Store interface {
	GetOutageState(ctx context.Context) (store.OutageState, bool, error)
	SaveOutageState(ctx context.Context, s store.OutageState) error
	SaveOutage(ctx context.Context, o store.Outage, keep int) error
	ListOutages(ctx context.Context) ([]store.Outage, error)
	ListEnabledScheduledTasks(ctx context.Context) ([]store.ScheduledTask, error)
	ListDesiredDatabases(ctx context.Context) ([]store.DesiredDatabase, error)
	ListBackupHistory(ctx context.Context, databaseName string, limit int, before *time.Time) ([]store.BackupHistory, error)
}

// Config is read on every beat.
type Config struct {
	// Targets are host:port addresses dialed to test the uplink; none turns the uplink watch off.
	Targets []string
	MinGap  time.Duration
}

// Watcher turns heartbeats into outages. It is driven by one goroutine.
type Watcher struct {
	Store Store
	// Dial reports whether one target answers; nil dials TCP.
	Dial     func(ctx context.Context, addr string) bool
	BootTime func() int64

	started bool
}

func dialTCP(ctx context.Context, addr string) bool {
	// ref: 9dc199c7b6ae
	c, err := (&net.Dialer{Timeout: dialTimeout}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// ProcBootTime is the host's boot time from /proc/stat, 0 where unavailable.
func ProcBootTime() int64 {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "btime "); ok {
			n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			return n
		}
	}
	return 0
}

func (w *Watcher) online(ctx context.Context, targets []string) bool {
	dial := w.Dial
	if dial == nil {
		dial = dialTCP
	}
	return slices.ContainsFunc(targets, func(t string) bool { return dial(ctx, t) })
}

func (w *Watcher) record(ctx context.Context, kind, from string, to time.Time, running string) error {
	id := make([]byte, 8)
	if _, err := rand.Read(id); err != nil {
		return err
	}
	return w.Store.SaveOutage(ctx, store.Outage{ID: hex.EncodeToString(id), Kind: kind, StartedAt: from,
		EndedAt: to.UTC().Format(time.RFC3339), RunningBefore: running}, keepOutages)
}

// Beat records a finished gap and the current sign of life. running lists the apps that are up now.
func (w *Watcher) Beat(ctx context.Context, now time.Time, cfg Config, running []string) error {
	state, seen, err := w.Store.GetOutageState(ctx)
	if err != nil {
		return err
	}
	var boot int64
	if w.BootTime != nil {
		boot = w.BootTime()
	}
	up, err := json.Marshal(running)
	if err != nil {
		return err
	}
	first := !w.started
	w.started = true
	// Only the first beat of this process can follow a gap in the process itself.
	if first && seen {
		if last, perr := time.Parse(time.RFC3339, state.HeartbeatAt); perr == nil && now.Sub(last) >= cfg.MinGap {
			kind := KindRestart
			if boot != 0 && state.BootTime != 0 && boot != state.BootTime {
				kind = KindReboot
			}
			if err := w.record(ctx, kind, state.HeartbeatAt, now, state.Running); err != nil {
				return fmt.Errorf("outage: record gap: %w", err)
			}
		}
		state.UplinkDown = ""
	}
	switch {
	case len(cfg.Targets) == 0:
		state.UplinkDown = ""
	case !w.online(ctx, cfg.Targets):
		if state.UplinkDown == "" {
			state.UplinkDown = now.UTC().Format(time.RFC3339)
		}
	case state.UplinkDown != "":
		if from, perr := time.Parse(time.RFC3339, state.UplinkDown); perr == nil && now.Sub(from) >= cfg.MinGap {
			if err := w.record(ctx, KindUplink, state.UplinkDown, now, state.Running); err != nil {
				return fmt.Errorf("outage: record uplink: %w", err)
			}
		}
		state.UplinkDown = ""
	}
	// While the uplink is down the last good app list is kept for the report.
	if state.UplinkDown == "" {
		state.Running = string(up)
	}
	state.HeartbeatAt, state.BootTime = now.UTC().Format(time.RFC3339), boot
	return w.Store.SaveOutageState(ctx, state)
}

// MissedTask is a scheduled task that was due in the outage and has not run since.
type MissedTask struct {
	ID, App, Schedule string
}

// MissedBackup is a database whose backup was due in the outage and has not succeeded since.
type MissedBackup struct {
	Database, Schedule string
}

// Due returns the first fire of schedule in (from, to], false when none or unparseable.
func Due(schedule string, from, to time.Time) (time.Time, bool) {
	s, err := cronexpr.Parse(schedule)
	if err != nil {
		return time.Time{}, false
	}
	fire := cronexpr.NextIn(s, from, time.UTC)
	return fire, !fire.IsZero() && !fire.After(to)
}

// Missed lists what was due between from and to and has not run since.
func (w *Watcher) Missed(ctx context.Context, from, to time.Time) ([]MissedTask, []MissedBackup, error) {
	tasks, err := w.Store.ListEnabledScheduledTasks(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("outage: list tasks: %w", err)
	}
	var missed []MissedTask
	for _, t := range tasks {
		fire, due := Due(t.Schedule, from, to)
		if due && (t.LastRunAt == nil || t.LastRunAt.Before(fire)) {
			missed = append(missed, MissedTask{ID: t.ID, App: t.ServiceName, Schedule: t.Schedule})
		}
	}
	dbs, err := w.Store.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("outage: list databases: %w", err)
	}
	var backups []MissedBackup
	for _, d := range dbs {
		fire, due := Due(d.BackupSchedule, from, to)
		if !due {
			continue
		}
		history, err := w.Store.ListBackupHistory(ctx, d.Name, 5, nil)
		if err != nil {
			return nil, nil, fmt.Errorf("outage: list backups: %w", err)
		}
		covered := slices.ContainsFunc(history, func(h store.BackupHistory) bool {
			at, perr := time.Parse(time.RFC3339, h.StartedAt)
			return perr == nil && h.Status == store.BackupStatusSucceeded && !at.Before(fire)
		})
		if !covered {
			backups = append(backups, MissedBackup{Database: d.Name, Schedule: d.BackupSchedule})
		}
	}
	return missed, backups, nil
}
