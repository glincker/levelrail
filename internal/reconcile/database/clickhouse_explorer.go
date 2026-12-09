package database

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
)

// WithClickHouseExplorer keeps the explorer's read-only login in place. settings
// returns its query limits and how often a login that checked out is rechecked.
func WithClickHouseExplorer(password string, settings func(context.Context) (dbviewer.Limits, time.Duration)) Option {
	// ref: da50d2e20f02
	return func(c *Controller) {
		c.clickhouseExplorerPassword, c.clickhouseExplorerSettings = password, settings
	}
}

// ensureClickHouseExplorer repairs restores and drift. A failure leaves the
// database ready; only the explorer refuses.
func (c *Controller) ensureClickHouseExplorer(ctx context.Context, res reconcile.Result) {
	if c.clickhouseExplorerPassword == "" || c.clickhouseExplorerSettings == nil {
		return
	}
	if c.clickhouseCreds != nil && ClickHouseIdent(c.clickhouseCreds.Username) == dbviewer.ExplorerRole {
		return // replacing that name would replace the admin
	}
	if len(res.Conditions) == 0 || res.Conditions[0].Status != reconcile.ConditionTrue {
		c.shared.forgetExplorer(c.dbName) // whatever brings it back may change its users
		return
	}
	name := containerName(c.dbName)
	state, err := c.runtime.InspectByName(ctx, name)
	if err != nil || state == nil || !state.Running {
		c.shared.forgetExplorer(c.dbName)
		return
	}
	lim, every := c.clickhouseExplorerSettings(ctx)
	sum := sha256.Sum256([]byte(fmt.Sprint(state.ID, c.startedAt(ctx, name), lim, c.clickhouseExplorerPassword)))
	key := hex.EncodeToString(sum[:])
	if c.shared.explorerChecked(c.dbName, key, c.clock(), every) {
		return
	}
	changed, err := dbviewer.EnsureClickHouseReader(ctx, c.runtime, state.ID, c.clickhouseExplorerPassword, lim)
	if err != nil {
		slog.WarnContext(ctx, "clickhouse explorer user not ready",
			slog.String("database", c.dbName), slog.String("error", err.Error()))
		if !errors.Is(err, dbviewer.ErrClickHouseForeignUser) {
			return // transient failures retry on the next pass
		}
	}
	c.shared.setExplorerChecked(c.dbName, key, c.clock())
	if changed {
		slog.InfoContext(ctx, "clickhouse explorer user created or repaired", slog.String("database", c.dbName))
	}
}

// startedAt changes on a restart; zero where the transport cannot report it.
func (c *Controller) startedAt(ctx context.Context, name string) int64 {
	inspector, ok := c.runtime.(docker.ExitStateInspector)
	if !ok {
		return 0
	}
	st, err := inspector.InspectExitState(ctx, name)
	if err != nil || st == nil {
		return 0
	}
	return st.StartedAt.UnixNano()
}

type explorerCheck struct {
	key string
	at  time.Time
}

func (s *SharedState) explorerChecked(name, key string, now time.Time, every time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	check, ok := s.explorers[name]
	return ok && check.key == key && now.Sub(check.at) < every
}

func (s *SharedState) setExplorerChecked(name, key string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.explorers[name] = explorerCheck{key: key, at: now}
}

func (s *SharedState) forgetExplorer(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.explorers, name)
}
