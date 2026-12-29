package api

import (
	"context"
	"sync"

	"github.com/glincker/levelrail/internal/backup"
)

type backupHealthMemoKey struct{}

type backupHealthMemo struct {
	once sync.Once
	rows []backup.ResourceHealth
	err  error
}

// withBackupHealthMemo makes one feed compute build backup health once. Never reuse it across requests.
func withBackupHealthMemo(ctx context.Context) context.Context {
	// ref: 772265abbd60
	return context.WithValue(ctx, backupHealthMemoKey{}, &backupHealthMemo{})
}

// backupHealth returns the memoized rows when ctx carries a memo. Callers must not change them.
func (rt *Router) backupHealth(ctx context.Context) ([]backup.ResourceHealth, error) {
	m, ok := ctx.Value(backupHealthMemoKey{}).(*backupHealthMemo)
	if !ok {
		return rt.backupProtection.Health(ctx)
	}
	m.once.Do(func() { m.rows, m.err = rt.backupProtection.Health(ctx) })
	return m.rows, m.err
}
