package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

// drainBatchMaxLines/drainBatchMaxWait bound how a DrainForwarder groups
// lines before calling a DrainSink's Send, the same batching shape
// LogCollector.StreamOne already uses for its own SQLite writes
// (logBatchMaxLines/logBatchMaxWait), sized smaller since a drain sink is
// an external network call, not a local write, and a live tail already
// exists for anyone who needs sub-second delivery.
const (
	drainBatchMaxLines = 50
	drainBatchMaxWait  = 2 * time.Second
)

// DrainSinkType selects which external sink protocol a drain uses.
// Defined locally rather than importing internal/store's LogDrainType:
// this package's own doc comments elsewhere (e.g. DesiredService's
// NodeStatus precedent) already establish "define locally, don't import
// a higher-level package's vocabulary" for cross-package enums like this.
type DrainSinkType string

// The sink protocols buildDrainSink knows how to construct.
const (
	DrainSinkHTTP   DrainSinkType = "http"
	DrainSinkSyslog DrainSinkType = "syslog"
	DrainSinkSplunk DrainSinkType = "splunk"
	// DrainSinkElasticsearch also serves OpenSearch, which takes the same bulk API.
	DrainSinkElasticsearch DrainSinkType = "elasticsearch"
)

// DrainConfig is one resource's external log-forwarding configuration,
// the telemetry-package-local shape a caller's configFunc (see Run)
// resolves from wherever it actually persists (internal/store's
// LogDrain, for application services).
type DrainConfig struct {
	ResourceID string
	// Incarnation tells two lives of the same app name apart.
	Incarnation string
	Type        DrainSinkType
	Target      string
	Enabled     bool
	// HeaderName and HeaderValue add one request header on http delivery. HeaderValue is a secret.
	HeaderName  string
	HeaderValue string
	// Token and Index configure a splunk sink. Token is a secret.
	Token string
	Index string
	// Username switches an elasticsearch sink to basic auth with Token as the password; empty means Token is an API key.
	Username string
	// RetryAttempts and RetryBackoff come from runtime settings and bound bulk retries.
	RetryAttempts int
	RetryBackoff  time.Duration
	// CredentialUnavailable keeps the drain listed as failing instead of sending without its credential.
	CredentialUnavailable bool
}

// DrainSink is the narrow surface a log drain forwarder needs from a
// concrete sink implementation (HTTPSink, syslog). Send should treat a
// partial failure (e.g. some lines rejected) as a whole-batch error:
// there's no per-line retry here, a failed batch is simply dropped and
// logged, the same best-effort shape LogBroadcaster.Publish's own doc
// comment already establishes for a slow live-tail subscriber.
type DrainSink interface {
	Send(ctx context.Context, entries []LogEntry) error
}

// DrainForwarder taps LogBroadcaster the same way a live SSE viewer
// does (Subscribe/Publish, broadcast.go), so it is purely an additional
// consumer of the log stream: it never touches LogCollector, WriteLogBatch,
// or QueryLogs, and a drain forwarding failure can never affect the
// node-local store or a live tail.
type DrainForwarder struct {
	broadcaster *LogBroadcaster
	logger      *slog.Logger
	buildSink   func(DrainConfig) (DrainSink, error)

	mu     sync.Mutex
	states map[string]*drainState
	gaps   map[string][]DrainGap
}

// NewDrainForwarder builds a DrainForwarder reading from broadcaster.
// logger defaults to slog.Default() if nil. programTag is the syslog
// program tag a DrainSinkSyslog sink identifies itself with (see
// newSyslogSink); callers pass brand.Brand.ShortName, following the same
// "resolve brand outside this package" convention
// internal/reconcile/application.WithNetworkPrefix already establishes.
func NewDrainForwarder(broadcaster *LogBroadcaster, httpClient *http.Client, logger *slog.Logger, programTag string) *DrainForwarder {
	if logger == nil {
		logger = slog.Default()
	}
	httpClient = drainClient(httpClient)
	return &DrainForwarder{
		broadcaster: broadcaster,
		logger:      logger,
		buildSink:   func(cfg DrainConfig) (DrainSink, error) { return buildDrainSink(cfg, httpClient, programTag) },
	}
}

// Run derives the desired drain set via configFunc on a resync interval
// and keeps exactly one forwarding goroutine alive per currently-enabled
// ResourceID, mirroring LogCollector.Run's own reconcile-loop shape
// exactly (same active-map/start/cancel pattern) so the two collectors
// read as one family even though they serve different consumers.
func (f *DrainForwarder) Run(ctx context.Context, resync time.Duration, configFunc func(context.Context) ([]DrainConfig, error)) error {
	// keyed by ResourceID; cfg is kept so a target or header edit restarts the forwarder.
	type activeDrain struct {
		cancel context.CancelFunc
		cfg    DrainConfig
	}
	active := make(map[string]activeDrain)

	reconcile := func() {
		configs, err := configFunc(ctx)
		if err != nil {
			f.logger.Error("telemetry: list log drain targets failed", slog.String("error", err.Error()))
			return
		}

		wanted := make(map[string]DrainConfig, len(configs))
		for _, c := range configs {
			if c.Enabled {
				wanted[c.ResourceID] = c
			}
		}

		for id, a := range active {
			if w, ok := wanted[id]; !ok || w != a.cfg {
				a.cancel()
				delete(active, id)
				f.dropState(id)
			}
		}

		for id, cfg := range wanted {
			if _, ok := active[id]; ok {
				continue
			}
			drainCtx, cancel := context.WithCancel(ctx) //nolint:gosec // cancel is stored in active and called from the two loops above, gosec's static check can't trace a func value stored in a map
			active[id] = activeDrain{cancel: cancel, cfg: cfg}
			go f.forwardOne(drainCtx, cfg, f.newState(id))
		}
	}

	reconcile()

	ticker := time.NewTicker(resync)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			for _, a := range active {
				a.cancel()
			}
			return ctx.Err()
		case <-ticker.C:
			reconcile()
		}
	}
}

// forwardOne subscribes to cfg.ResourceID on the broadcaster and batches
// every line it receives (drainBatchMaxLines/drainBatchMaxWait) into
// sink.Send calls, until ctx is cancelled. A sink build failure or a
// Send failure is logged and recorded in state: a misconfigured or
// temporarily unreachable external sink must never affect log ingestion,
// storage, or the live tail, only this resource's own forwarding.
func (f *DrainForwarder) forwardOne(ctx context.Context, cfg DrainConfig, state *drainState) {
	var sink DrainSink
	// build is tried again with each batch, so a sink that was unreachable at start recovers.
	build := func(lines int) bool {
		if sink != nil {
			return true
		}
		var err error
		if cfg.CredentialUnavailable {
			err = errDrainCredential
		} else {
			sink, err = f.buildSink(cfg)
		}
		if err != nil {
			sink = nil
			state.failed(time.Now(), err, lines, true)
			f.logger.Error("telemetry: build log drain sink failed",
				slog.String("resource_id", cfg.ResourceID), slog.String("error", safeDrainLogError(err)))
			return false
		}
		return true
	}
	build(0)

	ch, takeDropped, unsubscribe := f.broadcaster.SubscribeCounted(cfg.ResourceID)
	defer unsubscribe()
	var drops dropWatch
	lost := func(from, to time.Time, lines int64) {
		f.recordHole(cfg.ResourceID, cfg.Incarnation, from, to, lines)
	}
	var lastRead, lastAt time.Time

	ticker := time.NewTicker(drainBatchMaxWait)
	defer ticker.Stop()

	batch := make([]LogEntry, 0, drainBatchMaxLines)
	flush := func(sendCtx context.Context) {
		if len(batch) == 0 {
			return
		}
		if !build(len(batch)) {
			f.recordGap(cfg.ResourceID, cfg.Incarnation, batch)
		} else if err := sink.Send(sendCtx, batch); err != nil {
			state.failed(time.Now(), err, len(batch), false)
			f.recordGap(cfg.ResourceID, cfg.Incarnation, batch)
			f.logger.Error("telemetry: log drain send failed",
				slog.String("resource_id", cfg.ResourceID), slog.String("error", safeDrainLogError(err)))
		} else {
			state.sent(time.Now())
			f.closeGap(cfg.ResourceID)
		}
		batch = batch[:0]
	}

	for {
		select {
		case <-ctx.Done():
			drops.flush(time.Now(), takeDropped, lost)
			flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			flush(flushCtx)
			cancel()
			// Lines still queued are never sent by this forwarder.
			var queued []LogEntry
			for n := len(ch); n > 0; n-- {
				queued = append(queued, <-ch)
			}
			f.recordGap(cfg.ResourceID, cfg.Incarnation, queued)
			if n := len(queued); n > 0 {
				lastAt = queued[n-1].Timestamp
			}
			if n := takeDropped(); n > 0 {
				lost(lastAt, time.Now(), n)
			}
			return
		case entry, ok := <-ch:
			if !ok {
				drops.flush(time.Now(), takeDropped, lost)
				flush(ctx)
				return
			}
			batch = append(batch, entry)
			lastRead, lastAt = time.Now(), entry.Timestamp
			drops.received(entry.Timestamp, len(ch), takeDropped, lost)
			if len(batch) >= drainBatchMaxLines {
				flush(ctx)
			}
		case <-ticker.C:
			if len(ch) == 0 && time.Since(lastRead) >= drainBatchMaxWait {
				drops.flush(time.Now(), takeDropped, lost)
			}
			flush(ctx)
		}
	}
}

// drainClient copies client with a send timeout and no redirect following: a followed
// 301 or 302 turns the POST into a GET, so a 200 would count lost lines as delivered.
func drainClient(client *http.Client) *http.Client {
	if client == nil {
		return nil
	}
	c := *client
	if c.Timeout == 0 {
		c.Timeout = httpSinkTimeout
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

// buildDrainSink is DrainForwarder's default sink factory, overridable
// in tests via the buildSink field. programTag is only used by the
// syslog sink; see newSyslogSink.
func buildDrainSink(cfg DrainConfig, httpClient *http.Client, programTag string) (DrainSink, error) {
	switch cfg.Type {
	case DrainSinkHTTP:
		if cfg.Target == "" {
			return nil, errors.New("telemetry: http log drain requires a target URL")
		}
		sink := NewHTTPSink(cfg.Target, httpClient)
		sink.HeaderName, sink.HeaderValue = cfg.HeaderName, cfg.HeaderValue
		return sink, nil
	case DrainSinkSplunk:
		if cfg.Target == "" || cfg.Token == "" {
			return nil, errors.New("telemetry: splunk log drain requires a target URL and a token")
		}
		return NewSplunkSink(cfg.Target, cfg.Token, cfg.Index, httpClient), nil
	case DrainSinkElasticsearch:
		if cfg.Target == "" || cfg.Token == "" {
			return nil, errors.New("telemetry: elasticsearch log drain requires a target URL and a credential")
		}
		index := cfg.Index
		if index == "" {
			index = DefaultElasticIndex(programTag)
		}
		if !ValidElasticIndex(index) {
			return nil, errors.New("telemetry: elasticsearch log drain index name is not valid")
		}
		return NewElasticsearchSink(cfg.Target, index, cfg.Username, cfg.Token, cfg.RetryAttempts, cfg.RetryBackoff, httpClient), nil
	case DrainSinkSyslog:
		return newSyslogSink(cfg.Target, programTag)
	default:
		return nil, fmt.Errorf("telemetry: unknown log drain sink type %q", cfg.Type)
	}
}
