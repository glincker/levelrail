package janitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/ids"
)

// Item actions a stage reports.
const (
	ActionRemoved           = "removed"
	ActionWouldRemove       = "would_remove"
	ActionQuarantined       = "quarantined"
	ActionWouldQuarantine   = "would_quarantine"
	ActionKept              = "kept"
	StatusRan               = "ran"
	StatusSkipped           = "skipped"
	StatusFailed            = "failed"
	TriggerScheduled        = "scheduled"
	TriggerManual           = "manual"
	TriggerDiskFix          = "disk_fix"
	TriggerNodeGuardrail    = "node_guardrail"
	TriggerAutoReclaim      = "auto_reclaim"
	TriggerAutopilot        = "autopilot"
	historyKeep             = 200
	maxAttemptsPerPass      = 500
	maxVolumeRemovalsPerRun = 5
	volumeKind              = "volume"
	// AuditTokensCleanup is the audit action written once per token cleanup run.
	AuditTokensCleanup = "tokens.cleanup"
)

// ErrBusy means another pass is already running.
var ErrBusy = errors.New("janitor: a cleanup pass is already running")

// Item is one thing a stage removed, would remove, or deliberately kept.
type Item struct {
	Name      string `json:"name"`
	Detail    string `json:"detail,omitempty"`
	SizeBytes int64  `json:"size_bytes"`
	// Count is how many rows the item covers, for stages that remove rows rather than bytes.
	Count  int    `json:"count,omitempty"`
	Action string `json:"action"`
}

// StageResult is what one stage did in a pass.
type StageResult struct {
	Stage          Stage  `json:"stage"`
	Status         string `json:"status"`
	Reason         string `json:"reason,omitempty"`
	Items          []Item `json:"items"`
	ReclaimedBytes int64  `json:"reclaimed_bytes"`
	Error          string `json:"error,omitempty"`
}

// Report is one pass.
type Report struct {
	ID             string        `json:"id"`
	StartedAt      time.Time     `json:"started_at"`
	Trigger        string        `json:"trigger"`
	DryRun         bool          `json:"dry_run"`
	FreePercent    float64       `json:"free_percent"`
	Pressure       bool          `json:"pressure"`
	Stages         []StageResult `json:"stages"`
	ReclaimedBytes int64         `json:"reclaimed_bytes"`
	Error          string        `json:"error,omitempty"`
	// Actor is who started the pass; absent on runs recorded before it was tracked.
	Actor *Actor `json:"actor,omitempty"`
	// Ignored lists allowlist entries the pass did not act on.
	Ignored []IgnoredItem `json:"ignored_items,omitempty"`
}

// Docker is the daemon surface a pass uses. *docker.Client satisfies it.
type Docker interface {
	DiskUsage(ctx context.Context) (docker.DiskUsage, error)
	ListAllImages(ctx context.Context) ([]docker.ImageRecord, error)
	PruneContainers(ctx context.Context, keep []string) (docker.PruneContainersResult, error)
	PruneDanglingImages(ctx context.Context) (docker.PruneImagesResult, error)
	PruneAnonymousVolumes(ctx context.Context) (docker.PruneVolumesResult, error)
	BuildCacheRecords(ctx context.Context) ([]docker.BuildCacheRecord, error)
	PruneBuildCacheOlderThan(ctx context.Context, olderThan time.Duration) (docker.PruneBuildCacheResult, error)
}

// Store is the persistence a pass needs. *store.DB satisfies it.
type Store interface {
	PolicyStore
	InsertJanitorRun(ctx context.Context, r store.JanitorRun, keep int) error
	ListJanitorRuns(ctx context.Context, limit int) ([]store.JanitorRun, error)
	UpsertJanitorQuarantine(ctx context.Context, q store.JanitorQuarantine) error
	ListJanitorQuarantine(ctx context.Context, kind string) ([]store.JanitorQuarantine, error)
	DeleteJanitorQuarantine(ctx context.Context, kind, name string) error
	ListPrunableDeployAttempts(ctx context.Context, cutoff time.Time, keep, limit int) ([]store.PrunableAttempt, error)
	DeleteDeployAttempts(ctx context.Context, ids []string) error
	TokenPurger
}

// Deps are the engine's collaborators.
type Deps struct {
	Store  Store
	Docker Docker
	// DiskFree reports free and total bytes of the volume Docker data lives on.
	DiskFree func(ctx context.Context) (free, total int64, err error)
	// DesiredContainers lists container names the reconciler still wants, which a prune must keep.
	DesiredContainers func(ctx context.Context) ([]string, error)
	// Held says why containers, images and volumes must stay for now, empty when they may go. nil never holds.
	Held func(ctx context.Context) string
	// ProtectedImages lists image refs of stopped apps, which must survive so a wake needs no pull.
	ProtectedImages func(ctx context.Context) ([]string, error)
	// OrphanVolumes lists named volumes no desired state or container references.
	OrphanVolumes func(ctx context.Context) ([]docker.NamedVolume, error)
	RemoveVolume  func(ctx context.Context, name string) error
	// TokenWindows reads the live token retention settings; nil skips the tokens stage.
	TokenWindows func(ctx context.Context) TokenWindows
	// TokenBatch and TokenMaxBatches bound one pass; zero uses the defaults.
	TokenBatch, TokenMaxBatches int
	// Audit records a system audit row with a JSON detail.
	Audit  func(ctx context.Context, action, detail string)
	Logger *slog.Logger
	Now    func() time.Time
}

// heldStages remove things a restored database may not know. The others only trim caches and known rows.
var heldStages = map[Stage]bool{StageContainers: true, StageImages: true, StageVolumes: true}

// Engine runs cleanup passes one at a time.
type Engine struct {
	Deps
	mu      sync.Mutex
	lastRun time.Time
}

// New builds an Engine.
func New(d Deps) *Engine {
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Engine{Deps: d}
}

// Options say how one pass runs.
type Options struct {
	Trigger string
	DryRun  bool
	// Force runs the size-driven stages even when free space is above budget.
	Force bool
	// Stages limits the pass to these stages; empty runs every stage the policy enables.
	Stages []Stage
	// Items, when set, limits the pass to the listed items; it replaces Stages.
	Items []ItemSelection
	// StrictCacheAge keeps the build cache age limit even under disk pressure.
	StrictCacheAge time.Duration
	Actor          *Actor
}

func newID() string {
	return ids.MustHex(8)
}

// Run executes one pass under the saved policy and records it in history.
func (e *Engine) Run(ctx context.Context, opts Options) (Report, error) {
	if !e.mu.TryLock() {
		return Report{}, ErrBusy
	}
	defer e.mu.Unlock()

	policy, err := LoadPolicy(ctx, e.Store)
	if err != nil {
		return Report{}, err
	}
	now := e.Now()
	rep := Report{ID: newID(), StartedAt: now, Trigger: opts.Trigger, DryRun: opts.DryRun, FreePercent: -1, Stages: []StageResult{}}
	if free, total, derr := e.DiskFree(ctx); derr == nil && total > 0 {
		rep.FreePercent = float64(free) * 100 / float64(total)
		rep.Pressure = rep.FreePercent < policy.DiskFreeBudgetPercent
	}
	pressure := rep.Pressure || opts.Force
	if opts.StrictCacheAge > 0 {
		policy.BuildCacheMaxAgeHours = int((opts.StrictCacheAge + time.Hour - 1) / time.Hour)
		policy.strictCacheAge = true
	}
	rep.Actor = opts.Actor
	if rep.Actor == nil && opts.Trigger == TriggerScheduled {
		rep.Actor = &Actor{Name: "scheduler", Kind: ActorSchedule}
	}

	eng, volPressure := e, pressure
	var sc *scope
	if len(opts.Items) > 0 {
		sc = newScope(opts.Items)
		eng, volPressure = sc.engine(e), false
	}
	held := ""
	if e.Held != nil {
		held = e.Held(ctx)
	}
	steps := []struct {
		stage Stage
		run   func() StageResult
	}{
		{StageContainers, func() StageResult { return eng.containers(ctx, opts.DryRun, pressure) }},
		{StageImages, func() StageResult { return eng.images(ctx, policy, opts.DryRun, pressure) }},
		{StageBuildCache, func() StageResult { return eng.buildCache(ctx, policy, opts.DryRun, pressure, now) }},
		{StageVolumes, func() StageResult { return eng.volumes(ctx, policy, opts.DryRun, volPressure, now) }},
		{StageAttempts, func() StageResult { return eng.attempts(ctx, policy, opts.DryRun, now) }},
		{StageTokens, func() StageResult { return eng.tokens(ctx, opts.DryRun, opts.Trigger, now) }},
	}
	for _, s := range steps {
		switch {
		case sc != nil:
			if !sc.has(s.stage) {
				continue
			}
		case len(opts.Stages) > 0:
			if !slices.Contains(opts.Stages, s.stage) {
				continue
			}
		case !policy.stageOn(s.stage):
			rep.Stages = append(rep.Stages, StageResult{Stage: s.stage, Status: StatusSkipped, Reason: "disabled in policy", Items: []Item{}})
			continue
		}
		var res StageResult
		if held != "" && heldStages[s.stage] {
			res = skipped(s.stage, held)
		} else {
			res = s.run()
		}
		if res.Status == StatusSkipped && res.Reason == noPressure && rep.FreePercent >= 0 {
			// Say the real numbers so 38% free never reads as disk pressure.
			res.Reason = fmt.Sprintf("%s: %.0f%% free, budget %.0f%%", noPressure, rep.FreePercent, policy.DiskFreeBudgetPercent)
		}
		if res.Items == nil {
			res.Items = []Item{}
		}
		if sc != nil {
			sc.finish(s.stage, res)
		}
		rep.ReclaimedBytes += res.ReclaimedBytes
		if res.Error != "" && rep.Error == "" {
			rep.Error = string(res.Stage) + ": " + res.Error
		}
		rep.Stages = append(rep.Stages, res)
	}
	if sc != nil {
		rep.Ignored = sc.ignored
	}
	// A preview must not push the next scheduled pass back.
	if !opts.DryRun || opts.Trigger == TriggerScheduled {
		e.lastRun = now
	}
	e.record(ctx, rep)
	return rep, nil
}

func (e *Engine) record(ctx context.Context, rep Report) {
	if rep.DryRun || (rep.Trigger == TriggerScheduled && rep.Error == "" && !hasItems(rep)) {
		return
	}
	body, err := json.Marshal(rep.Stages)
	if err != nil {
		e.Logger.Error("janitor: encode run", slog.String("run_id", rep.ID), slog.String("error", err.Error()))
		return
	}
	run := store.JanitorRun{ID: rep.ID, StartedAt: rep.StartedAt, Trigger: rep.Trigger, DryRun: rep.DryRun,
		ReclaimedBytes: rep.ReclaimedBytes, FreePercent: rep.FreePercent, Body: string(body), Error: rep.Error}
	if rep.Actor != nil {
		run.ActorName, run.ActorKind = rep.Actor.Name, rep.Actor.Kind
	}
	if err := e.Store.InsertJanitorRun(ctx, run, historyKeep); err != nil {
		e.Logger.Error("janitor: record run", slog.String("run_id", rep.ID), slog.String("error", err.Error()))
	}
}

func hasItems(rep Report) bool {
	for _, s := range rep.Stages {
		for _, it := range s.Items {
			if it.Action != ActionKept {
				return true
			}
		}
	}
	return false
}

// Due reports whether a scheduled pass should run now.
func (e *Engine) Due(p Policy) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.lastRun.IsZero() || e.Now().Sub(e.lastRun) >= time.Duration(p.IntervalMinutes)*time.Minute
}

// History returns the newest runs.
func (e *Engine) History(ctx context.Context, limit int) ([]Report, error) {
	runs, err := e.Store.ListJanitorRuns(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("janitor: history: %w", err)
	}
	out := make([]Report, 0, len(runs))
	for _, r := range runs {
		rep := Report{ID: r.ID, StartedAt: r.StartedAt, Trigger: r.Trigger, DryRun: r.DryRun,
			FreePercent: r.FreePercent, ReclaimedBytes: r.ReclaimedBytes, Error: r.Error, Stages: []StageResult{}}
		if r.ActorKind != "" {
			rep.Actor = &Actor{Name: r.ActorName, Kind: r.ActorKind}
		}
		if err := json.Unmarshal([]byte(r.Body), &rep.Stages); err != nil {
			e.Logger.Warn("janitor: decode stored run", slog.String("run_id", r.ID), slog.String("error", err.Error()))
		}
		out = append(out, rep)
	}
	return out, nil
}
