package janitor

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const noPressure = "free space is above the budget"

func skipped(s Stage, reason string) StageResult {
	return StageResult{Stage: s, Status: StatusSkipped, Reason: reason, Items: []Item{}}
}

func failed(s Stage, err error) StageResult {
	return StageResult{Stage: s, Status: StatusFailed, Error: err.Error(), Items: []Item{}}
}

func u64(v uint64) int64 {
	const maxInt64 = 1<<63 - 1
	if v > maxInt64 {
		return maxInt64
	}
	return int64(v)
}

// containers removes stopped containers no desired state still owns.
func (e *Engine) containers(ctx context.Context, dry, pressure bool) StageResult {
	if !pressure {
		return skipped(StageContainers, noPressure)
	}
	if dry {
		planner, ok := e.Docker.(containerPlanner)
		if !ok {
			return skipped(StageContainers, "this daemon cannot preview container removal")
		}
		keep, err := e.DesiredContainers(ctx)
		if err != nil {
			return failed(StageContainers, err)
		}
		plan, err := planner.PlanContainerPrune(ctx, keep)
		if err != nil {
			return failed(StageContainers, err)
		}
		res := StageResult{Stage: StageContainers, Status: StatusRan, Items: []Item{}}
		for _, pc := range plan {
			res.Items = append(res.Items, Item{Name: pc.Name, SizeBytes: pc.SizeBytes, Action: ActionWouldRemove})
		}
		return res
	}
	keep, err := e.DesiredContainers(ctx)
	if err != nil {
		return failed(StageContainers, err)
	}
	pr, err := e.Docker.PruneContainers(ctx, keep)
	res := StageResult{Stage: StageContainers, Status: StatusRan, ReclaimedBytes: u64(pr.ReclaimedBytes), Items: []Item{}}
	for _, n := range pr.Removed {
		res.Items = append(res.Items, Item{Name: n, Action: ActionRemoved})
	}
	if err != nil {
		res.Status, res.Error = StatusFailed, err.Error()
	}
	return res
}

// images removes dangling images only. Tagged images, which include every
// rollback target, are never candidates.
func (e *Engine) images(ctx context.Context, p Policy, dry, pressure bool) StageResult {
	if !pressure {
		return skipped(StageImages, noPressure)
	}
	var protected []string
	if e.ProtectedImages != nil {
		var err error
		// An unreadable list fails the stage rather than risk removing a needed image.
		if protected, err = e.ProtectedImages(ctx); err != nil {
			return failed(StageImages, err)
		}
	}
	if dry || len(p.KeepImages) > 0 || len(protected) > 0 {
		recs, err := e.Docker.ListAllImages(ctx)
		if err != nil {
			return failed(StageImages, err)
		}
		res := StageResult{Stage: StageImages, Status: StatusRan, Items: []Item{}}
		rm, canRemove := e.Docker.(imageRemover)
		if !dry && !canRemove {
			return skipped(StageImages, "keeping images needs per image removal, which this runtime lacks")
		}
		var other skippedTotal
		for _, r := range recs {
			if len(r.Tags) != 0 || r.Containers > 0 {
				continue
			}
			if !r.Owned() {
				other.add(r.SizeBytes)
				continue
			}
			if p.imageKept(r.Tags, r.RepoDigests, r.ID) {
				res.Items = append(res.Items, Item{Name: shortID(r.ID), Detail: "matches keep_images", SizeBytes: r.SizeBytes, Action: ActionKept})
				continue
			}
			if r.MatchesRef(protected) {
				res.Items = append(res.Items, Item{Name: shortID(r.ID), Detail: "image of a stopped or sleeping app", SizeBytes: r.SizeBytes, Action: ActionKept})
				continue
			}
			if dry {
				res.Items = append(res.Items, Item{Name: shortID(r.ID), SizeBytes: r.SizeBytes, Action: ActionWouldRemove})
				continue
			}
			// Non-forced removal: the daemon refuses an image a container uses.
			if err := rm.RemoveImage(ctx, r.ID); err != nil {
				res.Items = append(res.Items, Item{Name: shortID(r.ID), Detail: err.Error(), SizeBytes: r.SizeBytes, Action: ActionKept})
				continue
			}
			res.ReclaimedBytes += r.SizeBytes
			res.Items = append(res.Items, Item{Name: shortID(r.ID), SizeBytes: r.SizeBytes, Action: ActionRemoved})
		}
		res.Items = other.appendTo(res.Items, "%d other images")
		return res
	}
	pr, err := e.Docker.PruneDanglingImages(ctx)
	if err != nil {
		return failed(StageImages, err)
	}
	res := StageResult{Stage: StageImages, Status: StatusRan, ReclaimedBytes: u64(pr.ReclaimedBytes), Items: []Item{}}
	for _, n := range pr.Removed {
		res.Items = append(res.Items, Item{Name: shortID(n), Action: ActionRemoved})
	}
	// Reporting only: a failed listing must not turn a finished prune into a failure.
	if recs, err := e.Docker.ListAllImages(ctx); err == nil {
		var other skippedTotal
		for _, r := range recs {
			if len(r.Tags) == 0 && r.Containers <= 0 && !r.Owned() {
				other.add(r.SizeBytes)
			}
		}
		res.Items = other.appendTo(res.Items, "%d other images")
	}
	return res
}

const skippedForeign = "skipped: belongs to another tool or has no Levelrail label"

// skippedTotal sums what cleanup left alone, reported as one kept row.
type skippedTotal struct {
	count int
	bytes int64
}

func (s *skippedTotal) add(size int64) {
	s.count++
	s.bytes += max(size, 0)
}

func (s skippedTotal) appendTo(items []Item, nameFormat string) []Item {
	if s.count == 0 {
		return items
	}
	return append(items, Item{Name: fmt.Sprintf(nameFormat, s.count), Detail: skippedForeign, Count: s.count, SizeBytes: s.bytes, Action: ActionKept})
}

func shortID(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// buildCache always trims idle records past the age limit, and trims every
// idle record when space is short or the cache is over its budget.
func (e *Engine) buildCache(ctx context.Context, p Policy, dry, pressure bool, now time.Time) StageResult {
	recs, err := e.Docker.BuildCacheRecords(ctx)
	if err != nil {
		return failed(StageBuildCache, err)
	}
	var total int64
	for _, r := range recs {
		// Other engines have their own storage, so their bytes never count against the BuildKit budget.
		if r.Engine == "" {
			total += r.SizeBytes
		}
	}
	age := time.Duration(p.BuildCacheMaxAgeHours) * time.Hour
	reason := "idle past the age limit"
	if !p.strictCacheAge && (pressure || (p.BuildCacheBudgetMB > 0 && total > p.BuildCacheBudgetMB<<20)) {
		age = time.Hour
		reason = "cache over budget or disk short"
	}
	res := StageResult{Stage: StageBuildCache, Status: StatusRan, Reason: reason, Items: []Item{}}
	plan, shared := splitSharedRecords(docker.PlanBuildCachePrune(recs, age, now))
	plan = dropRecordsKeptChildrenNeed(recs, plan)
	// The daemon prune skips shared records, so they are reported, never counted.
	for _, r := range shared {
		res.Items = append(res.Items, Item{Name: "cache record " + r.ID, SizeBytes: r.SizeBytes, Action: ActionKept,
			Detail: "shared with another cache record, the daemon will not prune it"})
	}
	if dry {
		var sum int64
		for _, r := range plan {
			sum += r.SizeBytes
		}
		if len(plan) > 0 {
			res.Items = append(res.Items, Item{Name: fmt.Sprintf("up to %d cache records", len(plan)), SizeBytes: sum, Action: ActionWouldRemove})
		}
		return res
	}
	if len(plan) == 0 {
		return res
	}
	pr, err := e.Docker.PruneBuildCacheOlderThan(ctx, age)
	if err != nil {
		return failed(StageBuildCache, err)
	}
	res.ReclaimedBytes = u64(pr.ReclaimedBytes)
	if len(pr.Removed) > 0 {
		res.Items = append(res.Items, Item{Name: fmt.Sprintf("%d cache records", len(pr.Removed)), SizeBytes: res.ReclaimedBytes, Action: ActionRemoved})
	}
	return res
}

// volumes quarantines orphaned named volumes, then deletes one only after the
// quarantine ended and the operator opted in. Database volumes and anything
// still mounted are never touched.
func (e *Engine) volumes(ctx context.Context, p Policy, dry, pressure bool, now time.Time) StageResult {
	res := StageResult{Stage: StageVolumes, Status: StatusRan, Items: []Item{}}
	if e.OrphanVolumes == nil {
		return skipped(StageVolumes, "volume management is not configured")
	}
	orphans, err := e.OrphanVolumes(ctx)
	if err != nil {
		return failed(StageVolumes, err)
	}
	held, err := e.Store.ListJanitorQuarantine(ctx, volumeKind)
	if err != nil {
		return failed(StageVolumes, err)
	}
	since := make(map[string]time.Time, len(held))
	for _, q := range held {
		since[q.Name] = q.FirstSeen
	}
	current := make(map[string]bool, len(orphans))
	quarantine := time.Duration(p.VolumeQuarantineDays) * 24 * time.Hour
	removals := 0
	sort.Slice(orphans, func(i, j int) bool { return orphans[i].Name < orphans[j].Name })
	for _, v := range orphans {
		current[v.Name] = true
		size := v.SizeBytes
		if v.Mounted {
			continue
		}
		if prot, why := volumeProtected(v.Name); prot {
			res.Items = append(res.Items, Item{Name: v.Name, Detail: why, SizeBytes: size, Action: ActionKept})
			continue
		}
		if p.volumeKept(v.Name) {
			// Forgetting the hold restarts the grace period if the pattern is later removed.
			if !dry {
				if err := e.Store.DeleteJanitorQuarantine(ctx, volumeKind, v.Name); err != nil {
					return failed(StageVolumes, err)
				}
			}
			res.Items = append(res.Items, Item{Name: v.Name, Detail: "matches keep_volumes", SizeBytes: size, Action: ActionKept})
			continue
		}
		first, quarantined := since[v.Name]
		switch {
		case !quarantined:
			act := ActionWouldQuarantine
			if !dry {
				if err := e.Store.UpsertJanitorQuarantine(ctx, store.JanitorQuarantine{Kind: volumeKind, Name: v.Name, SizeBytes: size, FirstSeen: now}); err != nil {
					return failed(StageVolumes, err)
				}
				act = ActionQuarantined
			}
			res.Items = append(res.Items, Item{Name: v.Name, Detail: fmt.Sprintf("held for %d days before it may be deleted", p.VolumeQuarantineDays), SizeBytes: size, Action: act})
		case now.Sub(first) < quarantine:
			left := quarantine - now.Sub(first)
			res.Items = append(res.Items, Item{Name: v.Name, Detail: fmt.Sprintf("quarantined, %d days left", int(left.Hours()/24)+1), SizeBytes: size, Action: ActionKept})
		case !p.DeleteOrphanVolumes:
			res.Items = append(res.Items, Item{Name: v.Name, Detail: "quarantine over, automatic deletion is off", SizeBytes: size, Action: ActionKept})
		case removals >= maxVolumeRemovalsPerRun:
			res.Items = append(res.Items, Item{Name: v.Name, Detail: "deferred to the next pass", SizeBytes: size, Action: ActionKept})
		case dry:
			removals++
			res.Items = append(res.Items, Item{Name: v.Name, SizeBytes: size, Action: ActionWouldRemove})
		default:
			removals++
			if err := e.RemoveVolume(ctx, v.Name); err != nil {
				res.Status, res.Error = StatusFailed, err.Error()
				continue
			}
			_ = e.Store.DeleteJanitorQuarantine(ctx, volumeKind, v.Name)
			if size > 0 {
				res.ReclaimedBytes += size
			}
			res.Items = append(res.Items, Item{Name: v.Name, SizeBytes: size, Action: ActionRemoved})
		}
	}
	if !dry {
		for _, q := range held {
			if !current[q.Name] {
				_ = e.Store.DeleteJanitorQuarantine(ctx, volumeKind, q.Name)
			}
		}
	}
	if lister, ok := e.Docker.(anonymousVolumeLister); ok && (dry || !pressure) {
		// Dangling anonymous volumes (left by image VOLUME directives when a
		// container is recreated) are listed on a dry run and removed only
		// when the operator enabled volume deletion; named volumes never.
		dangling, err := lister.ListDanglingAnonymousVolumes(ctx)
		if err != nil {
			res.Status, res.Error = StatusFailed, err.Error()
		} else if len(dangling) > 0 {
			var total int64
			for _, v := range dangling {
				total += max(v.SizeBytes, 0)
			}
			item := Item{Name: fmt.Sprintf("%d anonymous volumes", len(dangling)), SizeBytes: total, Action: ActionKept,
				Detail: "unused volumes from image VOLUME directives; deletion is off"}
			switch {
			case p.DeleteOrphanVolumes && e.anonymousKept(ctx, p):
				item.Detail = "a volume matches keep_volumes, so none is pruned"
			case dry && p.DeleteOrphanVolumes:
				names := make([]string, len(dangling))
				for i, v := range dangling {
					names[i] = shortID(v.Name)
				}
				item.Action, item.Detail = ActionWouldRemove, "unused volumes from image VOLUME directives: "+strings.Join(names, ", ")
			case dry:
				// Same outcome as a real run: with deletion off nothing is removed, so nothing is promised.
			case p.DeleteOrphanVolumes:
				pr, perr := e.Docker.PruneAnonymousVolumes(ctx)
				if perr != nil {
					res.Status, res.Error = StatusFailed, perr.Error()
				}
				res.ReclaimedBytes += u64(pr.ReclaimedBytes)
				item = Item{Name: fmt.Sprintf("%d anonymous volumes", len(pr.Removed)), SizeBytes: u64(pr.ReclaimedBytes), Action: ActionRemoved}
			}
			res.Items = append(res.Items, item)
		}
	}
	if lister, ok := e.Docker.(unownedVolumeLister); ok {
		unowned, err := lister.ListUnownedAnonymousVolumes(ctx)
		if err != nil {
			res.Status, res.Error = StatusFailed, err.Error()
		}
		var other skippedTotal
		for _, v := range unowned {
			other.add(v.SizeBytes)
		}
		res.Items = other.appendTo(res.Items, "%d anonymous volumes of unknown owner")
	}
	if pressure && !dry && !p.DeleteOrphanVolumes {
		// Anonymous volumes can hold real data, so pressure never overrides the opt-in.
		res.Items = append(res.Items, Item{Name: "anonymous volumes", Action: ActionKept,
			Detail: "skipped: volume deletion is off in the janitor policy"})
	}
	if pressure && !dry && p.DeleteOrphanVolumes && !e.anonymousKept(ctx, p) {
		pr, err := e.Docker.PruneAnonymousVolumes(ctx)
		if err != nil {
			res.Status, res.Error = StatusFailed, err.Error()
		} else if len(pr.Removed) > 0 {
			res.ReclaimedBytes += u64(pr.ReclaimedBytes)
			res.Items = append(res.Items, Item{Name: fmt.Sprintf("%d anonymous volumes", len(pr.Removed)), SizeBytes: u64(pr.ReclaimedBytes), Action: ActionRemoved})
		}
	}
	return res
}

// attempts deletes old finished deploy attempts that never succeeded. Each
// app's newest attempts, succeeded attempts and pinned rollback targets stay.
func (e *Engine) attempts(ctx context.Context, p Policy, dry bool, now time.Time) StageResult {
	cutoff := now.Add(-time.Duration(p.AttemptRetentionDays) * 24 * time.Hour)
	list, err := e.Store.ListPrunableDeployAttempts(ctx, cutoff, p.AttemptKeepPerApp, maxAttemptsPerPass)
	if err != nil {
		return failed(StageAttempts, err)
	}
	res := StageResult{Stage: StageAttempts, Status: StatusRan, Items: []Item{}}
	if len(list) == 0 {
		return res
	}
	perApp := map[string]int{}
	ids := make([]string, 0, len(list))
	for _, a := range list {
		perApp[a.ServiceName]++
		ids = append(ids, a.ID)
	}
	act := ActionWouldRemove
	if !dry {
		if err := e.Store.DeleteDeployAttempts(ctx, ids); err != nil {
			return failed(StageAttempts, err)
		}
		act = ActionRemoved
	}
	names := make([]string, 0, len(perApp))
	for n := range perApp {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		res.Items = append(res.Items, Item{Name: n, Detail: fmt.Sprintf("%d old failed or superseded attempts", perApp[n]), Count: perApp[n], Action: act})
	}
	return res
}

// containerPlanner lists the containers a real prune would remove.
type containerPlanner interface {
	PlanContainerPrune(ctx context.Context, keep []string) ([]docker.PlannedContainer, error)
}

func splitSharedRecords(plan []docker.BuildCacheRecord) (removable, shared []docker.BuildCacheRecord) {
	for _, r := range plan {
		if r.Shared {
			shared = append(shared, r)
		} else {
			removable = append(removable, r)
		}
	}
	return removable, shared
}

// dropRecordsKeptChildrenNeed removes from the plan every record a kept record
// builds on, repeatedly, because the daemon never prunes a parent of a kept child.
func dropRecordsKeptChildrenNeed(all, plan []docker.BuildCacheRecord) []docker.BuildCacheRecord {
	inPlan := make(map[string]bool, len(plan))
	for _, r := range plan {
		inPlan[r.ID] = true
	}
	for changed := true; changed; {
		changed = false
		for _, r := range all {
			if inPlan[r.ID] {
				continue
			}
			for _, par := range r.Parents {
				if inPlan[par] {
					delete(inPlan, par)
					changed = true
				}
			}
		}
	}
	out := make([]docker.BuildCacheRecord, 0, len(plan))
	for _, r := range plan {
		if inPlan[r.ID] {
			out = append(out, r)
		}
	}
	return out
}

// anonymousVolumeLister is the optional read-only listing a local daemon offers.
type anonymousVolumeLister interface {
	ListDanglingAnonymousVolumes(ctx context.Context) ([]docker.AnonymousVolume, error)
}

// unownedVolumeLister lists the unused volumes cleanup will not claim.
type unownedVolumeLister interface {
	ListUnownedAnonymousVolumes(ctx context.Context) ([]docker.AnonymousVolume, error)
}

// anonymousKept reports that the bulk anonymous prune could take a kept volume. It cannot
// skip single volumes, so it holds back when one matches or the names cannot be listed.
func (e *Engine) anonymousKept(ctx context.Context, p Policy) bool {
	if len(p.KeepVolumes) == 0 {
		return false
	}
	lister, ok := e.Docker.(anonymousVolumeLister)
	if !ok {
		return true
	}
	dangling, err := lister.ListDanglingAnonymousVolumes(ctx)
	if err != nil {
		return true
	}
	return slices.ContainsFunc(dangling, func(v docker.AnonymousVolume) bool { return p.volumeKept(v.Name) })
}
