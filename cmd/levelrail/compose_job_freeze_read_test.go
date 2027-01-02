package main

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type memberReadFails struct {
	composeJobStore
	err error
}

func (m memberReadFails) GetDesiredService(context.Context, string) (*store.DesiredService, error) {
	return nil, m.err
}

func TestComposeJobFreezeReason_MemberReadError(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"not found runs", store.ErrServiceNotFound, ""},
		{"read error skips", errors.New("read failed"), "skipped: freeze check failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := composeJobFreezeReason(context.Background(), memberReadFails{err: tc.err}, slog.New(slog.DiscardHandler), "stack-web", time.Now())
			if got != tc.want {
				t.Fatalf("reason = %q, want %q", got, tc.want)
			}
		})
	}
}
