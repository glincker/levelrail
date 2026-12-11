package ups

import (
	"context"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Phase is what the monitor currently sees or does.
type Phase string

// Phases.
const (
	PhaseDisabled  Phase = "disabled"
	PhaseUnknown   Phase = "unknown"
	PhaseOnline    Phase = "online"
	PhaseOnBattery Phase = "on_battery"
	PhaseStopping  Phase = "stopping"
	PhaseStopped   Phase = "stopped"
	PhaseRestoring Phase = "restoring"
)

// readTimeout bounds one whole NUT exchange.
const readTimeout = 5 * time.Second

// Settings is the part of the runtime settings the monitor reads on every pass.
type Settings interface {
	Bool(ctx context.Context, key string) bool
	Int(ctx context.Context, key string) int
	Duration(ctx context.Context, key string) time.Duration
	String(ctx context.Context, key string) string
	List(ctx context.Context, key string) []string
}

// Status is the last pass, for the API and the alert rule. Reading is nil unless fresh.
type Status struct {
	Phase    Phase
	Reading  *Reading
	Error    string
	ReadAt   time.Time
	Stopped  []string
	LowCount int
}

// Monitor reads the UPS and drives the ordered stop, one step per pass.
type Monitor struct {
	Settings Settings
	// Password returns the stored NUT password, empty when none is set.
	Password func(context.Context) (string, error)
	Stopper  *Stopper
	Logger   *slog.Logger
	Now      func() time.Time

	mu          sync.Mutex
	status      Status
	lowCount    int
	latched     bool
	onlineSince time.Time
}

// Status returns the last pass.
func (m *Monitor) Status() Status {
	// ref: 5f05396cc2f1
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

func (m *Monitor) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// RestoreNow starts everything still held, without waiting for power.
func (m *Monitor) RestoreNow(ctx context.Context) error {
	m.mu.Lock()
	m.latched, m.lowCount = false, 0
	m.mu.Unlock()
	return m.Stopper.RestoreNow(ctx)
}

// Run passes at the configured interval until ctx ends.
func (m *Monitor) Run(ctx context.Context) {
	for {
		m.Tick(ctx)
		wait := m.Settings.Duration(ctx, runtimesettings.KeyUPSPollInterval)
		select {
		case <-ctx.Done():
			return
		case <-time.After(max(wait, time.Second)):
		}
	}
}

func (m *Monitor) read(ctx context.Context) (Reading, error) {
	t := Target{
		Address: net.JoinHostPort(m.Settings.String(ctx, runtimesettings.KeyUPSHost),
			strconv.Itoa(m.Settings.Int(ctx, runtimesettings.KeyUPSPort))),
		UPS:      m.Settings.String(ctx, runtimesettings.KeyUPSName),
		Username: m.Settings.String(ctx, runtimesettings.KeyUPSUsername),
		Timeout:  readTimeout,
	}
	if t.Username != "" && m.Password != nil {
		p, err := m.Password(ctx)
		if err != nil {
			return Reading{}, err
		}
		t.Password = p
	}
	return Read(ctx, t)
}

// Tick reads once and acts. Anything but a fresh reading changes nothing running.
func (m *Monitor) Tick(ctx context.Context) {
	now := m.now()
	if !m.Settings.Bool(ctx, runtimesettings.KeyUPSEnabled) || m.Settings.String(ctx, runtimesettings.KeyUPSHost) == "" {
		m.reset(Status{Phase: PhaseDisabled, ReadAt: now})
		return
	}
	reading, err := m.read(ctx)
	if err != nil {
		if m.Status().Phase != PhaseUnknown {
			m.log().Warn("ups: state unknown, nothing will be stopped or started", slog.String("error", err.Error()))
		}
		m.reset(Status{Phase: PhaseUnknown, Error: err.Error(), ReadAt: now})
		return
	}
	st := Status{Reading: &reading, ReadAt: now, Phase: PhaseOnline}
	if reading.OnBattery {
		st.Phase = m.onBattery(ctx, reading)
	} else {
		st.Phase = m.onLine(ctx, now)
	}
	if rows, err := m.Stopper.Stopped(ctx); err != nil {
		m.log().Warn("ups: list stopped", slog.String("error", err.Error()))
	} else {
		st.Stopped = rows
	}
	m.mu.Lock()
	st.LowCount = m.lowCount
	m.status = st
	m.mu.Unlock()
}

// reset forgets everything that has to be confirmed by consecutive readings.
func (m *Monitor) reset(st Status) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lowCount, m.latched, m.onlineSince = 0, false, time.Time{}
	st.Stopped = m.status.Stopped
	m.status = st
}

func (m *Monitor) low(ctx context.Context, r Reading) bool {
	if r.Low {
		return true
	}
	pct := m.Settings.Int(ctx, runtimesettings.KeyUPSShutdownCharge)
	if pct > 0 && r.ChargePercent != nil && *r.ChargePercent <= pct {
		return true
	}
	left := m.Settings.Duration(ctx, runtimesettings.KeyUPSShutdownRuntime)
	return left > 0 && r.Runtime != nil && *r.Runtime <= left
}

func (m *Monitor) onBattery(ctx context.Context, r Reading) Phase {
	enabled := m.Settings.Bool(ctx, runtimesettings.KeyUPSShutdownEnabled)
	confirm := m.Settings.Int(ctx, runtimesettings.KeyUPSConfirmReadings)
	low := m.low(ctx, r)
	m.mu.Lock()
	m.onlineSince = time.Time{}
	if low {
		m.lowCount++
	} else {
		m.lowCount = 0
	}
	if enabled && m.lowCount >= confirm {
		m.latched = true
	}
	stop := enabled && m.latched
	m.mu.Unlock()
	if !stop {
		return PhaseOnBattery
	}
	done, err := m.Stopper.StopStep(ctx, m.nodes(ctx), m.Settings.Duration(ctx, runtimesettings.KeyUPSStageWait))
	if err != nil {
		m.log().Error("ups: stop step", slog.String("error", err.Error()))
	}
	if done {
		return PhaseStopped
	}
	return PhaseStopping
}

func (m *Monitor) onLine(ctx context.Context, now time.Time) Phase {
	m.mu.Lock()
	m.lowCount, m.latched = 0, false
	if m.onlineSince.IsZero() {
		m.onlineSince = now
	}
	stable := now.Sub(m.onlineSince) >= m.Settings.Duration(ctx, runtimesettings.KeyUPSRestoreDelay)
	m.mu.Unlock()
	if !stable {
		return PhaseOnline
	}
	done, err := m.Stopper.RestoreStep(ctx, m.Settings.Duration(ctx, runtimesettings.KeyUPSStageWait))
	if err != nil {
		m.log().Error("ups: restore step", slog.String("error", err.Error()))
	}
	if !done {
		return PhaseRestoring
	}
	return PhaseOnline
}

// nodes is the set of node IDs on this UPS; "" is the control plane host.
func (m *Monitor) nodes(ctx context.Context) []string {
	return append(slices.Clone(m.Settings.List(ctx, runtimesettings.KeyUPSNodes)), "")
}

func (m *Monitor) log() *slog.Logger {
	if m.Logger != nil {
		return m.Logger
	}
	return slog.Default()
}
