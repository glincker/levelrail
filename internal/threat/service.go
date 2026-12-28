package threat

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

// ErrNotFlagged refuses an action on a container the current scan does not name.
var ErrNotFlagged = errors.New("threat: container is not flagged by the current scan")

const (
	stopTimeout = 10 * time.Second
	cacheFor    = time.Minute
)

// Runtime is the container access the actions need.
type Runtime interface {
	ListByPrefix(ctx context.Context, prefix string) ([]docker.ContainerState, error)
	Stop(ctx context.Context, id string, timeout time.Duration) error
	NetworkDisconnect(ctx context.Context, name, containerID string, force bool) error
}

// Item is a finding with its container's name.
type Item struct {
	Finding
	Container string
}

// Service scans this host and acts on flagged containers.
type Service struct {
	Runtime Runtime
	Root    string
	Rules   func(ctx context.Context) (Rules, bool)

	mu     sync.Mutex
	at     time.Time
	cached []Item
}

// Findings returns the current scan, reused for a minute. A disabled scan returns nothing.
func (s *Service) Findings(ctx context.Context) ([]Item, error) {
	// ref: be8fd0fad413
	rules, on := s.Rules(ctx)
	if !on {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.at.IsZero() && time.Since(s.at) < cacheFor {
		return slices.Clone(s.cached), nil
	}
	found, err := Scan(s.Root, rules)
	if err != nil {
		// No /proc (macOS, Windows) means nothing to judge.
		return nil, nil //nolint:nilerr // unsupported platform
	}
	var names map[string]string
	items := make([]Item, 0, len(found))
	for _, f := range found {
		it := Item{Finding: f}
		if f.ContainerID != "" {
			if names == nil {
				if names, err = s.names(ctx); err != nil {
					return nil, err
				}
			}
			it.Container = names[f.ContainerID]
		}
		items = append(items, it)
	}
	s.at, s.cached = time.Now(), items
	return slices.Clone(items), nil
}

func (s *Service) names(ctx context.Context) (map[string]string, error) {
	list, err := s.Runtime.ListByPrefix(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("threat: list containers: %w", err)
	}
	out := make(map[string]string, len(list))
	for _, c := range list {
		out[c.ID] = strings.TrimPrefix(c.Name, "/")
	}
	return out, nil
}

func (s *Service) flagged(ctx context.Context, containerID string) error {
	items, err := s.Findings(ctx)
	if err != nil {
		return err
	}
	if containerID == "" || !slices.ContainsFunc(items, func(i Item) bool { return i.ContainerID == containerID }) {
		return ErrNotFlagged
	}
	return nil
}

// Stop stops a flagged container. A managed app is started again by the reconciler unless the app is stopped too.
func (s *Service) Stop(ctx context.Context, containerID string) error {
	if err := s.flagged(ctx, containerID); err != nil {
		return err
	}
	return s.Runtime.Stop(ctx, containerID, stopTimeout)
}

// Isolate detaches a flagged container from every network.
func (s *Service) Isolate(ctx context.Context, containerID string) error {
	if err := s.flagged(ctx, containerID); err != nil {
		return err
	}
	list, err := s.Runtime.ListByPrefix(ctx, "")
	if err != nil {
		return fmt.Errorf("threat: list containers: %w", err)
	}
	var errs []error
	for _, c := range list {
		if c.ID != containerID {
			continue
		}
		for _, n := range c.Networks {
			errs = append(errs, s.Runtime.NetworkDisconnect(ctx, n.Name, containerID, true))
		}
	}
	return errors.Join(errs...)
}
