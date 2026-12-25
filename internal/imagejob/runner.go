// Package imagejob runs one image to completion in a throwaway container and collects its masked output.
package imagejob

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

var (
	// ErrCancelled is the cancel cause of a run a user stopped.
	ErrCancelled = errors.New("imagejob: cancelled")
	// ErrGone is returned by a SaveFunc when the record of the run no longer exists, which stops the run.
	ErrGone = errors.New("imagejob: record of the run is gone")
)

const (
	defaultPoll = 2 * time.Second
	// stopGrace is how long a cancelled or timed out command may take to end before it is killed.
	stopGrace = 5 * time.Second
	// drainTimeout bounds the wait for the last output after the container stopped.
	drainTimeout   = 10 * time.Second
	cleanupTimeout = 2 * time.Minute
	cleanupTries   = 3
	// maxInspectErrors in a row end the run, so a dead container engine cannot hold it forever.
	maxInspectErrors = 10
)

// Runtime is what a run needs from the container engine.
type Runtime interface {
	docker.Runtime
	docker.ExitStateInspector
	docker.LogReader
}

// Spec is one run. It has no field for volumes, host paths, ports, devices or capabilities on purpose.
type Spec struct {
	// Name is both the container name and the name of the network only this run uses.
	Name  string
	Image string
	Auth  *docker.RegistryAuth
	// Command replaces the entrypoint and command of the image. Empty runs the image as it is.
	Command     []string
	Env         map[string]string
	Labels      map[string]string
	MemoryBytes int64
	NanoCPUs    int64
	Timeout     time.Duration
	PullTimeout time.Duration
	OutputBytes int
	// Mask holds the secret values of this run, on top of the values the whole platform hides.
	Mask *secretmask.Registry
}

// Progress is the state of a running job as it is saved.
type Progress struct {
	StartedAt   time.Time
	Output      string
	OutputStart int64
}

// Result is how a run ended. Reason is safe to show.
type Result struct {
	Progress
	Status   string
	Reason   string
	ExitCode *int
}

// SaveFunc stores the progress of a running job. It returns ErrGone when the job was deleted.
type SaveFunc func(ctx context.Context, p Progress) error

// Runner runs image jobs on one container engine.
type Runner struct {
	Runtime Runtime
	Logger  *slog.Logger
	// Poll is how often the container is checked and progress saved. Zero uses the default.
	Poll time.Duration
}

// Run blocks until the command ended, was cancelled through ctx or timed out. The container and its
// network are removed before it returns.
func (r Runner) Run(ctx context.Context, spec Spec, save SaveFunc) (res Result) {
	// ref: 68bd5281bf76
	out := newTail(spec.OutputBytes, spec.Mask)
	var started time.Time
	defer func() {
		if err := r.remove(ctx, spec.Name); err != nil {
			r.Logger.Error("imagejob: container left behind", slog.String("error", err.Error()), slog.String("name", spec.Name))
			res.Reason = joinReason(res.Reason, "the container could not be removed yet; it is removed when the server starts again")
		}
		res.StartedAt = started
		res.Output, res.OutputStart = out.snapshot()
	}()

	id, err := r.create(ctx, spec)
	if err != nil {
		if ctx.Err() != nil {
			return stopped(ctx)
		}
		r.Logger.Error("imagejob: create failed", slog.String("error", spec.Mask.Mask(err.Error())), slog.String("name", spec.Name))
		return failed("the container could not be created; check that this server can pull the image")
	}
	if err := r.Runtime.Start(ctx, id); err != nil {
		if ctx.Err() != nil {
			return stopped(ctx)
		}
		// The engine names the missing program here. It goes to the output, which needs its own access.
		out.add("stderr", err.Error())
		return failed("the container could not be started; check the command")
	}
	started = time.Now()

	logCtx, stopLogs := context.WithCancel(context.WithoutCancel(ctx))
	defer stopLogs()
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		r.collect(logCtx, id, out)
	}()
	res = r.wait(ctx, spec, id, func(ctx context.Context) error {
		text, start := out.snapshot()
		return save(ctx, Progress{StartedAt: started, Output: text, OutputStart: start})
	})
	select {
	case <-drained:
	case <-time.After(drainTimeout):
		stopLogs()
		<-drained
	}
	return res
}

func (r Runner) create(ctx context.Context, spec Spec) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, spec.PullTimeout)
	defer cancel()
	if _, err := r.Runtime.EnsureNetwork(ctx, spec.Name); err != nil {
		return "", fmt.Errorf("create network: %w", err)
	}
	return r.Runtime.Create(ctx, docker.ContainerSpec{
		Name: spec.Name, Image: spec.Image, Env: spec.Env, Labels: spec.Labels, RegistryAuth: spec.Auth,
		Resources:  &docker.Resources{MemoryBytes: spec.MemoryBytes, NanoCPUs: spec.NanoCPUs},
		Entrypoint: spec.Command,
		// Always from the registry: an image that is only on this server may belong to another team.
		ForcePull: true,
		// Both are needed: with NetworkMode empty Docker also joins the default bridge.
		NetworkMode: spec.Name, Network: &docker.NetworkAttachment{Name: spec.Name},
	})
}

// wait polls until the container stopped, and stops it when ctx ends or the timeout passes.
func (r Runner) wait(ctx context.Context, spec Spec, id string, save func(context.Context) error) Result {
	poll := r.Poll
	if poll <= 0 {
		poll = defaultPoll
	}
	tick := time.NewTicker(poll)
	defer tick.Stop()
	limit := time.NewTimer(spec.Timeout)
	defer limit.Stop()
	inspectErrors := 0
	for {
		state, err := r.Runtime.InspectExitState(ctx, spec.Name)
		switch {
		case ctx.Err() != nil:
			r.stop(ctx, id)
			return stopped(ctx)
		case err != nil:
			if inspectErrors++; inspectErrors >= maxInspectErrors {
				r.Logger.Error("imagejob: inspect failed", slog.String("error", err.Error()), slog.String("name", spec.Name))
				r.stop(ctx, id)
				return failed("the state of the container could not be read, so the job was stopped")
			}
		case state == nil:
			return failed("the container was removed while the job was running")
		case !state.Running:
			return exited(state, spec.MemoryBytes)
		default:
			inspectErrors = 0
		}
		if err := save(ctx); errors.Is(err, ErrGone) {
			r.stop(ctx, id)
			return Result{Status: store.ImageJobCancelled, Reason: "the project of the job was deleted"}
		} else if err != nil && ctx.Err() == nil {
			r.Logger.Warn("imagejob: save progress failed", slog.String("error", err.Error()), slog.String("name", spec.Name))
		}
		select {
		case <-ctx.Done():
			r.stop(ctx, id)
			return stopped(ctx)
		case <-limit.C:
			r.stop(ctx, id)
			return Result{Status: store.ImageJobTimedOut, Reason: fmt.Sprintf("the job did not finish within %s", spec.Timeout)}
		case <-tick.C:
		}
	}
}

// stop ends the command. A failure is not fatal: the cleanup removes the container by force.
func (r Runner) stop(ctx context.Context, id string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*stopGrace)
	defer cancel()
	if err := r.Runtime.Stop(ctx, id, stopGrace); err != nil {
		r.Logger.Warn("imagejob: stop failed", slog.String("error", err.Error()), slog.String("id", id))
	}
}

func (r Runner) collect(ctx context.Context, id string, out *tail) {
	defer out.flush()
	lines, errs := r.Runtime.Logs(ctx, id, true, time.Time{})
	for {
		select {
		case <-ctx.Done():
			return
		case line, ok := <-lines:
			if !ok {
				select {
				case err := <-errs:
					if err != nil && ctx.Err() == nil {
						r.Logger.Warn("imagejob: read output failed", slog.String("error", err.Error()), slog.String("id", id))
					}
				default:
				}
				return
			}
			out.add(line.Stream, line.Message)
		}
	}
}

func (r Runner) remove(ctx context.Context, name string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	var err error
	for range cleanupTries {
		if err = Remove(ctx, r.Runtime, name); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(time.Second):
		}
	}
	return err
}

// Remove deletes the container and network of a run. What is already gone is not an error.
func Remove(ctx context.Context, rt docker.Runtime, name string) error {
	state, err := rt.InspectByName(ctx, name)
	if err != nil {
		return fmt.Errorf("imagejob: inspect %q: %w", name, err)
	}
	if state != nil {
		if vr, ok := rt.(docker.AnonVolumeRemover); ok {
			err = vr.RemoveWithVolumes(ctx, state.ID, true)
		} else {
			err = rt.Remove(ctx, state.ID, true)
		}
		if err != nil {
			return fmt.Errorf("imagejob: remove %q: %w", name, err)
		}
	}
	if err := rt.RemoveNetwork(ctx, name); err != nil {
		return fmt.Errorf("imagejob: remove network %q: %w", name, err)
	}
	return nil
}

func failed(reason string) Result { return Result{Status: store.ImageJobFailed, Reason: reason} }

func stopped(ctx context.Context) Result {
	if errors.Is(context.Cause(ctx), ErrCancelled) {
		return Result{Status: store.ImageJobCancelled, Reason: "the job was cancelled"}
	}
	return Result{Status: store.ImageJobInterrupted, Reason: "the server stopped the job"}
}

func exited(s *docker.ExitState, memory int64) Result {
	code := s.ExitCode
	switch {
	case s.OOMKilled:
		return Result{Status: store.ImageJobFailed, ExitCode: &code, Reason: fmt.Sprintf("the job used more than its memory limit of %d MB", memory>>20)}
	case code != 0:
		return Result{Status: store.ImageJobFailed, ExitCode: &code, Reason: fmt.Sprintf("the command exited with code %d", code)}
	}
	return Result{Status: store.ImageJobSucceeded, ExitCode: &code}
}

func joinReason(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}
