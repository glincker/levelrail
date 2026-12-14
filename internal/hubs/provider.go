// Package hubs is the plug-in seam for provider hubs: a Provider interface and an ID-ordered Registry.
package hubs

import (
	"context"
	"errors"
	"slices"
	"sort"
	"sync"
	"time"
)

// Status values shared by every provider hub.
const (
	StatusOK           = "ok"
	StatusDegraded     = "degraded"
	StatusDisconnected = "disconnected"
)

// ErrUnsupported is returned by a provider for an action it does not offer.
var ErrUnsupported = errors.New("hub action not supported")

// Status is the provider-neutral summary one hub reports.
type Status struct {
	ID        string     `json:"id"`
	Connected bool       `json:"connected"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	Features  []string   `json:"features,omitempty"`
	Status    string     `json:"status"`
	Error     string     `json:"error,omitempty"`
	// Root only: readers get state alone, so the counters stay out of their response.
	Summary map[string]int `json:"summary,omitempty"`
}

// Degrade keeps the first degraded reason, so a token problem is not hidden by a store error.
func (s *Status) Degrade(msg string) {
	// ref: 4e4e43941881
	if s.Status == StatusOK {
		s.Status, s.Error = StatusDegraded, msg
	}
}

// Provider is one pluggable hub. Status reads stored state only, never a live provider call.
type Provider interface {
	ID() string
	Status(ctx context.Context, full bool) Status
	InventoryKinds() []string
	Sync(ctx context.Context) error
	Drift(ctx context.Context) (int, error)
}

// Reverter is an optional capability for hubs that can undo a change they made.
type Reverter interface {
	Revert(ctx context.Context, changeID string) error
}

// StepUpActions is an optional capability listing actions that need a fresh confirmation.
type StepUpActions interface {
	StepUpActions() []string
}

// Registry holds providers by ID.
type Registry struct {
	mu        sync.RWMutex
	providers map[string]Provider
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	// ref: 0f7a3c91d2b4
	return &Registry{providers: map[string]Provider{}}
}

// Register adds or replaces the provider under its ID.
func (r *Registry) Register(p Provider) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.providers[p.ID()] = p
}

// Get returns the provider registered under id.
func (r *Registry) Get(id string) (Provider, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.providers[id]
	return p, ok
}

// List returns providers ordered by ID so responses are stable.
func (r *Registry) List() []Provider {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Provider, 0, len(r.providers))
	for _, p := range r.providers {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID() < out[j].ID() })
	return out
}

// SupportsKind reports whether the provider syncs the given inventory kind.
func SupportsKind(p Provider, kind string) bool {
	return slices.Contains(p.InventoryKinds(), kind)
}
