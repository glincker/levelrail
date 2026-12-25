package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestFinishNotify(t *testing.T) {
	tests := []struct {
		name, goos, app, wantBin, wantTitle string
		code                                int
		runErr                              error
		wantBell, wantNote                  bool
	}{
		{name: "success on macOS", goos: "darwin", app: "web", code: exitOK, wantBin: "osascript", wantTitle: "Deploy succeeded", wantBell: true},
		{name: "failure on linux", goos: "linux", app: "web", code: exitDeployNotHealthy, wantBin: "notify-send", wantTitle: "Deploy failed", wantBell: true},
		{name: "watch timeout", goos: "linux", code: exitDeployTimeout, wantBin: "notify-send", wantTitle: "Stopped watching the deploy", wantBell: true},
		{name: "detached stays quiet", goos: "darwin", app: "web", code: exitWatchDetached},
		{name: "no notifier on this platform", goos: "windows", app: "web", code: exitOK, wantBell: true},
		{name: "missing notifier is reported", goos: "linux", app: "web", code: exitOK, runErr: errors.New("not found"), wantBin: "notify-send", wantTitle: "Deploy succeeded", wantBell: true, wantNote: true},
		{name: "text stays an argument", goos: "darwin", app: "\x1b[31m\" & do shell script \"x", code: exitOK, wantBin: "osascript", wantTitle: "Deploy succeeded", wantBell: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			var bin string
			var argv []string
			n := &finishNotifier{err: &out, bell: true, desktop: true, timeout: time.Second, goos: tt.goos,
				run: func(_ context.Context, name string, args ...string) error {
					bin, argv = name, args
					return tt.runErr
				}}
			n.notify(watchOutcome{Code: tt.code, Result: watchResult{App: tt.app}}, "dep12345678")
			if bin != tt.wantBin {
				t.Fatalf("ran %q, want %q", bin, tt.wantBin)
			}
			if got := strings.Contains(out.String(), "\a"); got != tt.wantBell {
				t.Errorf("bell = %v, want %v", got, tt.wantBell)
			}
			if got := strings.Contains(out.String(), "note:"); got != tt.wantNote {
				t.Errorf("note = %v, want %v", got, tt.wantNote)
			}
			if tt.wantBin == "" {
				return
			}
			title, body := argv[len(argv)-2], argv[len(argv)-1]
			if title != tt.wantTitle || !strings.Contains(body, "dep12345") || strings.Contains(body, "\x1b") {
				t.Errorf("title = %q, body = %q", title, body)
			}
			if strings.Contains(strings.Join(argv[:len(argv)-2], " "), "shell script") {
				t.Errorf("server text reached the script: %q", argv)
			}
		})
	}
}

func TestDeployNotifyNeedsWatch(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run("levelrail-cli-test", []string{"deploy", t.TempDir(), "--notify"}, &stdout, &stderr, envMap())
	if code == exitOK || !strings.Contains(stdout.String()+stderr.String(), "--notify needs --watch") {
		t.Fatalf("code = %d, output = %s%s", code, stdout.String(), stderr.String())
	}
}
