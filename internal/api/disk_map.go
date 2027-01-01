package api

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/imagelife"
)

// Parts of the disk map that could not be read.
const (
	diskMapImages     = "images"
	diskMapVolumes    = "volumes"
	diskMapLogs       = "logs"
	diskMapBuildCache = "build_cache"
)

// DiskMapApp is what one app keeps on this server's disk.
type DiskMapApp struct {
	App               string   `json:"app"`
	ImageBytes        int64    `json:"image_bytes"`
	VolumeBytes       int64    `json:"volume_bytes"`
	LogBytes          int64    `json:"log_bytes"`
	TotalBytes        int64    `json:"total_bytes"`
	ReclaimImageIDs   []string `json:"reclaim_image_ids"`
	ReclaimImageBytes int64    `json:"reclaim_image_bytes"`
	LogsOverBudget    bool     `json:"logs_over_budget"`
}

// DiskMapResponse is GET /api/v1/system/disk/map.
type DiskMapResponse struct {
	Apps                      []DiskMapApp `json:"apps"`
	BuildCacheBytes           int64        `json:"build_cache_bytes"`
	BuildCacheReclaimableByte int64        `json:"build_cache_reclaimable_bytes"`
	Unavailable               []string     `json:"unavailable"`
}

// handleDiskMap handles GET /api/v1/system/disk/map: images, volumes and logs
// per app on this server, plus the shared build cache. Apps the caller cannot
// read are left out.
func (rt *Router) handleDiskMap(w http.ResponseWriter, r *http.Request) {
	// ref: 1eaf60547f16
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: disk map: visibility", err)
		return
	}
	ctx := r.Context()
	apps := map[string]*DiskMapApp{}
	row := func(name string) *DiskMapApp {
		a, ok := apps[name]
		if !ok {
			a = &DiskMapApp{App: name, ReclaimImageIDs: []string{}}
			apps[name] = a
		}
		return a
	}
	out := DiskMapResponse{Apps: []DiskMapApp{}, Unavailable: []string{}}
	missing := func(part string, err error) {
		out.Unavailable = append(out.Unavailable, part)
		if err != nil {
			rt.logger.Warn("api: disk map part unavailable", slog.String("part", part), slog.Any("error", err))
		}
	}

	if ok, err := rt.diskMapAddImages(ctx, canSee, row); !ok {
		missing(diskMapImages, err)
	}
	if ok, err := rt.diskMapAddVolumes(ctx, canSee, row); !ok {
		missing(diskMapVolumes, err)
	}
	if rt.logBudgets == nil {
		missing(diskMapLogs, nil)
	} else if entries, err := rt.logUsage(ctx); err != nil {
		missing(diskMapLogs, err)
	} else {
		for _, u := range entries {
			name, ok := strings.CutPrefix(u.ResourceID, logBudgetResourcePrefix)
			if !ok || !canSee(name) || u.Bytes <= 0 {
				continue
			}
			a := row(name)
			a.LogBytes = u.Bytes
			a.LogsOverBudget = u.BudgetBytes > 0 && u.Bytes > u.BudgetBytes
		}
	}
	if rt.dockerDiskUsage == nil {
		missing(diskMapBuildCache, nil)
	} else if usage, err := rt.dockerDiskUsage.DiskUsage(ctx); err != nil {
		missing(diskMapBuildCache, err)
	} else {
		out.BuildCacheBytes = usage.BuildCacheTotalBytes
		out.BuildCacheReclaimableByte = usage.BuildCacheReclaimableBytes
	}

	for _, a := range apps {
		a.TotalBytes = a.ImageBytes + a.VolumeBytes + a.LogBytes
		out.Apps = append(out.Apps, *a)
	}
	slices.SortFunc(out.Apps, func(x, y DiskMapApp) int {
		if x.TotalBytes != y.TotalBytes {
			if x.TotalBytes > y.TotalBytes {
				return -1
			}
			return 1
		}
		return strings.Compare(x.App, y.App)
	})
	writeJSON(w, http.StatusOK, out)
}

// diskMapAddImages counts each image once, against the first app using it that
// the caller can read.
func (rt *Router) diskMapAddImages(ctx context.Context, canSee func(string) bool, row func(string) *DiskMapApp) (bool, error) {
	if rt.imageInventory == nil {
		return false, nil
	}
	inv, err := rt.imageInventory("")
	if err != nil {
		return false, err
	}
	entries, err := rt.buildImageEntries(ctx, inv, "", rt.imageRetentionDefaults())
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		i := slices.IndexFunc(e.Apps, func(u imagelife.AppUse) bool { return canSee(u.App) })
		if i < 0 {
			continue
		}
		a := row(e.Apps[i].App)
		size := e.SizeBytes
		if e.SharedBytes > 0 {
			size = imagelife.Reclaimable(e)
		}
		a.ImageBytes += size
		// An image another, hidden app also uses is not offered for removal.
		if e.Removable && !slices.ContainsFunc(e.Apps, func(u imagelife.AppUse) bool { return !canSee(u.App) }) {
			a.ReclaimImageIDs = append(a.ReclaimImageIDs, e.ID)
			a.ReclaimImageBytes += size
		}
	}
	return true, nil
}

func (rt *Router) diskMapAddVolumes(ctx context.Context, canSee func(string) bool, row func(string) *DiskMapApp) (bool, error) {
	if rt.orphanedVolumes == nil {
		return false, nil
	}
	all, err := rt.orphanedVolumes.ListNamedVolumes(ctx)
	if err != nil {
		return false, err
	}
	own, err := rt.systemVolumeOwnership(ctx)
	if err != nil {
		return false, err
	}
	for _, v := range all {
		name := own.owner[v.Name]
		if name == "" || strings.HasPrefix(name, "database:") || v.SizeBytes <= 0 || !canSee(name) {
			continue
		}
		row(name).VolumeBytes += v.SizeBytes
	}
	return true, nil
}
