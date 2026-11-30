package buildahdriver

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

const recordType = "buildah-image"

type storedImage struct {
	ID           string   `json:"id"`
	Names        []string `json:"names"`
	Size         string   `json:"size"`
	CreatedAtRaw string   `json:"createdatraw"`
}

// listImages reads every image in the container storage this driver builds into.
func (d *Driver) listImages(ctx context.Context) ([]storedImage, error) {
	out, err := runCapture(ctx, d.cfg.Binary, []string{"images", "--all", "--json"})
	if err != nil {
		return nil, fmt.Errorf("buildah: list images: %w", err)
	}
	if out == "" {
		return nil, nil
	}
	var imgs []storedImage
	if err := json.Unmarshal([]byte(out), &imgs); err != nil {
		return nil, fmt.Errorf("buildah: parse image list: %w", err)
	}
	return imgs, nil
}

// BuildCacheRecords reports the Buildah storage images as cache records, since they only back layer reuse once delivered.
func (d *Driver) BuildCacheRecords(ctx context.Context) ([]docker.BuildCacheRecord, error) {
	imgs, err := d.listImages(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]docker.BuildCacheRecord, 0, len(imgs))
	for _, im := range imgs {
		created, _ := time.Parse(time.RFC3339Nano, im.CreatedAtRaw)
		out = append(out, docker.BuildCacheRecord{
			ID: im.ID, Type: recordType, Description: strings.Join(im.Names, ","),
			SizeBytes: parseHumanSize(im.Size), CreatedAt: created, LastUsedAt: created,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SizeBytes > out[j].SizeBytes })
	return out, nil
}

// PruneBuildCacheOlderThan removes Buildah images created before the cutoff, newest first so children go before parents.
// It does nothing while a build of this driver runs, because its layers cannot be told apart.
func (d *Driver) PruneBuildCacheOlderThan(ctx context.Context, olderThan time.Duration) (docker.PruneBuildCacheResult, error) {
	var res docker.PruneBuildCacheResult
	if d.running.Load() > 0 {
		return res, nil
	}
	recs, err := d.BuildCacheRecords(ctx)
	if err != nil {
		return res, err
	}
	plan := docker.PlanBuildCachePrune(recs, olderThan, time.Now())
	sort.Slice(plan, func(i, j int) bool { return plan[i].CreatedAt.After(plan[j].CreatedAt) })
	for _, r := range plan {
		if _, err := runCapture(ctx, d.cfg.Binary, []string{"rmi", r.ID}); err != nil {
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
