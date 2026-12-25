package baseimage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imageupdate"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
)

// Reasons a tag could not be checked, shown to users as codes.
const (
	CheckRateLimited = "rate_limited"
	CheckNoAccess    = "no_access"
	CheckFailed      = "unreachable"
)

// Store is the persistence the checker needs.
type Store interface {
	ListBaseImages(ctx context.Context, app string) ([]store.BaseImage, error)
	SaveBaseImageCheck(ctx context.Context, row store.BaseImage) error
}

// Resolver looks up what a tag points at now.
type Resolver interface {
	ManifestDigest(ctx context.Context, ref string, auth *docker.RegistryAuth) (string, error)
}

// Comparer scans the old and new base so a fix is only claimed from findings.
type Comparer interface {
	CompareImages(ctx context.Context, app, oldRef, newRef string) (supplychain.Counts, supplychain.Counts, error)
}

// Settings reads live runtime settings.
type Settings interface {
	Int(ctx context.Context, key string) int
}

// Checker compares recorded base images with their registries. It never rebuilds, the API layer does for opted-in apps.
type Checker struct {
	Store    Store
	Resolver Resolver
	// Comparer may be nil, then updates are never labelled as security fixes.
	Comparer Comparer
	Settings Settings
	Logger   *slog.Logger
	Now      func() time.Time

	mu     sync.Mutex
	scanMu sync.Mutex
}

// Enabled reports whether checking is on.
func (c *Checker) Enabled(ctx context.Context) bool {
	// ref: 04dc7b2796db
	return c.Settings.Int(ctx, runtimesettings.KeyBaseImageCheckHours) > 0
}

// List returns app's recorded base images.
func (c *Checker) List(ctx context.Context, app string) ([]store.BaseImage, error) {
	rows, err := c.Store.ListBaseImages(ctx, app)
	if err != nil {
		return nil, fmt.Errorf("baseimage: list: %w", err)
	}
	return rows, nil
}

// Pass checks the tags that are due, then compares findings for moved ones.
func (c *Checker) Pass(ctx context.Context) error {
	hours := c.Settings.Int(ctx, runtimesettings.KeyBaseImageCheckHours)
	if hours <= 0 {
		return nil
	}
	err := c.check(ctx, "", time.Duration(hours)*time.Hour, c.Settings.Int(ctx, runtimesettings.KeyBaseImageMaxChecksPerPass))
	if err != nil {
		return err
	}
	return c.ScanPending(ctx, "")
}

// CheckApp checks one app now, reusing very recent results.
func (c *Checker) CheckApp(ctx context.Context, app string) error {
	gap := time.Duration(c.Settings.Int(ctx, runtimesettings.KeyBaseImageRecheckSeconds)) * time.Second
	return c.check(ctx, app, gap, maxBases)
}

// ErrCheckBusy means another check is running.
var ErrCheckBusy = errors.New("baseimage: a check is already running")

// lookupTimeout bounds one registry lookup so a tarpit host cannot hold the pass.
const lookupTimeout = 10 * time.Second

type lookup struct {
	digest string
	err    error
}

func (c *Checker) check(ctx context.Context, app string, minAge time.Duration, limit int) error {
	if app != "" {
		// A user-triggered check never queues behind a slow scheduled pass.
		if !c.mu.TryLock() {
			return ErrCheckBusy
		}
	} else {
		c.mu.Lock()
	}
	defer c.mu.Unlock()
	rows, err := c.List(ctx, app)
	if err != nil {
		return err
	}
	seen := map[string]lookup{}
	limited := map[string]bool{}
	for _, row := range rows {
		now := c.now()
		if !row.CheckedAt.IsZero() && now.Sub(row.CheckedAt) < minAge {
			continue
		}
		host := registryOf(row.Ref)
		res, ok := seen[row.Ref]
		if !ok {
			if limited[host] || len(seen) >= limit {
				continue
			}
			// Anonymous on purpose: the reference comes from a user's Dockerfile.
			lctx, cancel := context.WithTimeout(ctx, lookupTimeout)
			res.digest, res.err = c.Resolver.ManifestDigest(lctx, row.Ref, nil)
			cancel()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			seen[row.Ref] = res
			// A slow or rate limiting host is skipped for the rest of the pass.
			limited[host] = errors.Is(res.err, imageupdate.ErrRateLimited) || errors.Is(res.err, context.DeadlineExceeded)
		}
		apply(&row, res, now)
		if err := c.Store.SaveBaseImageCheck(ctx, row); err != nil {
			return fmt.Errorf("baseimage: save check: %w", err)
		}
	}
	return nil
}

// apply records a lookup; a failure keeps the last known digest.
func apply(row *store.BaseImage, res lookup, now time.Time) {
	row.CheckedAt = now
	switch {
	case errors.Is(res.err, imageupdate.ErrRateLimited):
		row.CheckError = CheckRateLimited
	case errors.Is(res.err, imageupdate.ErrCredentialsRequired):
		row.CheckError = CheckNoAccess
	case res.err != nil:
		row.CheckError = CheckFailed
	default:
		row.CheckError, row.LatestDigest = "", res.digest
		if row.ScannedDigest != res.digest {
			row.ScannedDigest, row.OldCounts, row.NewCounts = "", "", ""
		}
	}
}

// ScanPending compares findings for moved base images, once per new digest.
// A call that finds another comparison running does nothing.
func (c *Checker) ScanPending(ctx context.Context, app string) error {
	if c.Comparer == nil || !c.scanMu.TryLock() {
		return nil
	}
	defer c.scanMu.Unlock()
	left := c.Settings.Int(ctx, runtimesettings.KeyBaseImageMaxScansPerPass)
	rows, err := c.List(ctx, app)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if left <= 0 {
			break
		}
		if row.LatestDigest == "" || row.LatestDigest == row.Digest || row.ScannedDigest == row.LatestDigest {
			continue
		}
		repo, ok := repoOf(row.Ref)
		if !ok {
			continue
		}
		before, after, err := c.Comparer.CompareImages(ctx, row.App, repo+"@"+row.Digest, repo+"@"+row.LatestDigest)
		switch {
		case errors.Is(err, supplychain.ErrDisabled), errors.Is(err, supplychain.ErrNotEnabled):
			continue
		case errors.Is(err, supplychain.ErrHostBusy), ctx.Err() != nil:
			return nil
		}
		left--
		row.ScannedDigest, row.OldCounts, row.NewCounts = row.LatestDigest, "", ""
		if err != nil {
			c.log().Warn("baseimage: compare failed", slog.String("app", row.App), slog.String("ref", row.Ref), slog.String("error", err.Error()))
		} else {
			row.OldCounts, row.NewCounts = encodeCounts(before), encodeCounts(after)
		}
		if err := c.Store.SaveBaseImageCheck(ctx, row); err != nil {
			return fmt.Errorf("baseimage: save comparison: %w", err)
		}
	}
	return nil
}

func (c *Checker) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Checker) log() *slog.Logger {
	if c.Logger != nil {
		return c.Logger
	}
	return slog.Default()
}

func encodeCounts(v supplychain.Counts) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

func registryOf(ref string) string {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return ref
	}
	return reference.Domain(named)
}

func repoOf(ref string) (string, bool) {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return "", false
	}
	return named.Name(), true
}
