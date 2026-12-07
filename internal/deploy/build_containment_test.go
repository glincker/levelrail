package deploy

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/build"
)

// An OOM-killed or daemon-lost build behind the real limiter must fail with a plain reason and
// never reach desired state, so the running app keeps its old container.
func TestPipeline_Deploy_LimiterBuildKilled_FailsPlainAndKeepsOldApp(t *testing.T) {
	tests := []struct {
		name       string
		inner      error
		wantMemory bool
		wantSub    string
	}{
		{"oom killed", errors.New("process did not complete successfully: exit code: 137"), true, "exceeded its memory limit"},
		{"daemon lost", errors.New("Cannot connect to the Docker daemon at unix:///var/run/docker.sock"), false, "Cannot connect to the Docker daemon"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inner := &fakeBuilder{err: tt.inner}
			lim := build.NewLimiter(inner, func(context.Context, string) build.Limits {
				return build.Limits{MaxConcurrent: 1, MemoryMB: 512}
			})
			svcStore := &fakeServiceStore{}
			p := New(lim, svcStore)
			_, err := p.Deploy(context.Background(), Request{
				ServiceName: "web", Service: dockerfileService(), SourceDir: "/repo", CommitSHA: "abc1234", ImageRepo: "levelrail/web",
			}, nil)
			if err == nil {
				t.Fatal("Deploy() error = nil, want the build failure")
			}
			if got := errors.Is(err, build.ErrBuildMemoryLimit); got != tt.wantMemory {
				t.Fatalf("memory-limit classification = %v, want %v: %v", got, tt.wantMemory, err)
			}
			if !strings.Contains(err.Error(), tt.wantSub) || !strings.Contains(err.Error(), `service "web"`) {
				t.Errorf("error = %q, want service name and %q", err, tt.wantSub)
			}
			if svcStore.saveCalls != 0 {
				t.Errorf("SaveDesiredService called %d times, want 0 so the old container stays", svcStore.saveCalls)
			}
			if w, r := lim.Queued(); w != 0 || r != 0 {
				t.Errorf("slot leaked: waiting=%d running=%d", w, r)
			}
		})
	}
}
