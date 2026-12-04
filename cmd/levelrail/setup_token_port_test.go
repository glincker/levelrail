package main

import (
	"context"
	"io"
	"log/slog"
	"testing"
)

func TestRunningHTTPAddrUsesRecordedListener(t *testing.T) {
	t.Setenv("APP_HTTP_ADDR", "")
	dir := t.TempDir()
	recordListenAddr(slog.New(slog.NewTextHandler(io.Discard, nil)), dir, "127.0.0.1:9911")
	if got := listenPort(runningHTTPAddr(context.Background(), dir)); got != "9911" {
		t.Fatalf("port = %s, want 9911", got)
	}
}
