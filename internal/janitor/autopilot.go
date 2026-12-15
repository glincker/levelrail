package janitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Autopilot outcomes.
const (
	OutcomeDisabled = "disabled"
	OutcomeIdle     = "idle"
	OutcomeCooldown = "cooldown"
	OutcomeBusy     = "busy"
	OutcomeDryRun   = "dry_run"
	OutcomeRan      = "ran"
	OutcomeNothing  = "nothing_to_do"
	OutcomeFailed   = "failed"

	// AuditAutopilotRun is the audit action written once per class per run.
	AuditAutopilotRun = "disk.autopilot.run"
	// AuditAutopilotDigest is the audit action written when the weekly digest goes out.
	AuditAutopilotDigest = "disk.autopilot.digest"

	digestHistoryLimit = 200
)

// autopilotStages are the only stages the autopilot may act on. Volumes,
// containers, deploy attempts and tokens are never in this list, so a named
// volume or a data dir cannot be selected whatever the disk state is.
var autopilotStages = []Stage{StageImages, StageBuildCache}

// AutopilotSettings are the live runtime settings one tick reads.
type AutopilotSettings struct {
	Enabled bool `json:"enabled"`
	// ThresholdFreePercent is the free space below which a pass may remove anything.
	ThresholdFreePercent float64 `json:"threshold_free_percent"`
	// MaxReclaimBytes caps what one run may remove.
	MaxReclaimBytes int64         `json:"max_reclaim_bytes"`
	Cooldown        time.Duration `json:"cooldown_ns"`
	CacheMaxAge     time.Duration `json:"cache_max_age_ns"`
	// DigestEvery is the gap between digests; zero turns the digest off.
	DigestEvery time.Duration `json:"digest_every_ns"`
}

// AutopilotRunner is the janitor surface the autopilot drives. *Engine satisfies it.
type AutopilotRunner interface {
	Run(ctx context.Context, opts Options) (Report, error)
	History(ctx context.Context, limit int) ([]Report, error)
}

// AutopilotDeps are the autopilot's collaborators.
type AutopilotDeps struct {
	Runner   AutopilotRunner
	Settings func(ctx context.Context) AutopilotSettings
	// Busy reports work the autopilot must not race, such as a running build.
	Busy func() bool
	// Audit records a system audit row with a JSON detail.
	Audit func(ctx context.Context, action, detail string)
	// Notify sends text through the existing notification channels.
	Notify func(ctx context.Context, text string)
	// NodesNearFull lists nodes close to full as "name 91%", empty when none.
	NodesNearFull func(ctx context.Context) []string
	// LastDigest and MarkDigest persist when the digest last went out.
	LastDigest func(ctx context.Context) time.Time
	MarkDigest func(ctx context.Context, at time.Time)
	Now        func() time.Time
}

// Autopilot removes only the janitor's safe classes once a node crosses the disk threshold.
type Autopilot struct {
	AutopilotDeps
	mu sync.Mutex
}

// NewAutopilot builds an Autopilot.
func NewAutopilot(d AutopilotDeps) *Autopilot {
	// ref: 53c70a211bb2
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Autopilot{AutopilotDeps: d}
}

// AutopilotClass is one kind of thing the autopilot planned, removed or held.
type AutopilotClass struct {
	Kind   string `json:"kind"`
	Count  int    `json:"count"`
	Bytes  int64  `json:"bytes"`
	Reason string `json:"reason,omitempty"`
}

// AutopilotResult is one run or one preview.
type AutopilotResult struct {
	At               time.Time        `json:"at"`
	Outcome          string           `json:"outcome"`
	Reason           string           `json:"reason,omitempty"`
	DryRun           bool             `json:"dry_run"`
	FreePercent      float64          `json:"free_percent"`
	ThresholdPercent float64          `json:"threshold_free_percent"`
	CapBytes         int64            `json:"cap_bytes"`
	Planned          []AutopilotClass `json:"planned"`
	Held             []AutopilotClass `json:"held"`
	ReclaimedBytes   int64            `json:"reclaimed_bytes"`
}

// AutopilotStatus is the settings, the last real run and when the next may start.
type AutopilotStatus struct {
	Settings      AutopilotSettings `json:"settings"`
	LastRun       *time.Time        `json:"last_run,omitempty"`
	LastReclaimed int64             `json:"last_reclaimed_bytes"`
	CooldownUntil *time.Time        `json:"cooldown_until,omitempty"`
}

// Status reads the settings and the last real autopilot run from history.
func (a *Autopilot) Status(ctx context.Context) (AutopilotStatus, error) {
	st := AutopilotStatus{Settings: a.Settings(ctx)}
	last, err := a.lastRun(ctx)
	if err != nil {
		return st, err
	}
	if last != nil {
		st.LastRun, st.LastReclaimed = &last.StartedAt, last.ReclaimedBytes
		if until := last.StartedAt.Add(st.Settings.Cooldown); until.After(a.Now()) {
			st.CooldownUntil = &until
		}
	}
	return st, nil
}

func (a *Autopilot) lastRun(ctx context.Context) (*Report, error) {
	runs, err := a.Runner.History(ctx, digestHistoryLimit)
	if err != nil {
		return nil, err
	}
	for i := range runs {
		if runs[i].Trigger == TriggerAutopilot && !runs[i].DryRun {
			return &runs[i], nil
		}
	}
	return nil, nil
}

// Tick is the scheduled entry point: it does nothing while disabled, above the
// threshold, in cooldown or while a build runs.
func (a *Autopilot) Tick(ctx context.Context) AutopilotResult {
	res, _ := a.Run(ctx, false, true)
	return res
}

// Run previews with dry, otherwise removes within the cap. scheduled runs
// honour the threshold and cooldown, a manual run only needs the setting on.
func (a *Autopilot) Run(ctx context.Context, dry, scheduled bool) (AutopilotResult, error) {
	if !a.mu.TryLock() {
		return AutopilotResult{Outcome: OutcomeBusy, Reason: "another autopilot run is in progress"}, ErrBusy
	}
	defer a.mu.Unlock()
	set := a.Settings(ctx)
	res := AutopilotResult{At: a.Now(), DryRun: dry, ThresholdPercent: set.ThresholdFreePercent, CapBytes: set.MaxReclaimBytes,
		FreePercent: -1, Planned: []AutopilotClass{}, Held: []AutopilotClass{}}
	if !set.Enabled && !dry {
		res.Outcome, res.Reason = OutcomeDisabled, "the autopilot is off, enable it or use --dry-run to preview"
		return res, nil
	}
	if !set.Enabled && scheduled {
		res.Outcome, res.Reason = OutcomeDisabled, "the autopilot is off"
		return res, nil
	}
	plan, err := a.Runner.Run(ctx, Options{Trigger: TriggerAutopilot, DryRun: true, Force: true,
		Stages: autopilotStages, StrictCacheAge: set.CacheMaxAge})
	if err != nil {
		res.Outcome, res.Reason = OutcomeFailed, err.Error()
		return res, err
	}
	res.FreePercent = plan.FreePercent
	if scheduled && plan.FreePercent >= 0 && plan.FreePercent >= set.ThresholdFreePercent {
		res.Outcome, res.Reason = OutcomeIdle, fmt.Sprintf("%.0f%% free, threshold %.0f%%", plan.FreePercent, set.ThresholdFreePercent)
		return res, nil
	}
	sel, planned, held := selectWithinCap(plan, set.MaxReclaimBytes)
	res.Planned, res.Held = planned, held
	if dry {
		res.Outcome = OutcomeDryRun
		a.audit(ctx, res, "dry_run")
		return res, nil
	}
	last, lerr := a.lastRun(ctx)
	if lerr != nil {
		// Without history the cooldown cannot be proven, so a failing store must not allow a removal.
		res.Outcome, res.Reason = OutcomeFailed, "cooldown unknown, history unreadable: "+lerr.Error()
		res.Planned = []AutopilotClass{}
		return res, lerr
	}
	if last != nil && a.Now().Sub(last.StartedAt) < set.Cooldown {
		res.Outcome, res.Reason = OutcomeCooldown, "waiting for the cooldown after the last run"
		res.Planned = []AutopilotClass{}
		return res, nil
	}
	if a.Busy != nil && a.Busy() {
		res.Outcome, res.Reason = OutcomeBusy, "a build is running"
		res.Planned = []AutopilotClass{}
		return res, nil
	}
	if len(sel) == 0 {
		res.Outcome = OutcomeNothing
		a.audit(ctx, res, "none")
		return res, nil
	}
	rep, err := a.Runner.Run(ctx, Options{Trigger: TriggerAutopilot, Force: true, Items: sel, StrictCacheAge: set.CacheMaxAge,
		Actor: &Actor{Name: "disk autopilot", Kind: ActorSchedule}})
	if err != nil {
		res.Outcome, res.Reason = OutcomeFailed, err.Error()
		if errors.Is(err, ErrBusy) {
			res.Outcome = OutcomeBusy
		}
		a.audit(ctx, res, "removed")
		return res, err
	}
	res.Outcome, res.ReclaimedBytes = OutcomeRan, rep.ReclaimedBytes
	if rep.Error != "" {
		res.Outcome, res.Reason = OutcomeFailed, rep.Error
	}
	a.audit(ctx, res, "removed")
	return res, nil
}

// selectWithinCap picks the plan's would_remove items largest first until the cap is reached.
// Anything in a stage outside autopilotStages is ignored, even if a report lists it.
func selectWithinCap(plan Report, capBytes int64) (sel []ItemSelection, planned, held []AutopilotClass) {
	type cand struct {
		stage Stage
		item  Item
	}
	var cands []cand
	kept := map[Stage]*AutopilotClass{}
	for _, st := range plan.Stages {
		if !autopilotStage(st.Stage) {
			continue
		}
		for _, it := range st.Items {
			switch it.Action {
			case ActionWouldRemove:
				cands = append(cands, cand{st.Stage, it})
			case ActionKept:
				k := kept[st.Stage]
				if k == nil {
					k = &AutopilotClass{Kind: string(st.Stage), Reason: "kept by the safety rules"}
					kept[st.Stage] = k
				}
				k.Count++
				k.Bytes += it.SizeBytes
			}
		}
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].item.SizeBytes > cands[j].item.SizeBytes })
	names := map[Stage][]string{}
	agg := map[Stage]*AutopilotClass{}
	over := map[Stage]*AutopilotClass{}
	var used int64
	for _, c := range cands {
		n := itemCount(c.item)
		if capBytes <= 0 || used+c.item.SizeBytes > capBytes {
			addClass(over, c.stage, n, c.item.SizeBytes, "over the per run cap")
			continue
		}
		used += c.item.SizeBytes
		names[c.stage] = append(names[c.stage], c.item.Name)
		addClass(agg, c.stage, n, c.item.SizeBytes, "")
	}
	for _, st := range autopilotStages {
		if len(names[st]) > 0 {
			sel = append(sel, ItemSelection{Stage: st, Names: names[st]})
			planned = append(planned, *agg[st])
		}
		if c := over[st]; c != nil {
			held = append(held, *c)
		}
		if c := kept[st]; c != nil {
			held = append(held, *c)
		}
	}
	if planned == nil {
		planned = []AutopilotClass{}
	}
	if held == nil {
		held = []AutopilotClass{}
	}
	return sel, planned, held
}

func addClass(m map[Stage]*AutopilotClass, st Stage, count int, bytes int64, reason string) {
	c := m[st]
	if c == nil {
		c = &AutopilotClass{Kind: string(st), Reason: reason}
		m[st] = c
	}
	c.Count += count
	c.Bytes += bytes
}

func autopilotStage(s Stage) bool {
	for _, k := range autopilotStages {
		if k == s {
			return true
		}
	}
	return false
}

// itemCount reads "up to N cache records" aggregates, any other item is one thing.
func itemCount(it Item) int {
	var n int
	if _, err := fmt.Sscanf(it.Name, "up to %d cache records", &n); err == nil && n > 0 {
		return n
	}
	return 1
}

// audit writes one row per class with kind, count, bytes and the run's real
// outcome, never a name. A run with no class still writes one row.
func (a *Autopilot) audit(ctx context.Context, res AutopilotResult, mode string) {
	if a.Audit == nil {
		return
	}
	classes := res.Planned
	if len(classes) == 0 {
		classes = []AutopilotClass{{Kind: "none"}}
	}
	for _, c := range classes {
		body, err := json.Marshal(map[string]any{"mode": mode, "outcome": res.Outcome, "kind": c.Kind, "count": c.Count,
			"bytes": c.Bytes, "reclaimed_bytes": res.ReclaimedBytes})
		if err != nil {
			continue
		}
		a.Audit(ctx, AuditAutopilotRun, string(body))
	}
}

// Digest builds the weekly text from history, a fresh preview and the near-full nodes.
func (a *Autopilot) Digest(ctx context.Context) (string, error) {
	set := a.Settings(ctx)
	runs, err := a.Runner.History(ctx, digestHistoryLimit)
	if err != nil {
		return "", err
	}
	since := a.Now().Add(-set.DigestEvery)
	var total int64
	var n int
	var first, last *Report
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		if r.Trigger != TriggerAutopilot || r.DryRun || r.StartedAt.Before(since) {
			continue
		}
		n++
		total += r.ReclaimedBytes
		if first == nil {
			first = &runs[i]
		}
		last = &runs[i]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Disk autopilot digest\nReclaimed %s in %d run(s).\n", humanMB(total), n)
	if first != nil && last != nil && first.FreePercent >= 0 && last.FreePercent >= 0 {
		fmt.Fprintf(&b, "Free space at the first and last run: %.0f%% then %.0f%%.\n", first.FreePercent, last.FreePercent)
	}
	if prev, perr := a.Run(ctx, true, false); perr == nil {
		if prev.FreePercent >= 0 {
			fmt.Fprintf(&b, "Free space now: %.0f%% (threshold %.0f%%).\n", prev.FreePercent, set.ThresholdFreePercent)
		}
		for _, h := range prev.Held {
			fmt.Fprintf(&b, "Still held: %d %s item(s), %s (%s).\n", h.Count, h.Kind, humanMB(h.Bytes), h.Reason)
		}
	}
	if a.NodesNearFull != nil {
		if near := a.NodesNearFull(ctx); len(near) > 0 {
			fmt.Fprintf(&b, "Nodes close to full: %s.\n", strings.Join(near, ", "))
		}
	}
	return b.String(), nil
}

// DigestTick sends the digest when the autopilot is on and the interval has passed.
func (a *Autopilot) DigestTick(ctx context.Context) bool {
	set := a.Settings(ctx)
	if !set.Enabled || set.DigestEvery <= 0 || a.Notify == nil || a.LastDigest == nil || a.MarkDigest == nil {
		return false
	}
	now := a.Now()
	if last := a.LastDigest(ctx); !last.IsZero() && now.Sub(last) < set.DigestEvery {
		return false
	}
	text, err := a.Digest(ctx)
	if err != nil {
		return false
	}
	a.Notify(ctx, text)
	a.MarkDigest(ctx, now)
	if a.Audit != nil {
		a.Audit(ctx, AuditAutopilotDigest, `{"sent":true}`)
	}
	return true
}

func humanMB(b int64) string {
	return fmt.Sprintf("%.1f MB", float64(b)/(1<<20))
}
