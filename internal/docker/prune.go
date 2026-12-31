package docker

import (
	"context"
	"fmt"
	"strings"

	"github.com/moby/moby/api/types/build"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/volume"
	dockerclient "github.com/moby/moby/client"

	"github.com/glincker/levelrail/internal/lazyre"
)

// This file adds manual maintenance operations (disk usage reporting
// and cleanup) on top of the Docker Engine API's own storage accounting
// and prune endpoints. It is deliberately conservative: this platform.

// DiskUsage is Docker's own storage accounting: space claimed by
// images, containers, volumes, and BuildKit's build cache (BuildKit
// runs embedded inside this daemon, see internal/build/client.go's own
// doc comment, so this daemon's build-cache accounting is the real
// number for this project's own builds too, not an unrelated cache).
//
// This is a materially different number from GET /api/v1/system/status's
// existing DataDirTotalBytes/DataDirFreeBytes fields: those measure the
// control plane's own APP_DATA_DIR (app source checkouts, telemetry
// storage, the SQLite file), a plain host filesystem path with no
// relationship to where Docker itself stores image layers, container
// writable layers, or named volumes (typically under Docker's own
// data-root, e.g. /var/lib/docker). An operator whose data dir looks
// healthy can still be moments from a full disk because of accumulated
// Docker state, which is exactly the gap this reports.
type DiskUsage struct {
	ImagesTotalBytes int64
	// ImagesReclaimableBytes follows Docker's own `docker system df`
	// methodology (unused = zero containers reference the image,
	// tagged or not), so an operator sees the same number the docker
	// CLI would show them directly on this host. It is deliberately a
	// bigger number than what PruneDanglingImages actually frees: that
	// call only ever removes the dangling (untagged) subset, on
	// purpose, see PruneDanglingImages' own doc comment for why a
	// tagged-but-currently-unused image is a real rollback target this
	// project has an explicit design rule to protect.
	ImagesReclaimableBytes int64

	ContainersTotalBytes int64
	// ContainersReclaimableBytes sums the writable-layer size (SizeRw,
	// not SizeRootFs, which would double-count shared image layers) of
	// every non-running container, matching what PruneContainers is
	// eligible to remove before its own additional "currently desired"
	// exclusion is applied.
	ContainersReclaimableBytes int64

	VolumesTotalBytes int64
	// VolumesReclaimableBytes sums every volume Docker itself reports
	// as unreferenced by any container (RefCount == 0), a bigger set
	// than PruneAnonymousVolumes actually touches: that call only
	// removes the anonymous subset, never a named volume regardless of
	// use, because a volume that looks unused can be one mid-recreate
	// during a database engine version bump, see
	// PruneAnonymousVolumes' own doc comment.
	VolumesReclaimableBytes int64

	BuildCacheTotalBytes int64
	// BuildCacheReclaimableBytes sums every build cache record not
	// currently InUse, matching what PruneBuildCache removes.
	BuildCacheReclaimableBytes int64
}

// DiskUsage reports Docker's own storage accounting via GET /system/df,
// aggregated into the four categories the General settings page shows.
// See the DiskUsage type's own doc comment for why this is a different
// number from the control plane's own DataDir usage.
func (c *Client) DiskUsage(ctx context.Context) (DiskUsage, error) {
	du, err := c.cli.DiskUsage(ctx, dockerclient.DiskUsageOptions{Verbose: true})
	if err != nil {
		return DiskUsage{}, fmt.Errorf("docker: disk usage: %w", err)
	}
	return aggregateDiskUsage(du), nil
}

// aggregateDiskUsage is DiskUsage's pure aggregation step, split out so
// it can be unit tested against a hand-built DiskUsageResult
// without a real daemon. The four categories are independent (each
// sums a different du field into different DiskUsage fields), so each
// gets its own small helper below rather than one function summing all
// four in turn.
func aggregateDiskUsage(du dockerclient.DiskUsageResult) DiskUsage {
	imagesTotal, imagesReclaimable := aggregateImagesUsage(du.Images.Items)
	containersTotal, containersReclaimable := aggregateContainersUsage(du.Containers.Items)
	volumesTotal, volumesReclaimable := aggregateVolumesUsage(du.Volumes.Items)
	buildCacheTotal, buildCacheReclaimable := aggregateBuildCacheUsage(du.BuildCache.Items)
	return DiskUsage{
		ImagesTotalBytes:           imagesTotal,
		ImagesReclaimableBytes:     imagesReclaimable,
		ContainersTotalBytes:       containersTotal,
		ContainersReclaimableBytes: containersReclaimable,
		VolumesTotalBytes:          volumesTotal,
		VolumesReclaimableBytes:    volumesReclaimable,
		BuildCacheTotalBytes:       buildCacheTotal,
		BuildCacheReclaimableBytes: buildCacheReclaimable,
	}
}

func aggregateImagesUsage(images []image.Summary) (total, reclaimable int64) {
	for _, img := range images {
		total += img.Size
		if img.Containers == 0 {
			reclaimable += img.Size
		}
	}
	return total, reclaimable
}

func aggregateContainersUsage(containers []container.Summary) (total, reclaimable int64) {
	for _, ctr := range containers {
		if isHolderSummary(ctr) {
			continue
		}
		total += ctr.SizeRw
		if ctr.State != "running" {
			reclaimable += ctr.SizeRw
		}
	}
	return total, reclaimable
}

func aggregateVolumesUsage(volumes []volume.Volume) (total, reclaimable int64) {
	for _, vol := range volumes {
		size := volumeSize(&vol)
		if size < 0 {
			continue // "not available" for this volume driver, not zero
		}
		total += size
		if vol.UsageData != nil && vol.UsageData.RefCount == 0 {
			reclaimable += size
		}
	}
	return total, reclaimable
}

func aggregateBuildCacheUsage(records []build.CacheRecord) (total, reclaimable int64) {
	for _, bc := range records {
		total += bc.Size
		if !bc.InUse {
			reclaimable += bc.Size
		}
	}
	return total, reclaimable
}

// volumeSize returns v's on-disk size, or -1 if unknown/unavailable
// (nil UsageData, or a volume driver that doesn't report size, which
// the Engine API also signals as a negative UsageData.Size).
func volumeSize(v *volume.Volume) int64 {
	if v == nil || v.UsageData == nil {
		return -1
	}
	return v.UsageData.Size
}

// PruneContainersResult is one PruneContainers call's outcome.
type PruneContainersResult struct {
	Removed        []string
	ReclaimedBytes uint64
}

// hexID64RE matches Docker's own anonymous-volume naming convention: a
// 64-character lowercase hex string, the same content-addressable-style
// random ID Docker assigns when a container mounts a volume without a
// name (e.g. a Dockerfile's own VOLUME instruction with no matching
// app.yaml volume declaration). A caller-named volume, the only kind
// this project's own reconciler ever creates, never matches this
// pattern; see this file's own package doc comment for why that makes
// this the deciding safety gate for PruneAnonymousVolumes.
var hexID64RE = lazyre.New(`^[0-9a-f]{64}$`)

// isAnonymousVolumeName reports whether name is a Docker-generated
// anonymous volume ID rather than one an operator or this project's own
// reconciler chose.
func isAnonymousVolumeName(name string) bool {
	return hexID64RE.MatchString(name)
}

// stoppedNotKept filters summaries (every currently non-running
// container this daemon reports, as PruneContainers already restricted
// its ContainerList call to) down to the ones actually eligible for
// removal: not exactly named in keep. Split out from PruneContainers so
// this selection logic, the same keepSet-lookup shape
// internal/reconcile/application.Controller.staleContainers already
// uses for its own stale-container check, can be unit tested without a
// real daemon.
func stoppedNotKept(summaries []container.Summary, keep []string) []container.Summary {
	keepSet := make(map[string]bool, len(keep))
	for _, name := range keep {
		keepSet[name] = true
	}
	var out []container.Summary
	for _, cs := range summaries {
		if keepSet[containerSummaryName(cs)] || isHolderSummary(cs) {
			continue
		}
		out = append(out, cs)
	}
	return out
}

func containerSummaryName(cs container.Summary) string {
	if len(cs.Names) == 0 {
		return ""
	}
	return strings.TrimPrefix(cs.Names[0], "/")
}

// PruneContainers stops and removes every non-running container on this
// daemon whose name is not in keep, using a direct list-then-remove
// sequence (each already-stopped container removed individually) rather.
func (c *Client) PruneContainers(ctx context.Context, keep []string) (PruneContainersResult, error) {
	summaries, err := c.prunableContainers(ctx, keep)
	if err != nil {
		return PruneContainersResult{}, err
	}

	var result PruneContainersResult
	var firstErr error
	root := SecretFilesDir()
	for _, cs := range summaries {
		if _, err := c.cli.ContainerRemove(ctx, cs.ID, dockerclient.ContainerRemoveOptions{}); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("remove stopped container %s: %w", containerSummaryName(cs), err)
			}
			continue
		}
		result.Removed = append(result.Removed, containerSummaryName(cs))
		if dir := cs.Labels[secretDirLabel]; ownedSecretDir(root, containerSummaryName(cs), dir) {
			dropSecretDir(dir)
		}
		if cs.SizeRw > 0 {
			result.ReclaimedBytes += uint64(cs.SizeRw) //nolint:gosec // guarded non-negative above
		}
	}
	return result, firstErr
}

// prunableContainers is the one selection both the dry run and the real run
// use, so the preview can never list a container the run would not remove.
func (c *Client) prunableContainers(ctx context.Context, keep []string) ([]container.Summary, error) {
	f := make(dockerclient.Filters)
	f.Add("status", "exited")
	f.Add("status", "created")
	c.instanceLabelFilter(f)
	summaries, err := c.containerList(ctx, dockerclient.ContainerListOptions{All: true, Size: true, Filters: f})
	if err != nil {
		return nil, fmt.Errorf("docker: list stopped containers: %w", err)
	}
	if summaries, err = c.withoutExternal(ctx, summaries); err != nil {
		return nil, err
	}
	return stoppedNotKept(c.withoutForeign(summaries), keep), nil
}

// withoutForeign matters only without an instance label, where the list filter
// cannot scope: containers of other tools are then left out here.
func (c *Client) withoutForeign(in []container.Summary) []container.Summary {
	if c.hasInstanceLabel() {
		return in
	}
	out := make([]container.Summary, 0, len(in))
	for _, s := range in {
		if LevelrailOwned(s.Labels) {
			out = append(out, s)
		}
	}
	return out
}

// PlannedContainer is one container a prune would remove.
type PlannedContainer struct {
	Name      string
	SizeBytes int64
}

// PlanContainerPrune lists exactly the containers PruneContainers would remove.
func (c *Client) PlanContainerPrune(ctx context.Context, keep []string) ([]PlannedContainer, error) {
	summaries, err := c.prunableContainers(ctx, keep)
	if err != nil {
		return nil, err
	}
	out := make([]PlannedContainer, 0, len(summaries))
	for _, cs := range summaries {
		out = append(out, PlannedContainer{Name: containerSummaryName(cs), SizeBytes: max(cs.SizeRw, 0)})
	}
	return out, nil
}

// PlanPrune lists what PruneKeeping would remove and changes nothing. Build
// cache has no names, so only its idle bytes are reported.
func (c *Client) PlanPrune(ctx context.Context, keep PruneKeep) (PruneResult, error) {
	var out PruneResult
	containers, err := c.PlanContainerPrune(ctx, keep.Containers)
	if err != nil {
		return PruneResult{}, err
	}
	for _, ct := range containers {
		out.ContainersRemoved = append(out.ContainersRemoved, ct.Name)
		out.ContainersReclaimedBytes += uint64(max(ct.SizeBytes, 0)) //nolint:gosec // guarded non-negative
	}
	images, err := c.ListAllImages(ctx)
	if err != nil {
		return PruneResult{}, err
	}
	for _, r := range prunableImages(images, keep.Images, keep.ImageKept) {
		out.ImagesRemoved = append(out.ImagesRemoved, r.ID)
		out.ImagesReclaimedBytes += uint64(freedImageBytes(r)) //nolint:gosec // guarded non-negative
	}
	volumes, err := c.ListDanglingAnonymousVolumes(ctx)
	if err != nil {
		return PruneResult{}, err
	}
	for _, v := range volumes {
		if keep.VolumeKept != nil && keep.VolumeKept(v.Name) {
			continue
		}
		out.VolumesRemoved = append(out.VolumesRemoved, v.Name)
		out.VolumesReclaimedBytes += uint64(max(v.SizeBytes, 0)) //nolint:gosec // guarded non-negative
	}
	records, err := c.BuildCacheRecords(ctx)
	if err != nil {
		return PruneResult{}, err
	}
	for _, r := range records {
		// PruneBuildCache only reaches the BuildKit cache of this daemon.
		if r.Engine == "" && !r.InUse {
			out.BuildCacheReclaimedBytes += uint64(max(r.SizeBytes, 0)) //nolint:gosec // guarded non-negative
		}
	}
	return out, nil
}

// PruneImagesResult is one PruneDanglingImages call's outcome.
type PruneImagesResult struct {
	Removed        []string
	ReclaimedBytes uint64
}

// PruneDanglingImages removes untagged images Levelrail built, one by one:
// the daemon prune would also take the untagged images of other tools.
func (c *Client) PruneDanglingImages(ctx context.Context) (PruneImagesResult, error) {
	return c.PruneDanglingImagesKeeping(ctx, nil)
}

// PruneVolumesResult is one PruneAnonymousVolumes call's outcome.
type PruneVolumesResult struct {
	Removed        []string
	ReclaimedBytes uint64
}

// PruneAnonymousVolumes removes only unused anonymous volumes (64-character hex
// name) that carry our label, see ownsVolume.
func (c *Client) PruneAnonymousVolumes(ctx context.Context) (PruneVolumesResult, error) {
	return c.pruneAnonymousVolumes(ctx, nil)
}

func (c *Client) pruneAnonymousVolumes(ctx context.Context, kept func(name string) bool) (PruneVolumesResult, error) {
	dangling, err := c.ListDanglingAnonymousVolumes(ctx)
	if err != nil {
		return PruneVolumesResult{}, err
	}
	var result PruneVolumesResult
	var firstErr error
	for _, v := range dangling {
		if kept != nil && kept(v.Name) {
			continue
		}
		if _, err := c.cli.VolumeRemove(ctx, v.Name, dockerclient.VolumeRemoveOptions{}); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("remove volume %s: %w", v.Name, err)
			}
			continue
		}
		result.Removed = append(result.Removed, v.Name)
		if v.SizeBytes > 0 {
			result.ReclaimedBytes += uint64(v.SizeBytes)
		}
	}
	return result, firstErr
}

// AnonymousVolume is an unnamed volume Docker created for an image VOLUME
// directive that no container references any more.
type AnonymousVolume struct {
	Name      string
	SizeBytes int64
}

// ListDanglingAnonymousVolumes is the read-only half of PruneAnonymousVolumes:
// unnamed, mounted by no container in any state, and provably ours.
func (c *Client) ListDanglingAnonymousVolumes(ctx context.Context) ([]AnonymousVolume, error) {
	ours, _, err := c.danglingAnonymousVolumes(ctx)
	return ours, err
}

// ListUnownedAnonymousVolumes lists unused unnamed volumes cleanup leaves alone.
func (c *Client) ListUnownedAnonymousVolumes(ctx context.Context) ([]AnonymousVolume, error) {
	_, unowned, err := c.danglingAnonymousVolumes(ctx)
	return unowned, err
}

func (c *Client) danglingAnonymousVolumes(ctx context.Context) (ours, unowned []AnonymousVolume, err error) {
	inUse, err := c.mountedVolumeNames(ctx)
	if err != nil {
		return nil, nil, err
	}
	vols, err := c.cli.VolumeList(ctx, dockerclient.VolumeListOptions{})
	if err != nil {
		return nil, nil, fmt.Errorf("docker: list volumes: %w", err)
	}
	for _, v := range vols.Items {
		if !isAnonymousVolumeName(v.Name) || inUse[v.Name] {
			continue
		}
		av := AnonymousVolume{Name: v.Name, SizeBytes: volumeSize(&v)}
		if c.ownsVolume(v.Labels) {
			ours = append(ours, av)
		} else {
			unowned = append(unowned, av)
		}
	}
	return ours, unowned, nil
}

// mountedVolumeNames returns the set of volume names referenced by any
// container's mounts, in any container state (running, stopped,
// created): the authoritative "is this volume actually attached to
// something" answer PruneAnonymousVolumes needs, independent of
// whichever unused/dangling accounting the Engine API's own volume
// endpoints happen to apply server-side.
func (c *Client) mountedVolumeNames(ctx context.Context) (map[string]bool, error) {
	summaries, err := c.containerList(ctx, dockerclient.ContainerListOptions{All: true})
	if err != nil {
		return nil, fmt.Errorf("docker: list containers for volume usage: %w", err)
	}
	inUse := make(map[string]bool)
	for _, cs := range summaries {
		for _, m := range cs.Mounts {
			if m.Type == mount.TypeVolume && m.Name != "" {
				inUse[m.Name] = true
			}
		}
	}
	return inUse, nil
}

// PruneBuildCacheResult is one PruneBuildCache call's outcome.
type PruneBuildCacheResult struct {
	Removed        []string
	ReclaimedBytes uint64
	// Skipped says why a source did nothing on purpose, for example a build in progress.
	Skipped string
}

// PruneBuildCache removes unused BuildKit cache records from the
// daemon's embedded BuildKit instance, the same one internal/build's own
// Client drives (internal/build/client.go's own doc comment: BuildKit
// runs inside dockerd, reachable only via this same *dockerclient.Client's
// own /grpc hijack, so this daemon's build-cache accounting is this
// project's real build cache, not an unrelated one). All: false, matching
// `docker builder prune`'s own default, removes only cache not currently
// InUse: a cache record still backing an in-flight build is left alone
// rather than this call racing a build that happens to be running at the
// same moment an operator clicks "clean up now."
//
// Deliberately not scoped by this Client's own instance label: BuildKit
// cache records carry no container/image identity at all to key an
// instance label off of, this project or any other's. The InUse check
// above is what already makes this safe to share a daemon: a build any
// control-plane instance has in flight keeps its cache records InUse
// regardless of which instance started it.
func (c *Client) PruneBuildCache(ctx context.Context) (PruneBuildCacheResult, error) {
	res, err := c.cli.BuildCachePrune(ctx, dockerclient.BuildCachePruneOptions{All: false})
	if err != nil {
		return PruneBuildCacheResult{}, fmt.Errorf("docker: prune build cache: %w", err)
	}
	return PruneBuildCacheResult{Removed: res.Report.CachesDeleted, ReclaimedBytes: res.Report.SpaceReclaimed}, nil
}

// PruneResult is what one Prune call actually did, returned as a single
// aggregate report so a caller (handleSystemPrune) can show an operator
// exactly what was removed, not just "done."
type PruneResult struct {
	ContainersRemoved        []string
	ContainersReclaimedBytes uint64
	ImagesRemoved            []string
	ImagesReclaimedBytes     uint64
	VolumesRemoved           []string
	VolumesReclaimedBytes    uint64
	BuildCacheRemoved        []string
	BuildCacheReclaimedBytes uint64
	// Errors collects any stage's failure without aborting the rest:
	// the same "one broken resource must not block others" principle
	// internal/reconcile/application.Controller.removeContainers
	// already applies to stale-container cleanup, applied here across
	// prune stages instead of across containers.
	Errors []string
}

// Prune runs every cleanup stage this package supports, in order:
// stopped containers not in keep, dangling images, anonymous unused
// volumes, then unused build cache. Each stage is independent; a
// failure in one does not stop the others, and every stage's own
// failure (if any) is collected into Errors rather than aborting the
// call, so a caller always gets back whatever the other stages did
// manage to clean up.
//
// keep is every container name the caller currently considers desired
// (every application replica's target container name plus every
// database's container name); see PruneContainers' own doc comment for
// exactly why this cannot be computed inside this package.
func (c *Client) Prune(ctx context.Context, keep []string) PruneResult {
	return c.PruneKeeping(ctx, PruneKeep{Containers: keep})
}

// PruneKeep is what a prune must leave alone. A nil func keeps nothing.
type PruneKeep struct {
	Containers []string
	// Images are ids, tags or digests.
	Images     []string
	ImageKept  func(ImageRecord) bool
	VolumeKept func(name string) bool
}

// PruneKeeping is Prune that spares everything keep covers.
func (c *Client) PruneKeeping(ctx context.Context, keep PruneKeep) PruneResult {
	var result PruneResult

	// containers is used regardless of err: PruneContainers keeps going
	// past an individual container's own removal failure (its own doc
	// comment), so a non-nil err there still carries every container
	// that did succeed before the one that didn't.
	containers, err := c.PruneContainers(ctx, keep.Containers)
	if err != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("containers: %v", err))
	}
	result.ContainersRemoved = containers.Removed
	result.ContainersReclaimedBytes = containers.ReclaimedBytes

	if images, err := c.pruneDanglingImages(ctx, keep.Images, keep.ImageKept); err != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("images: %v", err))
	} else {
		result.ImagesRemoved = images.Removed
		result.ImagesReclaimedBytes = images.ReclaimedBytes
	}

	if volumes, err := c.pruneAnonymousVolumes(ctx, keep.VolumeKept); err != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("volumes: %v", err))
	} else {
		result.VolumesRemoved = volumes.Removed
		result.VolumesReclaimedBytes = volumes.ReclaimedBytes
	}

	if buildCache, err := c.PruneBuildCache(ctx); err != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("build cache: %v", err))
	} else {
		result.BuildCacheRemoved = buildCache.Removed
		result.BuildCacheReclaimedBytes = buildCache.ReclaimedBytes
	}

	return result
}
