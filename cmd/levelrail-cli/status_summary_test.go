package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/clistyle"
)

type statusFake struct {
	deploysCode int
	appName     string
}

func (f statusFake) server(t *testing.T) *httptest.Server {
	t.Helper()
	name := f.appName
	if name == "" {
		name = "broken-app"
	}
	now := time.Now().UTC()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/system/status", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"docker_connected":true,"engine_kind":"docker","secrets_configured":true}`))
	})
	mux.HandleFunc("/api/v1/updates", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"current_version":"v1.6.0"}`))
	})
	mux.HandleFunc("/api/v1/apps", func(w http.ResponseWriter, _ *http.Request) {
		b, _ := json.Marshal([]map[string]any{
			{"name": "web", "status": map[string]string{"label": "Healthy", "variant": "success"}},
			{"name": name, "status": map[string]string{"label": "Failing", "variant": "destructive"}},
			{"name": "old", "status": map[string]string{"label": "Stopped", "variant": "secondary"}},
			{"name": "rolling", "status": map[string]string{"label": "Deploying", "variant": "warning"}},
		})
		_, _ = w.Write(b)
	})
	mux.HandleFunc("/api/v1/deployments", func(w http.ResponseWriter, _ *http.Request) {
		if f.deploysCode != 0 {
			http.Error(w, "boom", f.deploysCode)
			return
		}
		b, _ := json.Marshal(map[string]any{"items": []map[string]any{
			{"id": "d1234567890", "app": "web", "status": "succeeded", "started_at": now.Add(-3 * time.Minute)},
			{"id": "d2222222222", "app": name, "status": "failed", "started_at": now.Add(-2 * time.Hour)},
		}})
		_, _ = w.Write(b)
	})
	mux.HandleFunc("/api/v1/alert-history", func(w http.ResponseWriter, _ *http.Request) {
		b, _ := json.Marshal([]map[string]any{
			{"id": "1", "at": now.Add(-10 * time.Minute), "rule_id": "r1", "rule_name": "HighCPU", "severity": "warning", "event": "fired"},
			{"id": "2", "at": now.Add(-20 * time.Minute), "rule_id": "r2", "rule_name": "DiskFull", "severity": "critical", "event": "fired"},
			{"id": "3", "at": now.Add(-30 * time.Minute), "rule_id": "r3", "rule_name": "Old", "severity": "info", "event": "fired"},
			{"id": "4", "at": now.Add(-5 * time.Minute), "rule_id": "r3", "rule_name": "Old", "severity": "info", "event": "resolved"},
		})
		_, _ = w.Write(b)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func runStatusCLI(t *testing.T, srv *httptest.Server, extra ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	args := append([]string{"status", "--api-url", srv.URL, "--token", "t"}, extra...)
	code := run("levelrail-cli-test", args, &out, &errb, envMap())
	return code, out.String(), errb.String()
}

func TestStatus_SummarySections(t *testing.T) {
	code, out, errs := runStatusCLI(t, statusFake{}.server(t))
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	for _, want := range []string{"Server", "v1.6.0", "1 running, 1 deploying, 1 failed, 1 stopped", "! broken-app", "Deploys", "succeeded", "3m ago", "2 firing", "critical", "DiskFull", "next: levelrail-cli-test logs broken-app", "next: levelrail-cli-test alerts inbox"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Old") {
		t.Errorf("resolved alert listed as firing:\n%s", out)
	}
	if strings.Index(out, "DiskFull") > strings.Index(out, "HighCPU") {
		t.Errorf("critical must sort before warning:\n%s", out)
	}
}

func TestStatus_SectionFailureDegrades(t *testing.T) {
	code, out, errs := runStatusCLI(t, statusFake{deploysCode: http.StatusForbidden}.server(t))
	if code != exitOK {
		t.Fatalf("a failing section must not fail the command: exit %d %s", code, errs)
	}
	if !strings.Contains(out, "unavailable (http 403)") || !strings.Contains(out, "1 failed") {
		t.Errorf("want degraded deploys and intact apps:\n%s", out)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusBadGateway) }))
	defer srv.Close()
	if code, _, _ := runStatusCLI(t, srv); code == exitOK {
		t.Errorf("an unreachable server must exit non zero")
	}
}

func TestStatus_JSONShape(t *testing.T) {
	code, out, _ := runStatusCLI(t, statusFake{deploysCode: http.StatusForbidden}.server(t), "--json")
	if code != exitOK {
		t.Fatalf("exit %d", code)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, out)
	}
	for _, k := range []string{"server", "apps", "deploys", "alerts", "errors"} {
		if _, ok := got[k]; !ok {
			t.Errorf("missing key %q", k)
		}
	}
	var apps struct {
		Counts    map[string]int
		Unhealthy []map[string]string
	}
	_ = json.Unmarshal(got["apps"], &apps)
	if apps.Counts["failed"] != 1 || len(apps.Unhealthy) != 1 {
		t.Errorf("apps = %+v", apps)
	}
	if string(got["deploys"]) != "[]" || !strings.Contains(string(got["errors"]), "deploys") {
		t.Errorf("deploys=%s errors=%s", got["deploys"], got["errors"])
	}
}

func TestStatus_WatchRefusesWithoutTTY(t *testing.T) {
	code, out, errs := runStatusCLI(t, statusFake{}.server(t), "--watch")
	if code != exitUsage || out != "" || !strings.Contains(errs, "terminal") || !strings.Contains(errs, "--json") {
		t.Errorf("code=%d out=%q err=%q", code, out, errs)
	}
	fetched := false
	d := statusDeps{now: time.Now, tty: true, sleep: func(context.Context, time.Duration) bool { return false }}
	prev := ciMode
	ciMode = true
	defer func() { ciMode = prev }()
	var o, e bytes.Buffer
	rc := runStatusWatch(context.Background(), &o, &e, d, statusConfig{maxBackoff: time.Minute}, 2*time.Second, false, clistyle.New(clistyle.ModeNone, false), "lr",
		func(context.Context) (statusSummary, error) { fetched = true; return statusSummary{}, nil })
	if rc != exitUsage || fetched || o.Len() != 0 {
		t.Errorf("CI mode must refuse before fetching: rc=%d fetched=%v", rc, fetched)
	}
}

func TestStatus_WatchBacksOffAndMarksStale(t *testing.T) {
	prev := ciMode
	ciMode = false
	defer func() { ciMode = prev }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clock := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	var waits []time.Duration
	d := statusDeps{
		tty: true,
		now: func() time.Time { return clock },
		sleep: func(_ context.Context, w time.Duration) bool {
			waits = append(waits, w)
			clock = clock.Add(w)
			if len(waits) == 4 {
				cancel()
				return false
			}
			return true
		},
	}
	calls := 0
	fetch := func(context.Context) (statusSummary, error) {
		calls++
		if calls == 1 {
			return statusSummary{Server: statusServer{Host: "h", Health: "ok"}, Apps: statusApps{Counts: map[string]int{}}, Errors: map[string]string{}}, nil
		}
		return statusSummary{}, errors.New("connection refused")
	}
	var out, errb bytes.Buffer
	if rc := runStatusWatch(ctx, &out, &errb, d, statusConfig{maxBackoff: 10 * time.Second}, time.Second, false, clistyle.New(clistyle.ModeNone, false), "lr", fetch); rc != exitOK {
		t.Fatalf("rc %d %s", rc, errb.String())
	}
	want := []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 10 * time.Second}
	for i := range want {
		if waits[i] != want[i] {
			t.Errorf("waits = %v, want %v (interval clamps to 2s, doubles, caps)", waits, want)
			break
		}
	}
	s := out.String()
	if !strings.Contains(s, "STALE") || !strings.Contains(s, "unreachable") || !strings.HasSuffix(s, "\x1b[?25h") || !strings.HasPrefix(s, "\x1b[?25l") {
		t.Errorf("want stale marker and cursor restore:\n%q", s)
	}
}

func TestStatus_Fits80ColumnsAndNoColorSignals(t *testing.T) {
	long := "x" + strings.Repeat("long-name-", 8) + "\x1b[31mé"
	_, out, _ := runStatusCLI(t, statusFake{appName: long}.server(t))
	if strings.Contains(out, "\x1b") {
		t.Errorf("escape bytes leaked into output:\n%q", out)
	}
	summary := out[:strings.Index(out, "\n\n")]
	for _, line := range strings.Split(summary, "\n") {
		if len(line) > 80 {
			t.Errorf("line over 80 columns (%d): %q", len(line), line)
		}
	}
	if !strings.Contains(summary, "! x") || !strings.Contains(summary, "failed") || !strings.Contains(summary, "firing") {
		t.Errorf("meaning must be carried by words and symbols:\n%s", summary)
	}
}

func TestStatus_ExistingBehaviorUnchanged(t *testing.T) {
	_, out, _ := runStatusCLI(t, statusFake{}.server(t))
	for _, want := range []string{"secrets configured:  true", "telemetry configured: false", "alerts configured:   false", "server version:      v1.6.0 (cli "} {
		if !strings.Contains(out, want) {
			t.Errorf("legacy line %q missing:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "connected") {
		t.Errorf("engine line missing:\n%s", out)
	}
}
