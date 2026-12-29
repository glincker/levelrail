package api

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"runtime/trace"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

type flightConfig struct {
	enabled     bool
	maxBytes    int
	minInterval time.Duration
}

// flightRecorder keeps a rolling execution trace and the last snapshot taken for a slow
// request. The zero value is off; snapshots stay in memory and never touch disk.
type flightRecorder struct {
	config func() flightConfig
	logger *slog.Logger

	// mu guards the runtime recorder, so Stop never races WriteTo.
	mu       sync.Mutex
	rec      *trace.FlightRecorder
	maxBytes int
	running  atomic.Bool
	saving   atomic.Bool
	// size mirrors maxBytes so sync can spot a changed cap without mu.
	size atomic.Int64

	snapMu sync.Mutex
	snap   []byte
	lastAt time.Time
}

// sync starts or stops the recorder to match the setting, so it is already
// recording when a slow request happens.
func (f *flightRecorder) sync() {
	// ref: 4a51c9e8e7f0
	if f.config == nil {
		return
	}
	cfg := f.config()
	if cfg.enabled == f.running.Load() && (!cfg.enabled || int64(cfg.maxBytes) == f.size.Load()) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !cfg.enabled {
		if f.rec != nil {
			f.stopLocked()
		}
		return
	}
	if f.rec != nil {
		if f.maxBytes == cfg.maxBytes {
			return
		}
		// A new cap needs a new recorder; the last snapshot stays.
		f.rec.Stop()
		f.rec = nil
		f.running.Store(false)
	}
	// Half the cap for the window: MaxBytes is a hint and a snapshot can exceed it.
	rec := trace.NewFlightRecorder(trace.FlightRecorderConfig{MaxBytes: uint64(max(cfg.maxBytes/2, 1))})
	if err := rec.Start(); err != nil {
		if f.logger != nil {
			f.logger.Debug("api: flight recorder start failed", slog.String("error", err.Error()))
		}
		return
	}
	f.rec, f.maxBytes = rec, cfg.maxBytes
	f.size.Store(int64(cfg.maxBytes))
	f.running.Store(true)
}

func (f *flightRecorder) stopLocked() {
	if f.rec != nil {
		f.rec.Stop()
		f.rec = nil
	}
	f.running.Store(false)
	f.snapMu.Lock()
	f.snap, f.lastAt = nil, time.Time{}
	f.snapMu.Unlock()
}

// capture saves a snapshot in the background, at most once per configured interval.
func (f *flightRecorder) capture() {
	if !f.running.Load() || !f.saving.CompareAndSwap(false, true) {
		return
	}
	f.snapMu.Lock()
	due := f.lastAt.IsZero() || time.Since(f.lastAt) >= f.config().minInterval
	f.snapMu.Unlock()
	if !due {
		f.saving.Store(false)
		return
	}
	go func() {
		defer f.saving.Store(false)
		f.save()
	}()
}

func (f *flightRecorder) save() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rec == nil {
		return
	}
	w := &cappedBuffer{limit: f.maxBytes}
	_, err := f.rec.WriteTo(w)
	f.snapMu.Lock()
	defer f.snapMu.Unlock()
	f.lastAt = time.Now()
	if err != nil {
		if f.logger != nil {
			f.logger.Warn("api: flight recorder snapshot dropped", slog.String("error", err.Error()))
		}
		return
	}
	f.snap = w.buf.Bytes()
}

// snapshot is the last saved trace, nil when there is none.
func (f *flightRecorder) snapshot() []byte {
	f.snapMu.Lock()
	defer f.snapMu.Unlock()
	return f.snap
}

var errTraceTooLarge = errors.New("trace is over the size cap")

// cappedBuffer refuses a write that would pass limit; a cut trace cannot be read anyway.
type cappedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.limit {
		return 0, errTraceTooLarge
	}
	return b.buf.Write(p)
}

// liveFlightConfig reads the flight recorder settings; without a settings service it is off.
func (rt *Router) liveFlightConfig() flightConfig {
	s := rt.runtimeSettings
	if s == nil {
		return flightConfig{}
	}
	ctx := context.Background()
	if !s.Bool(ctx, runtimesettings.KeyFlightRecorderEnabled) {
		return flightConfig{}
	}
	return flightConfig{
		enabled:     true,
		maxBytes:    s.Int(ctx, runtimesettings.KeyFlightRecorderMaxMB) << 20,
		minInterval: s.Duration(ctx, runtimesettings.KeyFlightRecorderMinInterval),
	}
}
