package functions

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Reasons a function's calls are held: they wait, and no try is used up.
const (
	HoldStopped       = "stopped"
	HoldSpendLimit    = "spend_limit"
	HoldServerOffline = "server_offline"
	HoldDeploying     = "deploying"
	HoldTimeouts      = "timeouts"
)

// HoldText is the plain sentence part for a hold reason.
func HoldText(reason string) string {
	// ref: 09d8c01d7327
	switch reason {
	case HoldStopped:
		return "is stopped"
	case HoldSpendLimit:
		return "is paused by its spend limit"
	case HoldServerOffline:
		return "runs on a server that is offline"
	case HoldDeploying:
		return "is being deployed"
	case HoldTimeouts:
		return "timed out several times in a row"
	}
	return ""
}

// HoldStore answers why a function cannot take calls right now.
type HoldStore interface {
	GetAppSleep(ctx context.Context, name string) (store.AppSleep, error)
	SpendCapped(ctx context.Context, name string) (bool, error)
	GetNode(ctx context.Context, id string) (*store.Node, error)
	ListRunningDeployAttempts(ctx context.Context) ([]store.DeployAttempt, error)
}

// QueuePolicy holds the live limits of the queue.
type QueuePolicy struct {
	PerFunction        int
	HeldMax            int
	HoldMaxAge         time.Duration
	PauseAfterTimeouts int
	ProbeInterval      time.Duration
	AttentionAfter     time.Duration
}

// DefaultQueuePolicy applies when no settings are wired.
var DefaultQueuePolicy = QueuePolicy{
	PerFunction: 1, HoldMaxAge: 72 * time.Hour, PauseAfterTimeouts: 3,
	ProbeInterval: 5 * time.Minute, AttentionAfter: time.Hour,
}

// QueueState says whether a function takes calls; Gone means it no longer exists.
type QueueState struct {
	Hold    string
	Gone    bool
	ProbeAt time.Time
	// PausedSince is set for a pause after timeouts.
	PausedSince time.Time
}

// CurrentPolicy is the queue limits in force now.
func (q *Queue) CurrentPolicy(ctx context.Context) QueuePolicy {
	p := DefaultQueuePolicy
	if q.Policy != nil {
		p = q.Policy(ctx)
	}
	if p.HeldMax <= 0 {
		p.HeldMax = q.Config.MaxQueued
	}
	return p
}

// State reports why name's calls wait, if they do.
func (q *Queue) State(ctx context.Context, name string) (QueueState, error) {
	svc, err := q.Apps.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		return QueueState{Gone: true}, nil
	}
	if err != nil {
		return QueueState{}, fmt.Errorf("functions: load %q: %w", name, err)
	}
	hold, err := q.holdReason(ctx, svc)
	if err != nil || hold != "" {
		return QueueState{Hold: hold}, err
	}
	if until, since, paused := q.lanes.paused(name, q.CurrentPolicy(ctx).PauseAfterTimeouts); paused {
		return QueueState{Hold: HoldTimeouts, ProbeAt: until, PausedSince: since}, nil
	}
	return QueueState{}, nil
}

func (q *Queue) holdReason(ctx context.Context, svc *store.DesiredService) (string, error) {
	if q.Holds == nil {
		return "", nil
	}
	capped, err := q.Holds.SpendCapped(ctx, svc.Name)
	if err != nil {
		return "", err
	}
	if capped {
		return HoldSpendLimit, nil
	}
	if svc.Suspended {
		// A sleeping app is suspended too, and a call is what wakes it.
		sleep, err := q.Holds.GetAppSleep(ctx, svc.Name)
		if err != nil {
			return "", err
		}
		if !sleep.Sleeping {
			return HoldStopped, nil
		}
	}
	if svc.NodeID != "" {
		node, err := q.Holds.GetNode(ctx, svc.NodeID)
		if errors.Is(err, store.ErrNodeNotFound) {
			return HoldServerOffline, nil
		}
		if err != nil {
			return "", err
		}
		if node != nil && node.Status == store.NodeStatusOffline {
			return HoldServerOffline, nil
		}
	}
	running, err := q.Holds.ListRunningDeployAttempts(ctx)
	if err != nil {
		return "", err
	}
	for _, a := range running {
		if a.ServiceName == svc.Name {
			return HoldDeploying, nil
		}
	}
	return "", nil
}

// trims reports whether a hold lasts long enough to give calls up: a deploy or a short
// pause after timeouts ends by itself.
func (q *Queue) trims(s QueueState, p QueuePolicy) bool {
	switch s.Hold {
	case HoldDeploying:
		return false
	case HoldTimeouts:
		return !s.PausedSince.IsZero() && q.now().Sub(s.PausedSince) >= p.AttentionAfter
	}
	return true
}

// trimHeld gives up the oldest held calls past the age and count limits, saying why.
func (q *Queue) trimHeld(ctx context.Context, name, hold string) {
	p, now := q.CurrentPolicy(ctx), q.now()
	why := HoldText(hold)
	given, err := q.Store.GiveUpFunctionOlderThan(ctx, name, now.Add(-p.HoldMaxAge),
		fmt.Sprintf("given up: waited longer than %s while the function %s", p.HoldMaxAge, why), now)
	if err == nil && p.HeldMax > 0 {
		var over int
		over, err = q.Store.GiveUpFunctionOverflow(ctx, name, p.HeldMax,
			fmt.Sprintf("given up: oldest of more than %d calls waiting while the function %s", p.HeldMax, why), now)
		given += over
	}
	if err != nil {
		q.Logger.Warn("functions: trim held calls failed", slog.String("function", name), slog.String("error", err.Error()))
	}
	if given > 0 {
		q.Logger.Warn("functions: held calls given up", slog.String("function", name), slog.Int("count", given), slog.String("hold", hold))
	}
}
