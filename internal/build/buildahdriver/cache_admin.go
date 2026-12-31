package buildahdriver

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/lazyre"
)

const (
	recordType = "buildah-image"
	engineName = "buildah"
	// ownerLabel marks every image this driver builds; prune touches nothing without it.
	ownerLabel = "io.levelrail.managed"
)

var imageIDRe = lazyre.New(`^[0-9a-f]{12,64}$`)

type storedImage struct {
	ID           string   `json:"id"`
	Names        []string `json:"names"`
	Size         string   `json:"size"`
	CreatedAtRaw string   `json:"createdatraw"`
	Created      int64    `json:"created"`
}

func (im storedImage) createdAt() (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339Nano, im.CreatedAtRaw); err == nil && !t.IsZero() {
		return t, true
	}
	if im.Created > 0 {
		return time.Unix(im.Created, 0), true
	}
	return time.Time{}, false
}

func ownerFilter() string { return "label=" + ownerLabel + "=true" }

func parseImages(out string) ([]storedImage, error) {
	if out == "" {
		return nil, nil
	}
	var imgs []storedImage
	if err := json.Unmarshal([]byte(out), &imgs); err != nil {
		return nil, fmt.Errorf("buildah: parse image list: %w", err)
	}
	return imgs, nil
}

// listImages reads the images this driver built. Unlabeled images (other tools, base images,
// intermediate --layers images) are never listed, so they are never pruned.
func (d *Driver) listImages(ctx context.Context) ([]storedImage, error) {
	out, err := runCapture(ctx, d.cfg.Binary, []string{"images", "--json", "--filter", ownerFilter()})
	if err != nil {
		return nil, fmt.Errorf("buildah: list images: %w", err)
	}
	return parseImages(out)
}

// stillOwned re-reads one image through the label filter right before it is removed.
func (d *Driver) stillOwned(ctx context.Context, id string) bool {
	out, err := runCapture(ctx, d.cfg.Binary, []string{"images", "--json", "--filter", ownerFilter(), "--filter", "id=" + id})
	if err != nil {
		return false
	}
	imgs, err := parseImages(out)
	if err != nil {
		return false
	}
	for _, im := range imgs {
		if im.ID == id {
			return true
		}
	}
	return false
}

// BuildCacheRecords reports the Levelrail-built Buildah images as cache records; images with an unreadable age are left out.
func (d *Driver) BuildCacheRecords(ctx context.Context) ([]docker.BuildCacheRecord, error) {
	imgs, err := d.listImages(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]docker.BuildCacheRecord, 0, len(imgs))
	for _, im := range imgs {
		created, ok := im.createdAt()
		if !ok {
			continue
		}
		out = append(out, docker.BuildCacheRecord{
			ID: im.ID, Type: recordType, Engine: engineName, Description: strings.Join(im.Names, ","),
			SizeBytes: parseHumanSize(im.Size), CreatedAt: created, LastUsedAt: created,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SizeBytes > out[j].SizeBytes })
	return out, nil
}

// PruneBuildCacheOlderThan removes labeled Buildah images created before the cutoff, newest first so children go before parents.
// It bails out while any build of this driver runs, and re-checks the label before each removal.
func (d *Driver) PruneBuildCacheOlderThan(ctx context.Context, olderThan time.Duration) (docker.PruneBuildCacheResult, error) {
	var res docker.PruneBuildCacheResult
	if !d.mu.TryLock() {
		res.Skipped = "build in progress, image prune skipped"
		return res, nil
	}
	defer d.mu.Unlock()
	recs, err := d.BuildCacheRecords(ctx)
	if err != nil {
		return res, err
	}
	plan := docker.PlanBuildCachePrune(recs, olderThan, time.Now())
	sort.Slice(plan, func(i, j int) bool { return plan[i].CreatedAt.After(plan[j].CreatedAt) })
	for _, r := range plan {
		if !imageIDRe.MatchString(r.ID) || !d.stillOwned(ctx, r.ID) {
			continue
		}
		if _, err := runCapture(ctx, d.cfg.Binary, []string{"rmi", "--", r.ID}); err != nil {
			slog.Debug("buildah rmi failed", slog.String("image", r.ID), slog.String("error", err.Error()))
			continue
		}
		res.Removed = append(res.Removed, r.ID)
		if r.SizeBytes > 0 {
			res.ReclaimedBytes += uint64(r.SizeBytes)
		}
	}
	return res, nil
}

// parseHumanSize reads buildah's "2.5 MB" style size, 0 when unreadable.
func parseHumanSize(s string) int64 {
	f := strings.Fields(s)
	if len(f) == 1 {
		f = splitUnit(f[0])
	}
	if len(f) != 2 {
		return 0
	}
	n, err := strconv.ParseFloat(f[0], 64)
	if err != nil {
		return 0
	}
	mult := map[string]float64{"B": 1, "KB": 1e3, "MB": 1e6, "GB": 1e9, "TB": 1e12, "KIB": 1 << 10, "MIB": 1 << 20, "GIB": 1 << 30}
	m, ok := mult[strings.ToUpper(f[1])]
	if !ok {
		return 0
	}
	return int64(n * m)
}

func splitUnit(s string) []string {
	i := strings.IndexFunc(s, func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
	if i <= 0 {
		return nil
	}
	return []string{s[:i], s[i:]}
}
