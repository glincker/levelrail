package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// deployAttemptPager is the bounded read surface of the attempt store. A store
// without it keeps the full history path, so older fakes still work.
type deployAttemptPager interface {
	LatestDeployAttempt(ctx context.Context, serviceName string) (*store.DeployAttempt, error)
	ListDeployAttemptsPage(ctx context.Context, serviceName string, after *store.DeployAttemptKey, limit int) ([]store.DeployAttempt, error)
	NewestSucceededDeployAttemptID(ctx context.Context, serviceName string) (string, error)
	ListWaitingDeployAttempts(ctx context.Context, serviceName string) ([]store.DeployAttempt, error)
	DeployAttemptRerunOf(ctx context.Context, id string) (string, error)
	SucceededDeployImagesBefore(ctx context.Context, serviceName string, before store.DeployAttemptKey) (map[string]bool, error)
}

const (
	defaultDeployHistoryPageSize = 25
	maxDeployHistoryPageSize     = 200
	// filterScanChunk is how many rows one filtered scan step reads and decorates.
	filterScanChunk = 100
)

// deployHistoryPageSize is the page size when the request names no limit.
func (rt *Router) deployHistoryPageSize(ctx context.Context) int {
	// ref: 24a24320b03d
	if rt.runtimeSettings != nil {
		if n := rt.runtimeSettings.Int(ctx, runtimesettings.KeyDeployHistoryPageSize); n > 0 {
			return min(n, maxDeployHistoryPageSize)
		}
	}
	return defaultDeployHistoryPageSize
}

// pagedDeployAttempts reads and decorates only the rows the page needs. A
// filter scans newest first in chunks until the page is full, so its results
// match filtering the whole history, and a plain page decorates page size rows.
func (rt *Router) pagedDeployAttempts(w http.ResponseWriter, r *http.Request, p deployAttemptPager, name, liveImage string, f deployAttemptFilter, cursor string) ([]deployAttemptResource, error) {
	page, next, err := rt.deployAttemptPage(r, p, name, liveImage, f, cursor)
	if err != nil {
		return nil, err
	}
	if next != "" {
		w.Header().Set(nextCursorHeader, next)
	}
	return page, nil
}

func (rt *Router) deployAttemptPage(r *http.Request, p deployAttemptPager, name, liveImage string, f deployAttemptFilter, cursor string) ([]deployAttemptResource, string, error) {
	ctx := r.Context()
	limit := f.Limit
	if limit <= 0 {
		limit = rt.deployHistoryPageSize(ctx)
	}
	limit = min(limit, maxDeployHistoryPageSize)
	var after *store.DeployAttemptKey
	if cursor != "" {
		ts, id, _ := store.DecodeKeysetCursor(cursor)
		after = &store.DeployAttemptKey{StartedAt: ts, ID: id}
	}
	// The newest attempt only exists on the first page; its id marks the "newest" outcome rule.
	newestID := ""
	if after == nil {
		if latest, err := p.LatestDeployAttempt(ctx, name); err == nil {
			newestID = latest.ID
		}
	}
	d := rt.newAttemptDecor(r, name)
	var err error
	if d.liveID, err = p.NewestSucceededDeployAttemptID(ctx, name); err != nil {
		return nil, "", err
	}
	if d.waiting, err = p.ListWaitingDeployAttempts(ctx, name); err != nil {
		return nil, "", err
	}
	parents := map[string]string{}
	maxDepth := envIntDefault(envRerunChainMaxDepth, defaultRerunChainMaxDepth)
	d.chainPos = func(id string) int {
		return store.RerunChainPosition(id, func(cur string) string {
			if v, ok := parents[cur]; ok {
				return v
			}
			v, _ := p.DeployAttemptRerunOf(ctx, cur)
			parents[cur] = v
			return v
		}, maxDepth)
	}

	chunk := limit + 1
	if f.Branch != "" || f.Author != "" || f.Commit != "" || f.Status != "" || f.Query != "" {
		chunk = max(chunk, filterScanChunk)
	}
	f.Limit = 0
	var matched []deployAttemptResource
	for len(matched) <= limit {
		rows, err := p.ListDeployAttemptsPage(ctx, name, after, chunk)
		if err != nil {
			return nil, "", err
		}
		for _, a := range rows {
			parents[a.ID] = a.RerunOf
		}
		for _, res := range rt.decorateAttempts(r, liveImage, rows, d, newestID) {
			if f.matches(res) {
				matched = append(matched, res)
			}
		}
		if len(rows) < chunk {
			break
		}
		k := store.KeyOf(rows[len(rows)-1])
		after = &k
	}
	if len(matched) > limit {
		matched = matched[:limit]
		last := matched[len(matched)-1]
		return matched, store.EncodeDeploymentCursor(last.StartedAt, last.ID), nil
	}
	return matched, "", nil
}

// latestDeployAttempt is the app's newest attempt, nil when it has none. A
// store with the bounded read answers with one row instead of the history.
func (rt *Router) latestDeployAttempt(ctx context.Context, name string) (*store.DeployAttempt, error) {
	if p, ok := rt.deployAttempts.(deployAttemptPager); ok {
		a, err := p.LatestDeployAttempt(ctx, name)
		if errors.Is(err, store.ErrDeployAttemptNotFound) {
			return nil, nil
		}
		return a, err
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, name)
	if err != nil || len(attempts) == 0 {
		return nil, err
	}
	return &attempts[0], nil
}
