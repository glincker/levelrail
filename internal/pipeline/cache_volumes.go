package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
)

// CacheVolumeRuntime is the optional capability a node runtime needs for the
// job cache volume cap: listing volumes by name prefix and removing one.
type CacheVolumeRuntime interface {
	ListVolumesByPrefix(ctx context.Context, prefix string) ([]docker.NamedVolume, error)
	RemoveVolume(ctx context.Context, name string) error
}

// ErrCacheVolumesUnsupported means the local runtime cannot list volumes.
var ErrCacheVolumesUnsupported = errors.New("pipeline: this runtime cannot list cache volumes")

// CacheVolume is one job cache volume on the local node.
type CacheVolume struct {
	Name      string `json:"name"`
	PR        bool   `json:"pr"`
	SizeBytes int64  `json:"size_bytes"`
	CreatedAt string `json:"created_at"`
	InUse     bool   `json:"in_use"`
}

// CacheVolumePrune is the outcome of one eviction pass.
type CacheVolumePrune struct {
	DryRun     bool          `json:"dry_run"`
	LimitBytes int64         `json:"limit_bytes"`
	TotalBytes int64         `json:"total_bytes"`
	Removed    []CacheVolume `json:"removed"`
	FreedBytes int64         `json:"freed_bytes"`
	// Over is the size still above the limit after the pass, for example when
	// every remaining volume is in use.
	Over int64 `json:"over_bytes"`
}

func (e *Engine) cacheVolumeRuntime() (CacheVolumeRuntime, error) {
	// ref: 6230f6c27cfb
	rt, err := e.cfg.Runtime("")
	if err != nil {
		return nil, err
	}
	cv, ok := rt.(CacheVolumeRuntime)
	if !ok {
		return nil, ErrCacheVolumesUnsupported
	}
	return cv, nil
}

// CacheVolumes lists the job cache volumes of the local node, oldest first.
func (e *Engine) CacheVolumes(ctx context.Context) ([]CacheVolume, error) {
	cv, err := e.cacheVolumeRuntime()
	if err != nil {
		return nil, err
	}
	var out []CacheVolume
	for _, pr := range []bool{false, true} {
		prefix := e.cfg.NamePrefix + "-plcache-"
		if pr {
			prefix = e.cfg.NamePrefix + "-plprcache-"
		}
		vols, err := cv.ListVolumesByPrefix(ctx, prefix)
		if err != nil {
			return nil, err
		}
		for _, v := range vols {
			out = append(out, CacheVolume{Name: v.Name, PR: pr, SizeBytes: v.SizeBytes, CreatedAt: v.CreatedAt, InUse: v.Mounted})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt < out[j].CreatedAt })
	return out, nil
}

// PruneCacheVolumes evicts the oldest unused cache volumes until the total fits
// the cap. A cap of 0 means no limit, so nothing is evicted. A volume a
// container still mounts is never removed, and a dry run removes nothing.
func (e *Engine) PruneCacheVolumes(ctx context.Context, dryRun bool) (CacheVolumePrune, error) {
	res := CacheVolumePrune{DryRun: dryRun, Removed: []CacheVolume{}}
	if e.cfg.CacheVolumeLimit != nil {
		res.LimitBytes = e.cfg.CacheVolumeLimit(ctx)
	}
	vols, err := e.CacheVolumes(ctx)
	if err != nil {
		return res, err
	}
	for _, v := range vols {
		res.TotalBytes += max(v.SizeBytes, 0)
	}
	if res.LimitBytes <= 0 {
		return res, nil
	}
	cv, err := e.cacheVolumeRuntime()
	if err != nil {
		return res, err
	}
	left := res.TotalBytes
	for _, v := range vols {
		if left <= res.LimitBytes {
			break
		}
		if v.InUse || !strings.HasPrefix(v.Name, e.cfg.NamePrefix+"-pl") {
			continue
		}
		if !dryRun {
			if err := cv.RemoveVolume(ctx, v.Name); err != nil {
				// A volume that vanished or became busy is skipped, the rest still count.
				continue
			}
		}
		left -= max(v.SizeBytes, 0)
		res.FreedBytes += max(v.SizeBytes, 0)
		res.Removed = append(res.Removed, v)
	}
	res.Over = max(left-res.LimitBytes, 0)
	return res, nil
}

// enforceCacheCap runs a real eviction pass after a run when a cap is set.
func (e *Engine) enforceCacheCap(ctx context.Context) {
	if e.cfg.CacheVolumeLimit == nil || e.cfg.CacheVolumeLimit(ctx) <= 0 {
		return
	}
	if _, err := e.PruneCacheVolumes(ctx, false); err != nil && !errors.Is(err, ErrCacheVolumesUnsupported) {
		e.cfg.Logger.Warn("pipeline: cache volume eviction failed", slog.String("error", err.Error()))
	}
}

// RemoveAppCacheVolumes deletes the unmounted job cache volumes app owns. Real
// volumes carry no owner label, so ownership is proven by recomputing the name hash.
func (e *Engine) RemoveAppCacheVolumes(ctx context.Context, app string) (int, error) {
	cv, err := e.cacheVolumeRuntime()
	if err != nil {
		return 0, err
	}
	removed := 0
	var firstErr error
	for _, kind := range []string{"-plcache-", "-plprcache-"} {
		seed := ""
		if kind == "-plprcache-" {
			seed = "pr\x00"
		}
		vols, err := cv.ListVolumesByPrefix(ctx, e.cfg.NamePrefix+kind)
		if err != nil {
			return removed, err
		}
		for _, v := range vols {
			if app == "" || v.Mounted || (v.Owner != app && !e.ownsCacheVolume(v.Name, kind, seed, app)) {
				continue
			}
			if err := cv.RemoveVolume(ctx, v.Name); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			removed++
		}
	}
	return removed, firstErr
}

// ownsCacheVolume checks name against prefix-app-key-hash. Prefix matching alone
// would let "web" claim "web-api" volumes, the hash over the exact pair rules that out.
func (e *Engine) ownsCacheVolume(name, kind, seed, app string) bool {
	rest, ok := strings.CutPrefix(name, e.cfg.NamePrefix+kind+sanitizeName(app)+"-")
	if !ok || len(rest) < 10 || rest[len(rest)-9] != '-' {
		return false
	}
	key, hash := rest[:len(rest)-9], rest[len(rest)-8:]
	sum := sha256.Sum256([]byte(seed + app + "\x00" + key))
	return hash == hex.EncodeToString(sum[:4])
}
