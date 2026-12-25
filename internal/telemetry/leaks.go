package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
)

const appResourcePrefix = "service:"

// LeakConfig is the live detection settings.
type LeakConfig struct {
	Alerts, Shapes        bool
	ScanBytes, MaxPending int
	// PerApp caps the findings one app may hold between writes, so one tenant cannot fill MaxPending.
	PerApp int
	// FlushEvery is how often the detector writes what it counted.
	FlushEvery time.Duration
}

// LeakObservation counts log lines of one app that held one secret slot or key shape, never the text.
type LeakObservation struct {
	App                 string
	Origins             []secretmask.Origin
	Shape               string
	Count               int
	FirstSeen, LastSeen time.Time
}

// LeakSink persists observations.
type LeakSink interface {
	RecordLeaks(ctx context.Context, seen []LeakObservation) error
}

type leakKey struct {
	app, shape string
	hit        secretmask.HitID
}

type leakTally struct {
	count       int
	first, last time.Time
}

// LeakDetector counts mask hits on the log ingest path and hands them to the sink in batches.
type LeakDetector struct {
	sink   LeakSink
	config func(context.Context) LeakConfig
	reg    *secretmask.Registry
	logger *slog.Logger

	mu      sync.Mutex
	pending map[leakKey]leakTally
	perApp  map[string]int
	// lost is the time of the newest hit per app that was seen but never written.
	lost map[string]time.Time

	// flushMu makes a flush wait for one already writing, so its hits are stored when it returns.
	flushMu sync.Mutex
}

// ErrLeaksUnconfirmed means hits may exist that are not in the store, so nothing can be said about them.
var ErrLeaksUnconfirmed = errors.New("telemetry: secret hits in the logs could not be confirmed")

// NewLeakDetector detects against the process-wide mask registry.
func NewLeakDetector(sink LeakSink, config func(context.Context) LeakConfig, logger *slog.Logger) *LeakDetector {
	// ref: ad30b8549a7e
	return &LeakDetector{sink: sink, config: config, reg: secretmask.Default(), logger: logger, pending: map[leakKey]leakTally{}, perApp: map[string]int{}, lost: map[string]time.Time{}}
}

// SetLeakDetector turns on leak detection for app log lines; call it before Run.
func (lc *LogCollector) SetLeakDetector(d *LeakDetector) { lc.leaks = d }

func (d *LeakDetector) settings(ctx context.Context) LeakConfig {
	if d == nil {
		return LeakConfig{}
	}
	return d.config(ctx)
}

// mask is maskEntry that also counts what was hidden, for app resources with detection on.
func (d *LeakDetector) mask(resourceID string, e LogEntry, cfg LeakConfig) LogEntry {
	app, isApp := strings.CutPrefix(resourceID, appResourcePrefix)
	if d == nil || !cfg.Alerts || !isApp {
		return maskEntry(e)
	}
	masked, hits := d.reg.MaskHits(e.Message)
	e.Message = masked
	if e.FieldsJSON != "" {
		e.FieldsJSON = d.reg.Mask(e.FieldsJSON)
	}
	for _, id := range hits {
		d.count(leakKey{app: app, hit: id}, e.Timestamp, cfg)
	}
	if cfg.Shapes {
		// Scanned after masking, so a stored value is only reported under its own name.
		for _, shape := range secretmask.DetectShapes(masked, cfg.ScanBytes) {
			d.count(leakKey{app: app, shape: shape}, e.Timestamp, cfg)
		}
	}
	return e
}

func (d *LeakDetector) count(k leakKey, at time.Time, cfg LeakConfig) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t, ok := d.pending[k]
	if !ok && (len(d.pending) >= cfg.MaxPending || (cfg.PerApp > 0 && d.perApp[k.app] >= cfg.PerApp)) {
		d.markLost(k.app, at)
		return
	}
	if !ok {
		d.perApp[k.app]++
	}
	if !ok || at.Before(t.first) {
		t.first = at
	}
	if at.After(t.last) {
		t.last = at
	}
	t.count++
	d.pending[k] = t
}

func (d *LeakDetector) markLost(app string, at time.Time) {
	if at.After(d.lost[app]) {
		d.lost[app] = at
	}
}

// defaultLeakFlushEvery applies when the setting is unavailable, so the loop never spins.
const defaultLeakFlushEvery = 15 * time.Second

// Run is the only writer to the sink: log streams just count, so one app's noisy secret
// cannot make another app's ingest do control plane writes.
func (d *LeakDetector) Run(ctx context.Context) {
	if d == nil {
		return
	}
	for {
		every := d.settings(ctx).FlushEvery
		if every <= 0 {
			every = defaultLeakFlushEvery
		}
		select {
		case <-ctx.Done():
			final, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			d.Flush(final)
			cancel()
			return
		case <-time.After(every):
			flushCtx, cancel := context.WithTimeout(ctx, every)
			d.Flush(flushCtx)
			cancel()
		}
	}
}

// Flush sends everything counted so far to the sink; a failed batch is dropped, the next line counts again.
func (d *LeakDetector) Flush(ctx context.Context) {
	if d == nil {
		return
	}
	if err := d.write(ctx, ""); err != nil {
		d.logger.Warn("telemetry: record secret leaks failed", slog.String("error", err.Error()))
	}
}

// Confirm stores every hit counted for app so far. It fails when detection is off or a hit after since was
// dropped, because the store then cannot tell whether the secret was seen again.
func (d *LeakDetector) Confirm(ctx context.Context, app string, since time.Time) error {
	if !d.settings(ctx).Alerts {
		return fmt.Errorf("%w: detection is off", ErrLeaksUnconfirmed)
	}
	if err := d.write(ctx, app); err != nil {
		return fmt.Errorf("%w: %w", ErrLeaksUnconfirmed, err)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.lost[app].After(since) {
		return fmt.Errorf("%w: some were dropped", ErrLeaksUnconfirmed)
	}
	return nil
}

// write hands the pending hits of one app, or of all apps when app is empty, to the sink.
func (d *LeakDetector) write(ctx context.Context, app string) error {
	d.flushMu.Lock()
	defer d.flushMu.Unlock()
	batch := map[leakKey]leakTally{}
	d.mu.Lock()
	for k, t := range d.pending {
		if app == "" || k.app == app {
			batch[k] = t
			delete(d.pending, k)
			delete(d.perApp, k.app)
		}
	}
	d.mu.Unlock()
	if len(batch) == 0 {
		return nil
	}
	seen := make([]LeakObservation, 0, len(batch))
	for k, t := range batch {
		o := LeakObservation{App: k.app, Shape: k.shape, Count: t.count, FirstSeen: t.first, LastSeen: t.last}
		if k.shape == "" {
			o.Origins = d.reg.Origins(k.hit)
		}
		seen = append(seen, o)
	}
	err := d.sink.RecordLeaks(ctx, seen)
	if err != nil {
		d.mu.Lock()
		for k, t := range batch {
			d.markLost(k.app, t.last)
		}
		d.mu.Unlock()
	}
	return err
}
