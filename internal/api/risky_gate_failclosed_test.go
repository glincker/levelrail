package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type missingOrBrokenEnv struct {
	EnvironmentStore
	err error
}

func (m missingOrBrokenEnv) GetEnvironment(context.Context, string) (store.Environment, error) {
	return store.Environment{}, m.err
}

func TestRiskyAppGateHoldsWhenEnvironmentUnreadable(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  error
		held bool
	}{
		{"read failed", errors.New("database is locked"), true},
		{"environment gone", store.ErrEnvironmentNotFound, false},
	}
	for _, tt := range tests {
		rt := &Router{environments: missingOrBrokenEnv{err: tt.err}, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
		_, held, err := rt.riskyAppGate(context.Background(), "env1")
		if held != tt.held || (err != nil) != tt.held {
			t.Errorf("%s: held = %v, err = %v, want held %v", tt.name, held, err, tt.held)
		}
	}
}
