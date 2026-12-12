package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/startorder"
	"github.com/glincker/levelrail/internal/store"
)

const reasonWaitingForStartAfter = "WaitingForStartAfter"

// StartAfter reads what a service starts after and which of it is not ready yet.
type StartAfter interface {
	Refs(ctx context.Context, service string) ([]startorder.Ref, error)
	Pending(ctx context.Context, refs []startorder.Ref) ([]string, error)
}

// WithStartAfter holds a service that is not running until what it starts after
// is ready, for at most limit. Unset ignores start-after.
func WithStartAfter(s StartAfter, limit func(context.Context) time.Duration) Option {
	// ref: 3a76fa37661e
	return func(ctrl *Controller) { ctrl.startAfter, ctrl.startAfterLimit = s, limit }
}

// startAfterBlock only gates a cold start: a running app is never held, so a
// dependency going away cannot take a redeploy down with it. It stops holding
// once the limit passes.
func (c *Controller) startAfterBlock(ctx context.Context, desired *store.DesiredService) *reconcile.Result {
	if c.startAfter == nil || c.startAfterLimit == nil {
		return nil
	}
	refs, err := c.startAfter.Refs(ctx, desired.Name)
	if err != nil {
		res := notReady("DependencyCheckFailed", fmt.Errorf("read start-after: %w", err))
		return &res
	}
	if len(refs) == 0 {
		c.clearStartAfterWait()
		return nil
	}
	running, err := c.startedAlready(ctx, desired)
	if err != nil {
		res := notReady("DependencyCheckFailed", fmt.Errorf("check own containers: %w", err))
		return &res
	}
	if running {
		c.clearStartAfterWait()
		return nil
	}
	pending, err := c.startAfter.Pending(ctx, refs)
	if err != nil {
		// An unreadable dependency waits like an unready one, bounded by the same limit.
		pending = []string{err.Error()}
	}
	if len(pending) == 0 {
		c.clearStartAfterWait()
		return nil
	}
	limit := c.startAfterLimit(ctx)
	waiting := strings.Join(pending, ", ")
	if c.clock().Sub(c.startAfterWaitStart()) >= limit {
		slog.Warn("reconcile: starting without everything it starts after", slog.String("service", c.serviceName), slog.String("not_ready", waiting), slog.Duration("waited", limit))
		return nil
	}
	msg := fmt.Sprintf("waiting up to %s for %s", limit, waiting)
	c.traceDependencyWait(ctx, desired, pending[0], reasonWaitingForStartAfter, msg)
	return &reconcile.Result{Conditions: []reconcile.Condition{{
		Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionUnknown, Reason: reasonWaitingForStartAfter, Message: msg,
	}}}
}

// startedAlready ignores a long-running container's clean exit: that is how a
// reboot leaves it, and it still has to wait its turn.
func (c *Controller) startedAlready(ctx context.Context, desired *store.DesiredService) (bool, error) {
	if desired.RunsToCompletion() {
		return c.dependencyStarted(ctx, desired.Name)
	}
	states, err := c.listPrefix(ctx, desired.Name+"-")
	if err != nil {
		return false, fmt.Errorf("list containers for %s: %w", desired.Name, err)
	}
	return slices.ContainsFunc(states, func(s docker.ContainerState) bool {
		return s.Running && ownsContainer(desired.Name, s.Name)
	}), nil
}

func (c *Controller) startAfterWaitStart() time.Time {
	c.dependsOnMu.Lock()
	defer c.dependsOnMu.Unlock()
	if c.startAfterSince.IsZero() {
		c.startAfterSince = c.clock()
	}
	return c.startAfterSince
}

func (c *Controller) clearStartAfterWait() {
	c.dependsOnMu.Lock()
	c.startAfterSince = time.Time{}
	c.dependsOnMu.Unlock()
}

// hasStartAfter reports whether Docker must leave this service's containers
// stopped after a reboot so the reconciler can start them in order.
func (c *Controller) hasStartAfter(ctx context.Context) bool {
	if c.startAfter == nil {
		return false
	}
	refs, err := c.startAfter.Refs(ctx, c.serviceName)
	return err == nil && len(refs) > 0
}

// StartAfterStore is what the resolver reads.
type StartAfterStore interface {
	GetStartAfter(ctx context.Context, app string) ([]startorder.Ref, error)
	ListDesiredServices(ctx context.Context) ([]store.DesiredService, error)
	GetDesiredDatabase(ctx context.Context, name string) (*store.DesiredDatabase, error)
}

// StartAfterResolver is the StartAfter backed by desired state, stored
// conditions and the live containers on each dependency's node.
type StartAfterResolver struct {
	Store      StartAfterStore
	Conditions ConditionReader
	Runtime    func(nodeID string) (docker.Runtime, error)
	// DatabaseController and DatabaseContainer name a database's controller and container.
	DatabaseController func(name string) string
	DatabaseContainer  func(name string) string
	// Expand turns an app reference into its services.
	Expand func([]store.DesiredService, []startorder.Ref) []startorder.Ref
}

// Refs returns what service starts after.
func (r StartAfterResolver) Refs(ctx context.Context, service string) ([]startorder.Ref, error) {
	return r.Store.GetStartAfter(ctx, service)
}

// Pending names every reference that is missing, stopped or not ready.
func (r StartAfterResolver) Pending(ctx context.Context, refs []startorder.Ref) ([]string, error) {
	services, err := r.Store.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}
	var pending []string
	for _, ref := range r.Expand(services, refs) {
		state, err := r.state(ctx, services, ref)
		if err != nil {
			return nil, err
		}
		if state != "" {
			pending = append(pending, ref.String()+" ("+state+")")
		}
	}
	return pending, nil
}

// Running reports whether ref still has a live container, suspended or not.
func (r StartAfterResolver) Running(ctx context.Context, ref startorder.Ref) (bool, error) {
	var nodeID, prefix string
	var owns func(string) bool
	switch ref.Kind {
	case startorder.KindDatabase:
		db, err := r.Store.GetDesiredDatabase(ctx, ref.Name)
		if err != nil {
			return false, fmt.Errorf("get database %q: %w", ref.Name, err)
		}
		container := r.DatabaseContainer(ref.Name)
		nodeID, prefix, owns = db.NodeID, container, func(n string) bool { return n == container }
	default:
		services, err := r.Store.ListDesiredServices(ctx)
		if err != nil {
			return false, fmt.Errorf("list services: %w", err)
		}
		i := slices.IndexFunc(services, func(s store.DesiredService) bool { return s.Name == ref.Name })
		if i < 0 {
			return false, nil
		}
		nodeID, prefix, owns = services[i].NodeID, ref.Name+"-", func(n string) bool { return ownsContainer(ref.Name, n) }
	}
	runtime, err := r.Runtime(nodeID)
	if err != nil {
		return false, fmt.Errorf("node for %s: %w", ref, err)
	}
	states, err := runtime.ListByPrefix(ctx, prefix)
	if err != nil {
		return false, fmt.Errorf("list containers for %s: %w", ref, err)
	}
	return slices.ContainsFunc(states, func(s docker.ContainerState) bool { return s.Running && owns(s.Name) }), nil
}

// state is empty when ref is up, otherwise why it is not.
func (r StartAfterResolver) state(ctx context.Context, services []store.DesiredService, ref startorder.Ref) (string, error) {
	var (
		nodeID, controller string
		suspended          bool
		owns               func(string) bool
		prefix             string
	)
	switch ref.Kind {
	case startorder.KindDatabase:
		db, err := r.Store.GetDesiredDatabase(ctx, ref.Name)
		if errors.Is(err, store.ErrDatabaseNotFound) {
			return "missing", nil
		}
		if err != nil {
			return "", fmt.Errorf("get database %q: %w", ref.Name, err)
		}
		container := r.DatabaseContainer(ref.Name)
		nodeID, suspended, controller, prefix = db.NodeID, db.Suspended, r.DatabaseController(ref.Name), container
		owns = func(name string) bool { return name == container }
	default:
		i := slices.IndexFunc(services, func(s store.DesiredService) bool { return s.Name == ref.Name })
		if i < 0 {
			return "missing", nil
		}
		svc := services[i]
		nodeID, suspended, controller, prefix = svc.NodeID, svc.Suspended, ControllerName(svc.Name), svc.Name+"-"
		owns = func(name string) bool { return ownsContainer(svc.Name, name) }
	}
	if suspended {
		return "stopped", nil
	}
	conds, err := r.Conditions.GetConditions(ctx, controller)
	if err != nil {
		return "", fmt.Errorf("read conditions for %s: %w", ref, err)
	}
	if !slices.ContainsFunc(conds, func(c reconcile.Condition) bool {
		return c.Type == reconcile.ConditionTypeReady && c.Status == reconcile.ConditionTrue
	}) {
		return "not healthy", nil
	}
	// A stored Ready can predate a reboot, so the container has to be running now.
	runtime, err := r.Runtime(nodeID)
	if err != nil {
		return "node unreachable", nil //nolint:nilerr // an offline node means not ready
	}
	states, err := runtime.ListByPrefix(ctx, prefix)
	if err != nil {
		return "", fmt.Errorf("list containers for %s: %w", ref, err)
	}
	if !slices.ContainsFunc(states, func(s docker.ContainerState) bool { return s.Running && owns(s.Name) }) {
		return "not running", nil
	}
	return "", nil
}
