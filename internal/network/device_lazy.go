package network

// This file: a Mesh that creates the real device only when there is a peer to talk to.

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
)

// lazyMesh holds off on the WireGuard device, and its packet buffers, until the first config with a peer.
type lazyMesh struct {
	create func(ctx context.Context) (Mesh, error)

	mu     sync.Mutex
	inner  Mesh // nil until the first peer
	closed bool
	last   DeviceConfig
}

// NewLazyDevice is NewDevice deferred to the first Apply that carries a peer. A host that cannot mesh is reported at once.
func NewLazyDevice(ctx context.Context, probe Probe, opts ...DeviceOption) (Mesh, error) {
	// ref: 0bb2dfc0dc5f
	o := deviceOptions{logger: slog.Default()}
	for _, opt := range opts {
		opt(&o)
	}
	if o.backend == "" && Detect(probe).Backend == BackendDisabled {
		return NewDevice(ctx, probe, opts...)
	}
	return &lazyMesh{create: func(ctx context.Context) (Mesh, error) {
		return NewDevice(ctx, probe, opts...)
	}}, nil
}

// Apply records a config with no peers, and creates the device on the first one that has some.
// Once created the device takes every config, so removed peers are removed from it.
func (l *lazyMesh) Apply(ctx context.Context, cfg DeviceConfig) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("network: apply mesh config for node %q: %w", cfg.NodeID, err)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return fmt.Errorf("network: apply mesh config for node %q: %w", cfg.NodeID, ErrMeshClosed)
	}
	if l.inner == nil {
		l.last = cfg
		if len(cfg.Peers) == 0 {
			return nil
		}
		inner, err := l.create(ctx)
		if err != nil {
			return fmt.Errorf("network: create mesh device for node %q: %w", cfg.NodeID, err)
		}
		l.inner = inner
	}
	return l.inner.Apply(ctx, cfg)
}

// Status reports the device once it exists. Before that it has no interface and no address.
func (l *lazyMesh) Status(ctx context.Context) (Status, error) {
	if err := ctx.Err(); err != nil {
		return Status{}, fmt.Errorf("network: mesh status: %w", err)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return Status{}, fmt.Errorf("network: mesh status: %w", ErrMeshClosed)
	}
	if l.inner != nil {
		return l.inner.Status(ctx)
	}
	st := Status{Backend: BackendUserspace, ListenPort: l.last.ListenPort}
	if !l.last.PrivateKey.IsZero() {
		pub, err := l.last.PrivateKey.PublicKey()
		if err != nil {
			return Status{}, fmt.Errorf("network: mesh status: %w", err)
		}
		st.PublicKey = pub
	}
	return st, nil
}

// Close closes the device if one was created. Idempotent.
func (l *lazyMesh) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	l.closed = true
	l.last = DeviceConfig{}
	if l.inner == nil {
		return nil
	}
	return l.inner.Close()
}
