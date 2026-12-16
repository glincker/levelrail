package pipeline

import (
	"context"
	"errors"
	"log/slog"
	"regexp"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type runPrefixFinder interface {
	GetPipelineRunIDByPrefix(ctx context.Context, prefix string) (string, error)
}

// reapOrphans removes job containers and volumes of runs deleted while the process was down.
// It acts only on this instance's resources and only on a definite not-found answer.
func (e *Engine) reapOrphans(ctx context.Context) {
	// ref: e3a07bebe078
	if e.cfg.InstanceID == "" {
		return
	}
	rt, err := e.cfg.Runtime("")
	if err != nil {
		return
	}
	prefix := e.cfg.NamePrefix + "-pl-"
	// The strict shape keeps app containers that merely share the prefix out.
	containerName := regexp.MustCompile(`^` + regexp.QuoteMeta(prefix) + `([0-9a-f]{8})-[0-9a-f]{8}(-git|-svc-.+)?$`)
	volumeName := regexp.MustCompile(`^` + regexp.QuoteMeta(prefix) + `([0-9a-f]{8})-([0-9a-f]{8}-ws|art)$`)

	found, err := rt.ListByPrefix(ctx, prefix)
	if err != nil {
		e.cfg.Logger.Warn("pipeline: list job containers failed", slog.String("error", err.Error()))
	}
	for _, c := range found {
		m := containerName.FindStringSubmatch(c.Name)
		if m == nil || c.Labels[spec.InstanceLabelKey] != e.cfg.InstanceID || !e.runGone(ctx, c.Labels[e.runLabel()], m[1]) {
			continue
		}
		if err := rt.Remove(ctx, c.ID, true); err != nil {
			e.cfg.Logger.Warn("pipeline: remove orphan container failed", slog.String("container", c.Name), slog.String("error", err.Error()))
		}
	}

	// Volume listing is already limited to this instance by the runtime.
	cv, ok := rt.(CacheVolumeRuntime)
	if !ok {
		return
	}
	vols, err := cv.ListVolumesByPrefix(ctx, prefix)
	if err != nil {
		if !errors.Is(err, ErrCacheVolumesUnsupported) {
			e.cfg.Logger.Warn("pipeline: list job volumes failed", slog.String("error", err.Error()))
		}
		return
	}
	for _, v := range vols {
		m := volumeName.FindStringSubmatch(v.Name)
		if m == nil || v.Mounted || !e.runGone(ctx, "", m[1]) {
			continue
		}
		if err := cv.RemoveVolume(ctx, v.Name); err != nil {
			e.cfg.Logger.Warn("pipeline: remove orphan volume failed", slog.String("volume", v.Name), slog.String("error", err.Error()))
		}
	}
}

// runGone reports whether the store positively says the run does not exist.
func (e *Engine) runGone(ctx context.Context, runID, short string) bool {
	var err error
	if runID != "" {
		_, err = e.cfg.Store.GetPipelineRun(ctx, runID)
	} else if f, ok := e.cfg.Store.(runPrefixFinder); ok {
		_, err = f.GetPipelineRunIDByPrefix(ctx, short)
	}
	return errors.Is(err, store.ErrPipelineRunNotFound)
}
