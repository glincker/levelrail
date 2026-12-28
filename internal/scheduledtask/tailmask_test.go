package scheduledtask

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

func TestTailCappedWriterNeverLeaksSecretAtCapBoundary(t *testing.T) {
	secret := "tailcap-secret-value-9876"
	secretmask.Add(secret)
	w := newTailCappedWriter(40)
	_, _ = w.Write([]byte(strings.Repeat("x", 100) + " key=" + secret[:10]))
	_, _ = w.Write([]byte(secret[10:] + " end-of-output-marker"))
	got := w.String()
	if strings.Contains(got, "tailcap") || strings.Contains(got, "9876") || strings.Contains(got, "secret-value") {
		t.Fatalf("leak: %q", got)
	}
	if !strings.Contains(got, "end-of-output-marker") {
		t.Fatalf("surrounding text lost: %q", got)
	}
}

func TestTailCappedWriterCutInsideSecretHead(t *testing.T) {
	secret := "headcut-secret-value-4321"
	secretmask.Add(secret)
	w := newTailCappedWriter(30)
	_, _ = w.Write([]byte("k=" + secret + strings.Repeat(".", 25)))
	got := w.String()
	if strings.Contains(got, "4321") || strings.Contains(got, "value") {
		t.Fatalf("fragment leaked: %q", got)
	}
}

func TestRunner_OutputCapLeavesNoEndOfJobSecret(t *testing.T) {
	const secret = "jobonly-secret-value-7788"
	specs := fakeSpecs{secrets: []string{secret}}
	body := "k=" + secret + "\n" + strings.Repeat(".", 25)

	t.Run("exec", func(t *testing.T) {
		apps := &fakeAppStore{svc: store.DesiredService{Name: "web", Image: "levelrail/web:1", ExecEnabled: true}}
		runs := &fakeRunStore{}
		r := newTestRunner(apps, runs, &fakeRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}, execReader: io.NopCloser(strings.NewReader(body))}, nil)
		r.Specs, r.OutputCapFn = specs, func(context.Context) int { return 30 }
		if err := r.Run(context.Background(), testTask()); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if got := runs.calls[0].output; strings.Contains(got, "7788") || !strings.Contains(got, ".....") {
			t.Errorf("output = %q, want no part of the secret", got)
		}
		// Before the run is closed, which masks once more.
		rt := &fakeRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}, execReader: io.NopCloser(strings.NewReader(body))}
		res := r.attemptExec(context.Background(), context.Background(), testTask(), &apps.svc, rt, time.Minute, result{})
		if strings.Contains(res.output, "7788") || !strings.Contains(res.output, ".....") {
			t.Errorf("attempt output = %q, want no part of the secret", res.output)
		}
	})

	t.Run("fresh", func(t *testing.T) {
		native := func() *nativeRuntime {
			return &nativeRuntime{
				fakeRuntime: &fakeRuntime{},
				outcomes:    []docker.RunOutcome{{Output: docker.OutputTruncatedMarker + secret[14:] + "\ndone", OutputCaptured: true}},
			}
		}
		env := newJobEnv(t, native(), specs, nil)
		if err := env.runner.RunTrigger(context.Background(), env.task, Trigger{Kind: store.ScheduledTaskTriggerAPI}); err != nil {
			t.Fatalf("RunTrigger: %v", err)
		}
		if got := env.lastRun(t).Output; strings.Contains(got, "7788") || !strings.Contains(got, "done") {
			t.Errorf("output = %q, want no part of the secret", got)
		}
		svc := store.DesiredService{Name: "web", Image: "levelrail/web:1"}
		res := env.runner.attemptFresh(context.Background(), context.Background(), env.task, &svc, native(), "jr_direct", time.Minute, result{})
		if strings.Contains(res.output, "7788") || !strings.Contains(res.output, "done") {
			t.Errorf("attempt output = %q, want no part of the secret", res.output)
		}
	})
}

func TestRunner_HTTPBodyMasksJobSecrets(t *testing.T) {
	const secret = "httpjob-secret-value-5566"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "k="+secret+strings.Repeat(".", 25)+" token="+secret)
	}))
	defer srv.Close()

	r := httpRunner(&fakeTarget{base: srv.URL}, store.ScheduledTaskHTTP{Path: "/run"})
	r.Specs = fakeSpecs{secrets: []string{secret}}
	r.Resolver = func(string) (docker.Runtime, error) { return &fakeRuntime{}, nil }
	r.OutputCapFn = func(context.Context) int { return 50 }
	task := store.ScheduledTask{ID: "st_1", ServiceName: "web", Mode: store.ScheduledTaskModeHTTP}
	res := r.attemptHTTP(context.Background(), task, "jr_1")
	if strings.Contains(res.output, "5566") || strings.Contains(res.output, "httpjob") || !strings.Contains(res.output, "token=") {
		t.Errorf("output = %q, want the job secret masked", res.output)
	}
}
