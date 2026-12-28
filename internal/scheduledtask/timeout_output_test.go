package scheduledtask

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// cutExecRuntime behaves like the Docker client: output, then a read error once the context ends.
type cutExecRuntime struct{ *fakeRuntime }

func (c cutExecRuntime) Exec(ctx context.Context, _ string, _ []string) (io.ReadCloser, error) {
	pr, pw := io.Pipe()
	go func() {
		_, _ = io.WriteString(pw, "step 1 done\n")
		<-ctx.Done()
		_ = pw.CloseWithError(errors.New("use of closed network connection"))
	}()
	return pr, nil
}

func TestRunner_ExecTimeoutKeepsPartialOutput(t *testing.T) {
	apps := &fakeAppStore{svc: store.DesiredService{Name: "web", Image: "levelrail/web:1", ExecEnabled: true}}
	runs := &fakeRunStore{}
	rt := cutExecRuntime{&fakeRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}}}
	r := newTestRunner(apps, runs, rt, nil)
	r.Timeout = 50 * time.Millisecond

	if err := r.Run(context.Background(), testTask()); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	got := runs.calls[0]
	if got.status != store.ScheduledTaskStatusTimeout {
		t.Errorf("status = %q, want %q", got.status, store.ScheduledTaskStatusTimeout)
	}
	if !strings.Contains(got.output, "step 1 done") {
		t.Errorf("output = %q, want the partial output", got.output)
	}
}

func TestRunner_HTTPTimeoutKeepsPartialResponse(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "batch 1 processed\n")
		w.(http.Flusher).Flush()
		<-release
	}))
	defer srv.Close()
	defer close(release)

	r := httpRunner(&fakeTarget{base: srv.URL}, store.ScheduledTaskHTTP{Path: "/run"})
	r.Timeout = 500 * time.Millisecond
	task := store.ScheduledTask{ID: "st_1", ServiceName: "web", Mode: store.ScheduledTaskModeHTTP}
	res := r.attemptHTTP(context.Background(), task, "jr_1")
	if res.status != store.ScheduledTaskStatusTimeout {
		t.Errorf("status = %q, want %q", res.status, store.ScheduledTaskStatusTimeout)
	}
	if !strings.Contains(res.output, "batch 1 processed") {
		t.Errorf("output = %q, want the partial response", res.output)
	}
}

// secretCutRuntime is cut off partway through printing a secret.
type secretCutRuntime struct{ *fakeRuntime }

func (c secretCutRuntime) Exec(ctx context.Context, _ string, _ []string) (io.ReadCloser, error) {
	pr, pw := io.Pipe()
	go func() {
		_, _ = io.WriteString(pw, "dump\nAPI_TOKEN=sk_live_abc")
		<-ctx.Done()
		_ = pw.CloseWithError(errors.New("use of closed network connection"))
	}()
	return pr, nil
}

func TestRunner_CutOutputDropsUnfinishedJobSecret(t *testing.T) {
	specs := fakeSpecs{secrets: []string{"", "sk_live_abcdef123456"}}

	t.Run("exec", func(t *testing.T) {
		apps := &fakeAppStore{svc: store.DesiredService{Name: "web", Image: "levelrail/web:1", ExecEnabled: true}}
		runs := &fakeRunStore{}
		r := newTestRunner(apps, runs, secretCutRuntime{&fakeRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}}}, nil)
		r.Specs, r.Timeout = specs, 50*time.Millisecond
		if err := r.Run(context.Background(), testTask()); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if got := runs.calls[0].output; !strings.Contains(got, "API_TOKEN=") || strings.Contains(got, "sk_live") {
			t.Errorf("output = %q, want the unfinished secret dropped", got)
		}
	})

	t.Run("fresh", func(t *testing.T) {
		rt := &nativeRuntime{
			fakeRuntime: &fakeRuntime{},
			outcomes:    []docker.RunOutcome{{Output: "dump\nAPI_TOKEN=sk_live_abc", OutputCaptured: true}},
			errs:        []error{context.DeadlineExceeded},
		}
		env := newJobEnv(t, rt, specs, nil)
		if err := env.runner.RunTrigger(context.Background(), env.task, Trigger{Kind: store.ScheduledTaskTriggerAPI}); err != nil {
			t.Fatalf("RunTrigger: %v", err)
		}
		if got := env.lastRun(t).Output; !strings.Contains(got, "API_TOKEN=") || strings.Contains(got, "sk_live") {
			t.Errorf("output = %q, want the unfinished secret dropped", got)
		}
	})
}

func TestRunner_HTTPBodyCutByServerIsNotSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// Fewer bytes than promised, so the client reads an unexpected EOF.
		w.Header().Set("Content-Length", "1000")
		_, _ = io.WriteString(w, "batch 1 processed\n")
	}))
	defer srv.Close()

	r := httpRunner(&fakeTarget{base: srv.URL}, store.ScheduledTaskHTTP{Path: "/run"})
	task := store.ScheduledTask{ID: "st_1", ServiceName: "web", Mode: store.ScheduledTaskModeHTTP}
	res := r.attemptHTTP(context.Background(), task, "jr_1")
	if res.status != store.ScheduledTaskStatusFailed {
		t.Errorf("status = %q, want %q", res.status, store.ScheduledTaskStatusFailed)
	}
	if !strings.Contains(res.output, "batch 1 processed") {
		t.Errorf("output = %q, want the partial response", res.output)
	}
}
