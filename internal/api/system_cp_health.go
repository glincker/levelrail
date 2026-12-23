package api

import (
	"context"
	"encoding/json"
	"github.com/glincker/levelrail/internal/spool"
	"log/slog"
	"net/http"
	"os"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/cphealth"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/integrity"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	streamRetryAfterSecs = "5"
	maxStreamHolders     = 10
)

// ControlPlaneDB is the database surface the health page reads and fixes.
type ControlPlaneDB interface {
	Metrics() store.DBMetrics
	CheckpointWAL(ctx context.Context, truncate bool) error
	Optimize(ctx context.Context) error
	ResetSlowQueries()
}

// TelemetryStore is the metrics database surface the health page reads and compacts.
type TelemetryStore interface {
	FileBytes(ctx context.Context) (int64, error)
	Compact(ctx context.Context) error
}

// ControlPlaneProbe wires the health page to the running process.
type ControlPlaneProbe struct {
	DB             ControlPlaneDB
	Reconcile      func() reconcile.Stats
	ResyncInterval time.Duration
	Lag            func() map[string]time.Duration // per reconciler kind, from the engine
	Telemetry      TelemetryStore
	MemoryLimit    footprint.MemoryLimit
	Integrity      IntegrityProbe
	Guard          GuardProbe
	AppCount       func(ctx context.Context) int
}

// GuardProbe is the reconcile storm protection the health page reads and resets.
type GuardProbe interface {
	Status() reconcile.GuardStatus
	Reset(name string) int
}

type cpHealthState struct {
	probe   atomic.Pointer[ControlPlaneProbe]
	streams atomic.Int64
	cap     int64 // test override; production reads the runtime setting

	cache cpHealthCache

	holdMu  sync.Mutex
	holders map[string]int
}

func (s *cpHealthState) hold(caller string, delta int) {
	s.holdMu.Lock()
	defer s.holdMu.Unlock()
	if s.holders == nil {
		s.holders = map[string]int{}
	}
	if s.holders[caller]+delta <= 0 {
		delete(s.holders, caller)
		return
	}
	s.holders[caller] += delta
}

func (s *cpHealthState) topHolders() []cpStreamHolder {
	s.holdMu.Lock()
	out := make([]cpStreamHolder, 0, len(s.holders))
	for c, n := range s.holders {
		out = append(out, cpStreamHolder{Caller: c, Streams: n})
	}
	s.holdMu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Streams != out[j].Streams {
			return out[i].Streams > out[j].Streams
		}
		return out[i].Caller < out[j].Caller
	})
	if len(out) > maxStreamHolders {
		out = out[:maxStreamHolders]
	}
	return out
}

// SetControlPlaneProbe enables GET /api/v1/system/control-plane-health.
func (rt *Router) SetControlPlaneProbe(p ControlPlaneProbe) { rt.cpHealth.probe.Store(&p) }

func (rt *Router) streamCap() int64 {
	if rt.cpHealth.cap > 0 {
		return rt.cpHealth.cap
	}
	return int64(rt.changesSettings().Limit(context.Background(), runtimesettings.KeyMaxLiveStreams))
}

// startLiveSSE is startSSE for long lived streams: it refuses new ones past the cap so a stampede cannot starve the process.
func (rt *Router) startLiveSSE(w http.ResponseWriter, r *http.Request) (http.Flusher, bool) {
	s := &rt.cpHealth
	if s.streams.Add(1) > rt.streamCap() {
		s.streams.Add(-1)
		w.Header().Set("Retry-After", streamRetryAfterSecs)
		writeError(w, http.StatusServiceUnavailable, "too many live streams, retry shortly")
		return nil, false
	}
	flusher, ok := startSSE(w)
	if !ok {
		s.streams.Add(-1)
		return nil, false
	}
	flusher = newDeadlineFlusher(w, flusher, streamWriteTimeout())
	caller := "unknown"
	if pt, pid, _, err := rt.callerPrincipal(r); err == nil {
		caller = pt + ":" + pid
	}
	s.hold(caller, 1)
	go func() {
		<-r.Context().Done()
		s.streams.Add(-1)
		s.hold(caller, -1)
	}()
	return flusher, true
}

type cpHealthResource struct {
	CheckedAt  time.Time            `json:"checked_at"`
	Runtime    cpRuntime            `json:"runtime"`
	DB         store.DBMetrics      `json:"db"`
	Reconcile  cpReconcile          `json:"reconcile"`
	Streams    cpStreams            `json:"streams"`
	Footprint  cpFootprint          `json:"footprint"`
	Spool      spool.Stats          `json:"spool"`
	Idle       footprint.Assessment `json:"idle_footprint"`
	Thresholds cphealth.Thresholds  `json:"thresholds"`
	Findings   []cphealth.Finding   `json:"findings"`
	Status     string               `json:"status"`

	SlowRequestThresholdMS float64            `json:"slow_request_threshold_ms"`
	SlowRequests           []slowRequestEntry `json:"slow_requests"`
	HotRoutes              []routeStat        `json:"hot_routes"`
}

type cpRuntime struct {
	Goroutines int     `json:"goroutines"`
	HeapBytes  uint64  `json:"heap_bytes"`
	GCPauseMS  float64 `json:"gc_pause_ms"`
	CPUs       int     `json:"cpus"`
}

type cpReconcile struct {
	Passes      int64   `json:"passes"`
	Controllers int     `json:"controllers"`
	LastPassMS  float64 `json:"last_pass_ms"`
	P50MS       float64 `json:"p50_ms"`
	P95MS       float64 `json:"p95_ms"`
	Slowest     string  `json:"slowest_controller"`
	LagSeconds  float64 `json:"lag_seconds"`
	Pending     bool    `json:"pending"`

	// Costs lists the most expensive controllers by total time since start.
	Costs []cpControllerCost `json:"costs,omitempty"`

	// Queue is set only while the concurrent worker pool runs.
	Queue *cpQueue              `json:"queue,omitempty"`
	Guard reconcile.GuardStatus `json:"guard"`
}

type cpControllerCost struct {
	Name    string  `json:"name"`
	Runs    int64   `json:"runs"`
	Errors  int64   `json:"errors"`
	TotalMS float64 `json:"total_ms"`
	MaxMS   float64 `json:"max_ms"`
}

type cpQueue struct {
	Workers           int     `json:"workers"`
	Depth             int     `json:"queue_depth"`
	InFlight          int     `json:"in_flight"`
	OldestWaitSeconds float64 `json:"oldest_wait_seconds"`
	// Kinds lists the backlog per controller kind; SlowPath counts controllers out of retry budget.
	Kinds     []cpQueueKind `json:"kinds"`
	SlowPath  int           `json:"slow_path"`
	ShedTotal int64         `json:"shed_total"`
}

type cpQueueKind struct {
	Kind              string  `json:"kind"`
	Depth             int     `json:"depth"`
	InFlight          int     `json:"in_flight"`
	OldestWaitSeconds float64 `json:"oldest_wait_seconds"`
}

type cpFootprint struct {
	RSSBytes       uint64                     `json:"rss_bytes"`
	Threads        int                        `json:"threads"`
	OpenFDs        int                        `json:"open_fds"`
	CPUPercent     float64                    `json:"cpu_percent"`
	TelemetryBytes int64                      `json:"telemetry_bytes"`
	MemoryLimit    footprint.MemoryLimit      `json:"memory_limit"`
	Loops          []footprint.LoopInfo       `json:"loops"`
	Goroutines     []footprint.SubsystemCount `json:"goroutines_by_subsystem"`
}

type cpStreams struct {
	Active  int64            `json:"active"`
	Cap     int64            `json:"cap"`
	Holders []cpStreamHolder `json:"holders"`
}

type cpStreamHolder struct {
	Caller  string `json:"caller"`
	Streams int    `json:"streams"`
}

func durMS(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

func (rt *Router) cpHealthSnapshot() (cpHealthResource, bool) {
	p := rt.cpHealth.probe.Load()
	if p == nil || p.DB == nil {
		return cpHealthResource{}, false
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	now := time.Now().UTC()
	res := cpHealthResource{
		CheckedAt: now,
		Runtime: cpRuntime{
			Goroutines: runtime.NumGoroutine(), HeapBytes: ms.HeapAlloc, CPUs: runtime.NumCPU(),
			GCPauseMS: float64(ms.PauseNs[(ms.NumGC+255)%256]) / float64(time.Millisecond),
		},
		DB:      p.DB.Metrics(),
		Streams: cpStreams{Active: rt.cpHealth.streams.Load(), Cap: rt.streamCap(), Holders: rt.cpHealth.topHolders()},
	}
	res.Spool = spool.Usage()
	res.SlowRequestThresholdMS = durMS(rt.liveSlowThreshold())
	res.SlowRequests = rt.slowRequests.snapshot()
	res.HotRoutes = rt.slowRequests.stats.top(routeStatReport)
	proc := footprint.ReadProc()
	res.Footprint = cpFootprint{
		RSSBytes: proc.RSSBytes, Threads: proc.Threads, OpenFDs: proc.OpenFDs, CPUPercent: proc.CPUPercent,
		MemoryLimit: p.MemoryLimit, Loops: footprint.Loops(), Goroutines: footprint.Subsystems(),
	}
	if p.Telemetry != nil {
		if n, err := p.Telemetry.FileBytes(context.Background()); err == nil {
			res.Footprint.TelemetryBytes = n
		}
	}
	res.Idle = rt.idleAssessment(p)
	var rs reconcile.Stats
	if p.Reconcile != nil {
		rs = p.Reconcile()
		res.Reconcile = cpReconcile{
			Passes: rs.Passes, Controllers: rs.Controllers, LastPassMS: durMS(rs.LastPass),
			P50MS: durMS(rs.P50), P95MS: durMS(rs.P95), Slowest: rs.SlowestName, Pending: rs.Pending,
		}
		for _, c := range rs.Costs {
			res.Reconcile.Costs = append(res.Reconcile.Costs, cpControllerCost{Name: c.Name, Runs: c.Runs, Errors: c.Errors, TotalMS: durMS(c.Total), MaxMS: durMS(c.Max)})
		}
		if q := rs.Queue; q != nil {
			cq := &cpQueue{Workers: q.Workers, Depth: q.Depth, InFlight: q.InFlight, OldestWaitSeconds: q.OldestWait.Seconds(), SlowPath: q.SlowPath, ShedTotal: q.ShedTotal, Kinds: []cpQueueKind{}}
			for _, k := range q.Kinds {
				cq.Kinds = append(cq.Kinds, cpQueueKind{Kind: k.Kind, Depth: k.Depth, InFlight: k.InFlight, OldestWaitSeconds: k.OldestWait.Seconds()})
			}
			res.Reconcile.Queue = cq
		}
		if !rs.LastPassAt.IsZero() {
			res.Reconcile.LagSeconds = now.Sub(rs.LastPassAt).Seconds()
		}
	}
	var integrityFailed bool
	if p.Integrity != nil {
		integrityFailed = !p.Integrity.Status().Healthy
	}
	res.Reconcile.Guard = reconcile.GuardStatus{Breakers: []reconcile.BreakerStatus{}}
	if p.Guard != nil {
		res.Reconcile.Guard = p.Guard.Status()
	}
	var lag map[string]time.Duration
	if p.Lag != nil {
		lag = p.Lag()
	}
	lagWarn := time.Duration(rt.changesSettings().Int(context.Background(), runtimesettings.KeyReconcileLagWarnSeconds)) * time.Second
	res.Thresholds = cphealth.DefaultThresholds(os.Getenv)
	var dockerErr string
	if rt.dockerPinger != nil {
		ctx, cancel := context.WithTimeout(context.Background(), dockerPingTimeout)
		defer cancel()
		if err := rt.pingDocker(ctx); err != nil {
			dockerErr = err.Error()
		}
	}
	res.Findings = cphealth.Evaluate(cphealth.Inputs{
		DockerError:  dockerErr,
		OpenBreakers: res.Reconcile.Guard.OpenBreakers, RecentLimited: res.Reconcile.Guard.RecentLimited, IntegrityFailed: integrityFailed,
		Goroutines: res.Runtime.Goroutines, HeapBytes: res.Runtime.HeapBytes,
		DBP95MS: res.DB.P95MS, DBWaitCount: res.DB.WaitCount, DBInUse: res.DB.InUse,
		WALBytes: res.DB.WALBytes, SlowQueries: res.DB.SlowQueries,
		ReconcilePass: rs.LastPass, LastPassAt: rs.LastPassAt, ResyncInterval: p.ResyncInterval,
		RSSBytes: proc.RSSBytes, Threads: proc.Threads, TelemetryBytes: res.Footprint.TelemetryBytes,
		Streams: int(res.Streams.Active), StreamCap: int(res.Streams.Cap), Now: now,
		ReconcilerLag: lag, LagWarn: lagWarn,
	}, res.Thresholds)
	sort.SliceStable(res.Findings, func(i, j int) bool {
		return res.Findings[i].Severity == cphealth.SeverityCrit && res.Findings[j].Severity != cphealth.SeverityCrit
	})
	res.Status = "ok"
	for _, f := range res.Findings {
		if f.Severity == cphealth.SeverityCrit {
			res.Status = "crit"
			break
		}
		res.Status = "warn"
	}
	return res, true
}

// normalizeSlices turns nil slices into empty ones so they serialize as [], not null.
func (r *cpHealthResource) normalizeSlices() {
	if r.Findings == nil {
		r.Findings = []cphealth.Finding{}
	}
	if r.Footprint.Loops == nil {
		r.Footprint.Loops = []footprint.LoopInfo{}
	}
	if r.Footprint.Goroutines == nil {
		r.Footprint.Goroutines = []footprint.SubsystemCount{}
	}
	if r.HotRoutes == nil {
		r.HotRoutes = []routeStat{}
	}
	if r.DB.HotStatements == nil {
		r.DB.HotStatements = []store.HotStatement{}
	}
	if r.DB.RecentSlow == nil {
		r.DB.RecentSlow = []store.SlowQuery{}
	}
	if r.Reconcile.Guard.Breakers == nil {
		r.Reconcile.Guard.Breakers = []reconcile.BreakerStatus{}
	}
	if r.Idle.Checks == nil {
		r.Idle.Checks = []footprint.MetricCheck{}
	}
}

// handleGetCPHealth returns the health of the control plane itself.
func (rt *Router) handleGetCPHealth(w http.ResponseWriter, _ *http.Request) {
	res, ok := rt.cpHealth.cache.get(cpHealthCacheTTL(), rt.cpHealthSnapshot)
	if !ok {
		writeError(w, http.StatusNotImplemented, "control plane health is not available")
		return
	}
	res.normalizeSlices()
	writeJSON(w, http.StatusOK, res)
}

type cpHealthFixRequest struct {
	Fix  string `json:"fix"`
	Name string `json:"name,omitempty"`
	// StepUp is required for integrity_restore, which stages a database restore.
	StepUp *stepUpProof `json:"step_up,omitempty"`
}

func (rt *Router) handleCPHealthFix(w http.ResponseWriter, r *http.Request) {
	p := rt.cpHealth.probe.Load()
	if p == nil || p.DB == nil {
		writeError(w, http.StatusNotImplemented, "control plane health is not available")
		return
	}
	var req cpHealthFixRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	var err error
	_, _, actor, _ := rt.currentActor(r)
	switch req.Fix {
	case cphealth.FixResetGuard:
		if p.Guard == nil {
			writeError(w, http.StatusNotImplemented, "reconcile protection is not available")
			return
		}
		p.Guard.Reset("")
	case cphealth.FixIntegrityCheck, cphealth.FixIntegrityFix:
		if p.Integrity == nil {
			writeError(w, http.StatusNotImplemented, "database integrity checks are not available")
			return
		}
		if req.Fix == cphealth.FixIntegrityCheck {
			p.Integrity.Check(r.Context(), integrity.ModeFull)
		} else if !rt.stepUpOwnerOnce(w, r, req.StepUp, integrityRestoreStepUpApp, "restore the control plane database", "database restore") {
			return
		} else if _, err = p.Integrity.Restore(r.Context(), req.Name, actor); err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
	case cphealth.FixWALCheckpoint:
		err = p.DB.CheckpointWAL(r.Context(), true)
	case cphealth.FixDBOptimize:
		err = p.DB.Optimize(r.Context())
	case cphealth.FixResetSlowLog:
		p.DB.ResetSlowQueries()
		rt.slowRequests.stats.reset()
	case cphealth.FixTelemetryPrune:
		if p.Telemetry == nil {
			writeError(w, http.StatusNotImplemented, "metrics database is not available")
			return
		}
		err = p.Telemetry.Compact(r.Context())
	default:
		writeError(w, http.StatusBadRequest, "unknown fix")
		return
	}
	if err != nil {
		rt.internalError(w, "api: control plane health fix failed", err)
		return
	}
	rt.logger.Info("api: control plane health fix applied", slog.String("fix", req.Fix), slog.String("actor", actor))
	res, _ := rt.cpHealthSnapshot()
	res.normalizeSlices()
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) idleAssessment(p *ControlPlaneProbe) footprint.Assessment {
	apps := 0
	if p.AppCount != nil {
		apps = p.AppCount(context.Background())
	}
	cur := footprint.Snapshot(footprint.CPUWindowFromEnv(os.Getenv), apps)
	tol, err := footprint.ToleranceFromEnv(os.Getenv)
	a := footprint.Assess(cur, footprint.Baseline(), runtime.GOOS, runtime.GOARCH, tol, err)
	a.BootStages = footprint.BootStages()
	a.BootTotalMS = float64(footprint.BootTotal()) / float64(time.Millisecond)
	return a
}

func (rt *Router) handleGetIdleFootprint(w http.ResponseWriter, _ *http.Request) {
	p := rt.cpHealth.probe.Load()
	if p == nil {
		writeError(w, http.StatusNotImplemented, "control plane health is not available")
		return
	}
	writeJSON(w, http.StatusOK, rt.idleAssessment(p))
}

// slowStatementsResource is the slowest statements ring of the control plane's own database.
type slowStatementsResource struct {
	Enabled         bool                  `json:"enabled"`
	SlowThresholdMS int                   `json:"slow_threshold_ms"`
	RingSize        int                   `json:"ring_size"`
	Statements      []store.SlowStatement `json:"statements"`
}

// handleGetSlowStatements serves GET /api/v1/system/slow-statements: statement text only, never bound values.
func (rt *Router) handleGetSlowStatements(w http.ResponseWriter, r *http.Request) {
	cfg := rt.statementTimingConfig(r)
	list := store.SlowStatements()
	if list == nil {
		list = []store.SlowStatement{}
	}
	writeJSON(w, http.StatusOK, slowStatementsResource{
		Enabled: cfg.Enabled, SlowThresholdMS: cfg.SlowMS, RingSize: cfg.RingSize, Statements: list,
	})
}
