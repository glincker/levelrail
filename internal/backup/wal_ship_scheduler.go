package backup

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/store"
)

// WALShipStatus is the outcome of the most recent shipping pass for one
// database, shown by "pitr status".
type WALShipStatus struct {
	LastAttemptAt time.Time
	LastSuccessAt time.Time
	LastError     string
	// FailingSince is when the current run of failed passes began, zero after a success.
	FailingSince time.Time
	// Shipped counts segments uploaded since the control plane started.
	Shipped  int
	TargetID string
}

// WALShipStore is the store surface WALShipScheduler needs.
type WALShipStore interface {
	ListDesiredDatabases(ctx context.Context) ([]store.DesiredDatabase, error)
	ListBaseBackupHistory(ctx context.Context, databaseName string) ([]store.BaseBackupHistory, error)
}

// WALShipScheduler ships the WAL of every local PITR-enabled database to the
// target of its newest base backup on a fixed interval, bounding the data lost
// if the database host's disk dies to one interval of WAL.
type WALShipScheduler struct {
	Store   WALShipStore
	Shipper WALShipping
	// BinlogShipper handles MySQL and MariaDB databases.
	BinlogShipper WALShipping
	// OplogShipper handles MongoDB databases with oplog capture on.
	OplogShipper  *OplogShipper
	Resolve       func(ctx context.Context, targetID string) (Destination, error)
	ContainerName func(databaseName string) string
	// IsLocal reports whether a database's node is the one this control plane's
	// Docker client talks to; remote nodes are skipped.
	IsLocal func(nodeID string) bool
	Logger  *slog.Logger

	mu     sync.Mutex
	status map[string]WALShipStatus
}

// WALShipStatus returns the last shipping outcome for a database.
func (s *WALShipScheduler) WALShipStatus(databaseName string) (WALShipStatus, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.status[databaseName]
	return st, ok
}

func (s *WALShipScheduler) record(databaseName string, update func(*WALShipStatus)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status == nil {
		s.status = map[string]WALShipStatus{}
	}
	st := s.status[databaseName]
	update(&st)
	s.status[databaseName] = st
}

// Run ticks until ctx ends.
func (s *WALShipScheduler) Run(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		return nil
	}
	loop := footprint.Track("wal ship scheduler", interval)
	defer loop.Active()()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		start := time.Now()
		s.Tick(ctx)
		loop.Observe(start, nil)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

// Tick runs one shipping pass over every eligible database.
func (s *WALShipScheduler) Tick(ctx context.Context) {
	dbs, err := s.Store.ListDesiredDatabases(ctx)
	if err != nil {
		s.log().Error("backup: wal ship: list databases failed", slog.String("error", err.Error()))
		return
	}
	for _, d := range dbs {
		if ctx.Err() != nil {
			return
		}
		if d.Engine == store.EngineMongoDB {
			s.shipOplog(ctx, d)
			continue
		}
		if !d.PITREnabled || (s.IsLocal != nil && !s.IsLocal(d.NodeID)) {
			continue
		}
		switch d.Engine {
		case store.EnginePostgres:
			s.shipOne(ctx, d, s.Shipper)
		case store.EngineMySQL, store.EngineMariaDB:
			if s.BinlogShipper != nil {
				s.shipOne(ctx, d, s.BinlogShipper)
			}
		}
	}
}

func (s *WALShipScheduler) shipOne(ctx context.Context, d store.DesiredDatabase, shipper WALShipping) {
	name := d.Name
	history, err := s.Store.ListBaseBackupHistory(ctx, name)
	if err != nil {
		s.log().Error("backup: wal ship: list base backups failed", slog.String("database", name), slog.String("error", err.Error()))
		return
	}
	targetID := ""
	for _, h := range history {
		if h.Status == store.BackupStatusSucceeded {
			targetID = h.TargetID
			break
		}
	}
	if targetID == "" {
		return
	}

	s.ship(ctx, d, targetID, d.WALKeyRoot(), shipper)
}

func (s *WALShipScheduler) ship(ctx context.Context, d store.DesiredDatabase, targetID, root string, shipper WALShipping) {
	name := d.Name
	now := time.Now().UTC()
	dest, err := s.Resolve(ctx, targetID)
	var n int
	if err == nil {
		n, err = shipper.Ship(ctx, dest, root, s.ContainerName(name))
	}
	s.record(name, func(st *WALShipStatus) {
		st.LastAttemptAt = now
		st.TargetID = targetID
		if err != nil {
			st.LastError = err.Error()
			if st.FailingSince.IsZero() {
				st.FailingSince = now
			}
			return
		}
		st.LastError = ""
		st.FailingSince = time.Time{}
		st.LastSuccessAt = now
		st.Shipped += n
	})
	if err != nil {
		s.log().Warn("backup: wal ship failed", slog.String("database", name), slog.String("error", err.Error()))
	}
}

func (s *WALShipScheduler) log() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}
