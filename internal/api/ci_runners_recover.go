package api

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/ghrunner"
)

// ciRunnerAdoptPoll paces the wait on an adopted runner, a variable so tests need not sit it out.
var ciRunnerAdoptPoll = 5 * time.Second

type ciRunnerRecovery struct {
	mu   sync.Mutex
	done bool
}

// recoverCIRunners handles containers an earlier process left on the build node: running
// runners count against the limit, everything else is removed with its JIT config. It must
// succeed before this process submits a job, so it can never see a container still starting.
func (rt *Router) recoverCIRunners(ctx context.Context, cfg ciRunnerConfig) error {
	// ref: 8e1e01dea032
	rt.ciRunnersRecovery.mu.Lock()
	defer rt.ciRunnersRecovery.mu.Unlock()
	if rt.ciRunnersRecovery.done {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ciRunnerCallTimeout)
	defer cancel()
	node, err := rt.execRuntimeFor(cfg.node)
	if err != nil {
		return err
	}
	found, err := node.ListByPrefix(ctx, "ci-job-")
	if err != nil {
		return err
	}
	running := map[string]int64{}
	for _, c := range found {
		if id, name, isRunner, ok := ghrunner.Leftover(c.Name); ok && isRunner && c.Running {
			running[name] = id
		}
	}
	var errs []error
	removed := map[string]bool{}
	for _, c := range found {
		_, name, _, ok := ghrunner.Leftover(c.Name)
		if _, keep := running[name]; !ok || keep {
			continue
		}
		if err := node.Remove(ctx, c.ID, true); err != nil {
			errs = append(errs, err)
			continue
		}
		removed[name] = true
	}
	for name := range removed {
		if err := node.RemoveNetwork(ctx, name); err != nil {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	byJob := map[int64][]string{}
	for name, id := range running {
		byJob[id] = append(byJob[id], name)
	}
	for id, names := range byJob {
		hold := cfg.limits.Timeout + ciRunnerStartSlack
		rt.ciRunners.Adopt(id, rt.ciRunnerLimit, func(runCtx context.Context) { waitAdoptedCIRunners(runCtx, node, names, hold) })
	}
	rt.ciRunnersRecovery.done = true
	return nil
}

// waitAdoptedCIRunners holds a slot until the runners exit, are stopped or outlive hold,
// then removes them. An unreadable node keeps them.
func waitAdoptedCIRunners(ctx context.Context, node docker.Runtime, names []string, hold time.Duration) {
	waitCtx, cancel := context.WithTimeout(ctx, hold)
	defer cancel()
	ticker := time.NewTicker(ciRunnerAdoptPoll)
	defer ticker.Stop()
	for waiting := true; waiting && slices.ContainsFunc(names, func(n string) bool { return ciRunnerAlive(waitCtx, node, n) }); {
		select {
		case <-waitCtx.Done():
			waiting = false
		case <-ticker.C:
		}
	}
	cctx, stop := context.WithTimeout(context.WithoutCancel(ctx), ciRunnerCallTimeout)
	defer stop()
	for _, name := range names {
		err := errors.Join(node.Remove(cctx, name, true), node.Remove(cctx, ghrunner.HolderName(name), true), node.RemoveNetwork(cctx, name))
		if err != nil {
			slog.Warn("api: ci runner cleanup failed", slog.String("name", name), slog.String("error", err.Error()))
		}
	}
}

func ciRunnerAlive(ctx context.Context, node docker.Runtime, name string) bool {
	found, err := node.ListByPrefix(ctx, name)
	return err != nil || slices.ContainsFunc(found, func(c docker.ContainerState) bool { return c.Name == name && c.Running })
}
