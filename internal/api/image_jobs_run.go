package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imagejob"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// imageJobLabel marks the container of an image job with the job id. No app can set a reserved label.
	imageJobLabel        = appspec.ReservedLabelPrefix + "image-job"
	imageJobSaveTries    = 5
	imageJobRecoverRetry = time.Minute
)

func (rt *Router) imageJobContainerPrefix() string { return rt.brand.ShortName + "-imgjob-" }

func (rt *Router) imageJobContainer(id string) string {
	// ref: 2364b4c0b129
	return rt.imageJobContainerPrefix() + strings.TrimPrefix(id, imageJobIDPrefix)
}

func imageJobLabels(id, instance string) map[string]string {
	labels := map[string]string{imageJobLabel: id}
	if instance != "" {
		labels[appspec.InstanceLabelKey] = instance
	}
	return labels
}

func (rt *Router) runImageJob(ctx context.Context, js imageJobStore, runtime imagejob.Runtime, row store.ImageJob, spec imagejob.Spec) {
	defer func() {
		// A panic here would end the control plane and leave the job open.
		if p := recover(); p != nil {
			rt.logger.Error("api: image job panicked", slog.Any("panic", p), slog.String("job", row.ID))
			if err := imagejob.Remove(context.WithoutCancel(ctx), runtime, spec.Name); err != nil {
				rt.logger.Error("api: image job: cleanup failed", slog.String("error", err.Error()), slog.String("job", row.ID))
			}
			row.Status, row.Reason = store.ImageJobFailed, "the job could not be completed; the control plane log has the cause"
			rt.finishImageJob(ctx, js, row)
		}
	}()
	fill := func(p imagejob.Progress) {
		if !p.StartedAt.IsZero() {
			row.StartedAt = store.ImageJobTime(p.StartedAt)
		}
		row.Output, row.OutputStart = p.Output, p.OutputStart
	}
	res := imagejob.Runner{Runtime: runtime, Logger: rt.logger}.Run(ctx, spec, func(ctx context.Context, p imagejob.Progress) error {
		row.Status = store.ImageJobRunning
		fill(p)
		if err := js.UpdateImageJob(ctx, row); errors.Is(err, store.ErrImageJobNotFound) {
			return imagejob.ErrGone
		} else if err != nil {
			return err
		}
		return nil
	})
	fill(res.Progress)
	row.Status, row.Reason, row.ExitCode = res.Status, res.Reason, res.ExitCode
	rt.finishImageJob(ctx, js, row)
}

// finishImageJob stores the result. It retries, because a job left open would look like it still runs.
func (rt *Router) finishImageJob(ctx context.Context, js imageJobStore, row store.ImageJob) {
	ctx = context.WithoutCancel(ctx)
	row.FinishedAt = store.ImageJobTime(time.Now())
	rt.auditImageJob(ctx, nil, auditActionImageJobFinish, row, http.StatusOK)
	for try := 1; ; try++ {
		err := js.UpdateImageJob(ctx, row)
		if err == nil || errors.Is(err, store.ErrImageJobNotFound) {
			return
		}
		if try == imageJobSaveTries {
			rt.logger.Error("api: image job: save result failed", slog.String("error", err.Error()), slog.String("job", row.ID))
			return
		}
		time.Sleep(time.Duration(try) * time.Second)
	}
}

// RecoverImageJobs closes the jobs a restart cut off and removes their containers. A command never
// runs twice. It returns once nothing is left behind.
func (rt *Router) RecoverImageJobs(ctx context.Context) {
	js, ok := rt.databases.(imageJobStore)
	if !ok || rt.execRuntime == nil {
		return
	}
	for {
		err := rt.recoverImageJobs(ctx, js)
		if err == nil {
			return
		}
		rt.logger.Warn("api: image jobs: recovery incomplete, trying again", slog.String("error", err.Error()))
		select {
		case <-ctx.Done():
			return
		case <-time.After(imageJobRecoverRetry):
		}
	}
}

func (rt *Router) recoverImageJobs(ctx context.Context, js imageJobStore) error {
	runtime, err := rt.execRuntimeFor("")
	if err != nil {
		return err
	}
	rows, err := js.ListUnfinishedImageJobs(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, row := range rows {
		// A job is registered in this process before its row exists, so a held id is running now.
		if imageJobRuns.holds(row.ID) {
			continue
		}
		// The row stays open until the container is gone, so the job never looks finished while it runs.
		if err := imagejob.Remove(ctx, runtime, rt.imageJobContainer(row.ID)); err != nil {
			errs = append(errs, err)
			continue
		}
		row.Status, row.Reason = store.ImageJobInterrupted, "the server restarted while the job was running; it is not started again, so the command never runs twice"
		row.FinishedAt = store.ImageJobTime(time.Now())
		if err := js.UpdateImageJob(ctx, row); err != nil && !errors.Is(err, store.ErrImageJobNotFound) {
			errs = append(errs, err)
			continue
		}
		rt.auditImageJob(ctx, nil, auditActionImageJobFinish, row, http.StatusOK)
	}
	return errors.Join(append(errs, rt.sweepImageJobContainers(ctx, runtime))...)
}

// sweepImageJobContainers removes containers whose row is gone, such as after the project was deleted.
func (rt *Router) sweepImageJobContainers(ctx context.Context, runtime docker.Runtime) error {
	instance, err := rt.debugCopyInstance(ctx)
	if err != nil {
		return err
	}
	found, err := runtime.ListByPrefix(ctx, rt.imageJobContainerPrefix())
	if err != nil {
		return fmt.Errorf("list image job containers: %w", err)
	}
	var errs []error
	for i := range found {
		id := found[i].Labels[imageJobLabel]
		// Another control plane on the same engine labels its containers with its own instance.
		if id == "" || imageJobRuns.holds(id) || found[i].Labels[appspec.InstanceLabelKey] != instance {
			continue
		}
		errs = append(errs, imagejob.Remove(ctx, runtime, rt.imageJobContainer(id)))
	}
	return errors.Join(errs...)
}
