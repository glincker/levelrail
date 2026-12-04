//go:build !windows

package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
)

func TestRun_JobsRunWaitInterrupt(t *testing.T) {
	for _, tc := range []struct {
		name    string
		extra   []string
		cancels int32
		want    string
	}{
		{"cancels", nil, 1, "cancelled job job_1"},
		{"keeps running", []string{"--keep-running-on-interrupt"}, 0, "jobs cancel job_1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cancels, polls atomic.Int32
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case strings.HasSuffix(r.URL.Path, "/cancel"):
					cancels.Add(1)
				case r.Method == http.MethodGet && polls.Add(1) == 1:
					_ = syscall.Kill(syscall.Getpid(), syscall.SIGTERM)
				}
				w.WriteHeader(http.StatusAccepted)
				_, _ = w.Write([]byte(`{"id":"job_1","app":"web","state":"Running"}`))
			}))
			t.Cleanup(api.Close)
			var so, se bytes.Buffer
			args := append([]string{"jobs", "run", "web", "--command", "true", "--wait", "--poll", "10ms", "--token", "t", "--api-url", api.URL}, tc.extra...)
			if code := run("levelrail-cli-test", args, &so, &se, envMap()); code != exitInterrupted {
				t.Fatalf("exit = %d, stderr %s", code, se.String())
			}
			if cancels.Load() != tc.cancels || !strings.Contains(se.String(), tc.want) {
				t.Fatalf("cancels = %d, stderr %q", cancels.Load(), se.String())
			}
		})
	}
}
