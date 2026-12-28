package hostbaseline

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// SnapshotStore records a server's latest snapshot.
type SnapshotStore interface {
	SaveNodeSnapshot(ctx context.Context, nodeID string, s store.NodeSnapshot, at time.Time) error
}

// Settings reads the live snapshot interval.
type Settings interface {
	Duration(ctx context.Context, key string) time.Duration
}

// Loop snapshots the main server. NodeID names its row in the nodes table, or is store.LocalNodeBaselineID.
type Loop struct {
	Store    SnapshotStore
	Settings Settings
	Logger   *slog.Logger
	NodeID   string
	// Root is the filesystem root to read, "/" when empty.
	Root string
}

// Run saves a snapshot now and then every interval until ctx ends.
func (l Loop) Run(ctx context.Context) {
	// ref: 6669a1b0c053
	for {
		if err := l.save(ctx); err != nil {
			l.Logger.Warn("hostbaseline: save snapshot failed", slog.String("node_id", l.NodeID), slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		// Read each round, so a changed setting applies without a restart.
		case <-time.After(l.Settings.Duration(ctx, runtimesettings.KeyNodesBaselineInterval)):
		}
	}
}

func (l Loop) save(ctx context.Context) error {
	root := l.Root
	if root == "" {
		root = "/"
	}
	snapshot := Collect(root)
	// A container sees its own /etc, not the server's, so nothing read there is evidence.
	if contained(root) {
		for name := range snapshot {
			snapshot[name] = store.NodeBaselineSection{}
		}
	}
	return l.Store.SaveNodeSnapshot(ctx, l.NodeID, snapshot, time.Now())
}

func contained(root string) bool {
	for _, marker := range []string{".dockerenv", "run/.containerenv"} {
		if _, err := os.Stat(filepath.Join(root, marker)); err == nil {
			return true
		}
	}
	return false
}
