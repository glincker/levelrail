package scheduledtask

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestRunner_CloseRun_RedactsSecretPatterns(t *testing.T) {
	tests := []struct {
		name    string
		res     result
		leak    string
		keeping string
	}{
		{"assignment", result{output: "password=fake-pw-1\ndone"}, "fake-pw-1", "done"},
		{"url credentials", result{output: "dial postgres://app:fake-pw-2@db:5432/x"}, "fake-pw-2", "@db:5432/x"}, //nolint:gosec // G101: fake credential to redact
		{"bearer header", result{output: "Authorization: Bearer fake.tok.3\ndone"}, "fake.tok.3", "done"},
		{"secret flag", result{output: "run --token fake-tok-4 now"}, "fake-tok-4", "now"},
		{"message only", result{message: "exec failed: api_key=fake-key-5"}, "fake-key-5", "exec failed"},
		{"known value", result{output: "saw fake-known-6 here", secrets: []string{"fake-known-6"}}, "fake-known-6", "here"},
		{"exec cap cuts name", result{output: "[output truncated, showing the last 64 bytes]\nword=fake-cut-7\ndone"}, "fake-cut-7", "done"},
		{"fresh cap cuts value", result{output: docker.OutputTruncatedMarker + "ke-cut-8\ndone"}, "ke-cut-8", "done"},
		{"cap leaves one cut line", result{output: docker.OutputTruncatedMarker + "ke-cut-9"}, "ke-cut-9", "[output truncated"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			runs := &fakeRunStore{}
			r := newTestRunner(&fakeAppStore{}, runs, &fakeRuntime{}, nil)
			res := tc.res
			res.status = store.ScheduledTaskStatusFailed
			if err := r.closeRun(context.Background(), testTask(), Trigger{}, "", time.Time{}, res); err != nil {
				t.Fatalf("closeRun() error = %v", err)
			}
			calls := runs.snapshot()
			if len(calls) != 1 {
				t.Fatalf("calls = %d, want 1", len(calls))
			}
			if got := calls[0].output; strings.Contains(got, tc.leak) || !strings.Contains(got, tc.keeping) {
				t.Errorf("output = %q, want %q gone and %q kept", got, tc.leak, tc.keeping)
			}
		})
	}
}
