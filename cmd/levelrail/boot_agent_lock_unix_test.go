//go:build !windows

package main

import (
	"bytes"
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLockAgentCAGivesUpWithAReasonWhenAPeerHoldsIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), agentCALockFilename)
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	unlock, err := lockAgentCA(context.Background(), logger, path, time.Second)
	if err != nil {
		t.Fatalf("first lock: %v", err)
	}
	if _, err := lockAgentCA(context.Background(), logger, path, 300*time.Millisecond); err == nil || !strings.Contains(err.Error(), "still held") {
		t.Fatalf("second lock err = %v, want a still held error", err)
	}
	if !strings.Contains(logs.String(), "waiting for the agent CA lock") {
		t.Fatalf("no wait log line: %q", logs.String())
	}
	unlock()
	again, err := lockAgentCA(context.Background(), logger, path, time.Second)
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	again()
}
