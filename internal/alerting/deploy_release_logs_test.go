package alerting

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

type releaseFacts struct{ started time.Time }

func (f releaseFacts) ListDeployAttempts(context.Context, string) ([]store.DeployAttempt, error) {
	return []store.DeployAttempt{{ID: "dep_1", StartedAt: f.started}}, nil
}

func (releaseFacts) GetDesiredService(context.Context, string) (*store.DesiredService, error) {
	return nil, store.ErrServiceNotFound
}

type releaseList []docker.ContainerState

func (l releaseList) ListByPrefix(context.Context, string) ([]docker.ContainerState, error) {
	return l, nil
}

func TestAttachLogsQuotesOnlyTheFailingRelease(t *testing.T) {
	started := time.Now().Add(-time.Minute)
	logs := &fakeLogsSource{entries: []telemetry.LogEntry{
		{ContainerID: "old000", Message: "GET / from the running release"},
		{ContainerID: "new000", Message: "new release crashed"},
		{Message: "unattributed"},
	}}
	old := docker.ContainerState{ID: "old000full", Created: started.Add(-time.Hour)}
	fresh := docker.ContainerState{ID: "new000full", Created: started.Add(time.Second)}
	for name, tc := range map[string]struct {
		list ReleaseContainers
		want string
	}{
		"new container":    {releaseList{old, fresh}, "new release crashed"},
		"no new container": {releaseList{old}, ""},
		"no lister":        {nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			d := &DeployDispatcher{logger: slog.Default(), runtime: logs, facts: releaseFacts{started}, containers: tc.list}
			ev := DeployOutcome{AttemptID: "dep_1"}
			d.attachLogs(context.Background(), "service:web", &ev)
			if got := strings.Join(ev.LogLines, ","); got != tc.want {
				t.Fatalf("log lines = %q, want %q", got, tc.want)
			}
		})
	}
}

type lightFacts struct {
	releaseFacts
	t *testing.T
}

func (f lightFacts) ListDeployAttempts(context.Context, string) ([]store.DeployAttempt, error) {
	f.t.Error("full history read")
	return nil, nil
}

func (f lightFacts) ListDeployAttemptsLightByService(context.Context, []string) (map[string][]store.DeployAttempt, error) {
	return map[string][]store.DeployAttempt{"web": {{ID: "dep_1", Author: "Ana"}}}, nil
}

func (f lightFacts) GetDeployAttempt(context.Context, string) (*store.DeployAttempt, error) {
	return &store.DeployAttempt{ID: "dep_1", ServiceName: "web", StartedAt: f.started}, nil
}

func TestDeployMessageUsesLightReads(t *testing.T) {
	started := time.Now()
	d := &DeployDispatcher{logger: slog.Default(), facts: lightFacts{releaseFacts{started}, t}}
	ev := DeployOutcome{AttemptID: "dep_1"}
	d.fill(t.Context(), "service:web", &ev)
	if ev.Author != "Ana" {
		t.Errorf("author = %q", ev.Author)
	}
	if got, err := d.attemptStart(t.Context(), "web", "dep_1"); err != nil || !got.Equal(started) {
		t.Errorf("start = %v, %v", got, err)
	}
	if got, err := d.attemptStart(t.Context(), "other", "dep_1"); err != nil || !got.IsZero() {
		t.Errorf("another app's attempt start = %v, %v", got, err)
	}
}
