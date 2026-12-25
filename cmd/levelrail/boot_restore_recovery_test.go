package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

type settlesOnTry struct{ tries, good int }

func (s *settlesOnTry) RecoverInterruptedRuns(context.Context, time.Time) (map[string]int64, error) {
	if s.tries++; s.tries < s.good {
		return nil, errors.New("database is locked")
	}
	return map[string]int64{"restore_history": 1}, nil
}

func TestRecoverInterruptedRestores_RetriesAFailedSettle(t *testing.T) {
	db := &settlesOnTry{good: 2}
	recoverInterruptedRestores(context.Background(), db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if db.tries != 2 {
		t.Errorf("tries = %d, want 2", db.tries)
	}
}
