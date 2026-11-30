package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

var watchT0 = time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)

func wev(id, phase, kind, status, detail string, at time.Duration) apiclient.DeployEvent {
	return apiclient.DeployEvent{ID: id, Phase: phase, Kind: kind, Status: status, Detail: detail, At: watchT0.Add(at), Title: id}
}

func wlog(id, phase, line string, at time.Duration) apiclient.DeployEvent {
	return wev(id, phase, eventKindLog, "info", line, at)
}

func msgOf(e apiclient.DeployEvent) apiclient.DeployEventMessage {
	return apiclient.DeployEventMessage{Type: msgEvent, Event: &e}
}

func snap(app string) apiclient.DeployEventMessage {
	return apiclient.DeployEventMessage{Type: msgSnapshot, Timeline: &apiclient.DeployEventTimeline{App: app}}
}

func endMsg(verdict string) apiclient.DeployEventMessage {
	return apiclient.DeployEventMessage{Type: msgEnd, Verdict: verdict}
}

// fakeWatch plays one script per Stream call; a script returning nil without an end message is a clean drop.
type fakeWatch struct {
	scripts     []func(ctx context.Context, send func(apiclient.DeployEventMessage) error) error
	calls       int
	resultCalls int
	result      watchResult
}

func (f *fakeWatch) Stream(ctx context.Context, _ string, fn func(apiclient.DeployEventMessage) error) error {
	i := f.calls
	f.calls++
	if i >= len(f.scripts) {
		i = len(f.scripts) - 1
	}
	err := f.scripts[i](ctx, fn)
	if errors.Is(err, errTimelineEnd) {
		return nil
	}
	return err
}

func (f *fakeWatch) Result(context.Context, string, string) (watchResult, error) {
	f.resultCalls++
	return f.result, nil
}

func play(msgs ...apiclient.DeployEventMessage) func(context.Context, func(apiclient.DeployEventMessage) error) error {
	return func(_ context.Context, send func(apiclient.DeployEventMessage) error) error {
		for _, m := range msgs {
			if err := send(m); err != nil {
				return err
			}
		}
		return nil
	}
}

func testWatchCfg(out *bytes.Buffer, tty bool) watchConfig {
	return watchConfig{Prog: "lrail", Out: out, Err: out, TTY: tty, Width: 100, FailTail: 2, Timeout: time.Minute,
		BackoffBase: time.Second, BackoffMax: 4 * time.Second, Retries: 5,
		Sleep: func(context.Context, time.Duration) error { return nil }}
}

func buildThenPush() []apiclient.DeployEventMessage {
	return []apiclient.DeployEventMessage{
		snap("web"),
		msgOf(wlog("1", "build", "step one", 0)),
		msgOf(wlog("2", "build", "step two", 10*time.Second)),
		msgOf(wlog("3", "build", "step three", 20*time.Second)),
		msgOf(wlog("4", "push", "pushing layer", 42*time.Second)),
		endMsg("succeeded"),
	}
}

func TestDeployWatch_FoldsFinishedPhaseOnTTY(t *testing.T) {
	var out bytes.Buffer
	src := &fakeWatch{scripts: []func(context.Context, func(apiclient.DeployEventMessage) error) error{play(buildThenPush()...)}}
	runDeployWatch(context.Background(), testWatchCfg(&out, true), src, "dep12345678")
	got := out.String()
	if !strings.Contains(got, "✓ building 42s (3 lines)") {
		t.Fatalf("folded line missing:\n%q", got)
	}
	if !strings.Contains(got, "\x1b[4A") {
		t.Fatalf("expected the 4 line region to be erased:\n%q", got)
	}
	ph := foldWatchEvents([]apiclient.DeployEvent{wlog("1", "build", "a", 0), wlog("2", "push", "b", time.Second)}, true)
	if len(ph) != 2 || ph[0].State != "done" || len(ph[0].Lines) != 1 {
		t.Fatalf("pure fold wrong: %+v", ph)
	}
}

func TestDeployWatch_PlainOutsideTTY(t *testing.T) {
	var out bytes.Buffer
	src := &fakeWatch{scripts: []func(context.Context, func(apiclient.DeployEventMessage) error) error{play(buildThenPush()...)}}
	runDeployWatch(context.Background(), testWatchCfg(&out, false), src, "dep12345678")
	got := out.String()
	for _, want := range []string{"[building] step one", "[building] step three", "[building] ok 42s (3 lines)", "[pushing] pushing layer"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\x1b") {
		t.Fatalf("plain output must carry no escapes: %q", got)
	}
}

func TestDeployWatch_FailureVerdictShowsPhaseAndExplainHint(t *testing.T) {
	if len(registeredErrorCodes) == 0 {
		t.Skip("no registered codes")
	}
	code := registeredErrorCodes[0].Code
	var out bytes.Buffer
	failed := wev("5", "build", "event", eventStatusFailed, "exit status 2", 30*time.Second)
	src := &fakeWatch{
		scripts: []func(context.Context, func(apiclient.DeployEventMessage) error) error{play(snap("web"),
			msgOf(wlog("1", "build", "first", 0)), msgOf(wlog("2", "build", "second", time.Second)), msgOf(wlog("3", "build", "boom line", 2*time.Second)),
			msgOf(failed), endMsg("failed"))},
		result: watchResult{Failure: &apiclient.DeployFailure{Code: code, Cause: "the build broke"}},
	}
	res := runDeployWatch(context.Background(), testWatchCfg(&out, false), src, "dep12345678")
	got := out.String()
	if res.Code != exitDeployNotHealthy {
		t.Fatalf("exit %d", res.Code)
	}
	for _, want := range []string{"deploy failed in building", "boom line", "next: lrail explain " + code, "lrail logs web", "lrail apps rollback web", "code      " + code} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "| first") {
		t.Fatalf("only the last %d lines belong in the verdict:\n%s", 2, got)
	}
}

func TestDeployWatch_SuccessVerdict(t *testing.T) {
	var out bytes.Buffer
	src := &fakeWatch{
		scripts: []func(context.Context, func(apiclient.DeployEventMessage) error) error{play(buildThenPush()...)},
		result:  watchResult{URLs: []string{"https://web.example.test"}, Version: "abc1234", Changed: "fix login"},
	}
	res := runDeployWatch(context.Background(), testWatchCfg(&out, false), src, "dep12345678")
	got := out.String()
	if res.Code != exitOK {
		t.Fatalf("exit %d", res.Code)
	}
	for _, want := range []string{"deploy succeeded", "web", "dep12345", "https://web.example.test", "abc1234", "fix login", "duration"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}

func TestDeployWatch_CtrlCDetachesWithoutCancelling(t *testing.T) {
	var out bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	src := &fakeWatch{scripts: []func(context.Context, func(apiclient.DeployEventMessage) error) error{
		func(c context.Context, send func(apiclient.DeployEventMessage) error) error {
			_ = send(snap("web"))
			cancel()
			<-c.Done()
			return c.Err()
		}}}
	res := runDeployWatch(ctx, testWatchCfg(&out, false), src, "dep12345678")
	got := out.String()
	if res.Code != exitWatchDetached || src.resultCalls != 0 {
		t.Fatalf("exit %d, result calls %d", res.Code, src.resultCalls)
	}
	for _, want := range []string{"keeps running", "lrail deploy --watch dep12345678", "lrail logs web --follow"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}

func TestDeployWatch_ReconnectBackoffMarksStale(t *testing.T) {
	var out bytes.Buffer
	cfg := testWatchCfg(&out, false)
	var slept []time.Duration
	cfg.Sleep = func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }
	e1 := msgOf(wlog("1", "build", "only once", 0))
	src := &fakeWatch{scripts: []func(context.Context, func(apiclient.DeployEventMessage) error) error{
		func(_ context.Context, send func(apiclient.DeployEventMessage) error) error {
			_ = send(snap("web"))
			_ = send(e1)
			return errors.New("connection reset")
		},
		play(),
		func(_ context.Context, _ func(apiclient.DeployEventMessage) error) error { return errors.New("down") },
		play(snap("web"), e1, endMsg("succeeded")),
	}}
	res := runDeployWatch(context.Background(), cfg, src, "dep12345678")
	if res.Code != exitOK {
		t.Fatalf("exit %d:\n%s", res.Code, out.String())
	}
	if len(slept) < 2 || slept[0] != time.Second || slept[1] <= 0 {
		t.Fatalf("backoff not applied: %v", slept)
	}
	for _, d := range slept {
		if d < cfg.BackoffBase || d > cfg.BackoffMax {
			t.Fatalf("sleep %s outside bounds", d)
		}
	}
	if !strings.Contains(out.String(), "stale") || strings.Count(out.String(), "only once") != 1 {
		t.Fatalf("want a stale note and no duplicated line:\n%s", out.String())
	}
}

func TestDeployWatch_JSONEventsOnly(t *testing.T) {
	var out, errBuf bytes.Buffer
	cfg := testWatchCfg(&out, false)
	cfg.JSON, cfg.Err = true, &errBuf
	src := &fakeWatch{scripts: []func(context.Context, func(apiclient.DeployEventMessage) error) error{play(buildThenPush()...)}}
	runDeployWatch(context.Background(), cfg, src, "dep12345678")
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	var last map[string]any
	for _, l := range lines {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("non JSON line %q", l)
		}
		last = m
	}
	if last["type"] != "verdict" || len(lines) < 3 {
		t.Fatalf("want phase objects then a verdict, got:\n%s", out.String())
	}
}

func TestDeployWatch_StripsEscapesFromServerText(t *testing.T) {
	var out bytes.Buffer
	evil := "\x1b[31mred\x1b[0m\x1b]0;pwned\x07 ok\x00\r\x1b[2J"
	src := &fakeWatch{scripts: []func(context.Context, func(apiclient.DeployEventMessage) error) error{play(snap("we\x1b[2Jb"), msgOf(wlog("1", "build", evil, 0)), endMsg("succeeded"))}}
	runDeployWatch(context.Background(), testWatchCfg(&out, false), src, "dep12345678")
	got := out.String()
	if strings.ContainsAny(got, "\x1b\x00\r\x07") || !strings.Contains(got, "red ok") || strings.Contains(got, "pwned") {
		t.Fatalf("server text not sanitized: %q", got)
	}
}

func TestDeployWatch_TimeoutExitCode(t *testing.T) {
	var out bytes.Buffer
	cfg := testWatchCfg(&out, false)
	cfg.Timeout = 20 * time.Millisecond
	src := &fakeWatch{scripts: []func(context.Context, func(apiclient.DeployEventMessage) error) error{
		func(c context.Context, send func(apiclient.DeployEventMessage) error) error {
			_ = send(snap("web"))
			<-c.Done()
			return c.Err()
		}}}
	res := runDeployWatch(context.Background(), cfg, src, "dep12345678")
	if res.Code != exitDeployTimeout || !strings.Contains(out.String(), "timed out") || !strings.Contains(out.String(), "deploy --watch dep12345678") {
		t.Fatalf("exit %d:\n%s", res.Code, out.String())
	}
}
