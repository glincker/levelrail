package main

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"time"
)

const (
	envNotifyTimeout     = "APP_DEPLOY_NOTIFY_TIMEOUT"
	defaultNotifyTimeout = "5s"
	notifyTextMax        = 200
)

// finishNotifier rings the terminal bell and raises a desktop notice when a watched deploy ends.
type finishNotifier struct {
	err     io.Writer
	bell    bool
	desktop bool
	timeout time.Duration
	goos    string
	run     func(ctx context.Context, name string, args ...string) error
}

func newFinishNotifier(stderr io.Writer, lookupEnv func(string) (string, bool)) (*finishNotifier, error) {
	timeout, err := watchEnvDuration(lookupEnv, envNotifyTimeout, defaultNotifyTimeout)
	if err != nil {
		return nil, err
	}
	// A CI job has nobody to notify, and its log should not carry a control character.
	return &finishNotifier{err: stderr, bell: !ciMode && stdoutIsTerminal(stderr), desktop: !ciMode, timeout: timeout, goos: runtime.GOOS,
		run: func(ctx context.Context, name string, args ...string) error {
			return exec.CommandContext(ctx, name, args...).Run() //nolint:gosec // argv form, fixed binaries, text is sanitized and never parsed as a script
		}}, nil
}

// finishNotice is the text for an ended watch; ok is false when the user detached and is still at the keyboard.
func finishNotice(res watchOutcome, id string) (title, body string, ok bool) {
	switch res.Code {
	case exitWatchDetached:
		return "", "", false
	case exitOK:
		title = "Deploy succeeded"
	case exitDeployNotHealthy:
		title = "Deploy failed"
	default:
		title = "Stopped watching the deploy"
	}
	body = "deploy " + shortWatchID(id)
	if res.Result.App != "" {
		body = res.Result.App + ", " + body
	}
	if rs := []rune(sanitizeServerText(body)); len(rs) > notifyTextMax {
		body = string(rs[:notifyTextMax])
	} else {
		body = string(rs)
	}
	return title, body, true
}

// desktopNoticeCommand returns the platform's own notifier, or "" where there is none.
// The text travels as arguments, so an app name can never become part of a script.
func desktopNoticeCommand(goos, title, body string) (string, []string) {
	switch goos {
	case "darwin":
		return "osascript", []string{"-e", "on run argv", "-e", "display notification (item 2 of argv) with title (item 1 of argv)", "-e", "end run", "--", title, body}
	case "linux":
		return "notify-send", []string{"--", title, body}
	}
	return "", nil
}

// notify never changes the exit code of the deploy: a missing notifier is only reported.
func (n *finishNotifier) notify(res watchOutcome, id string) {
	title, body, ok := finishNotice(res, id)
	if !ok {
		return
	}
	n.send(title, body)
}

func (n *finishNotifier) send(title, body string) {
	if n.bell {
		_, _ = fmt.Fprint(n.err, "\a")
	}
	if !n.desktop {
		return
	}
	name, args := desktopNoticeCommand(n.goos, title, body)
	if name == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), n.timeout)
	defer cancel()
	if err := n.run(ctx, name, args...); err != nil {
		_, _ = fmt.Fprintf(n.err, "note: no desktop notice, %s did not run: %v\n", name, err)
	}
}
