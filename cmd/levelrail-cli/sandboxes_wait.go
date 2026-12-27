package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const sandboxWaitTimeout = "15m"

var sandboxPollInterval = opWaitPollInterval

// sandboxTTLFlag accepts plain seconds or a Go duration and stores whole seconds.
type sandboxTTLFlag struct{ seconds *int }

func (f sandboxTTLFlag) String() string {
	// ref: 8798c0d90544
	if f.seconds == nil {
		return "0"
	}
	return strconv.Itoa(*f.seconds)
}

func (f sandboxTTLFlag) Set(v string) error {
	n, err := strconv.Atoi(v)
	if err != nil {
		d, derr := time.ParseDuration(v)
		if derr != nil {
			return fmt.Errorf("expected seconds or a duration like 2h or 90m, got %q", v)
		}
		n = int(d / time.Second)
	}
	if n < 1 {
		return fmt.Errorf("lifetime must be at least one second, got %q", v)
	}
	*f.seconds = n
	return nil
}

// resolveSandbox takes an id or an exact name; an ambiguous name is refused so rm never guesses.
func resolveSandbox(ctx context.Context, client *Client, ref string) (sandboxResource, error) {
	sb, getErr := client.GetSandbox(ctx, ref)
	if getErr == nil {
		return sb, nil
	}
	var apiErr *apiError
	if !errors.As(getErr, &apiErr) || apiErr.StatusCode != http.StatusNotFound {
		return sandboxResource{}, getErr
	}
	list, err := client.ListSandboxes(ctx)
	if err != nil {
		return sandboxResource{}, fmt.Errorf("look up sandbox by name: %w", err)
	}
	var matches []sandboxResource
	var ids []string
	for _, s := range list {
		if s.Name == ref {
			matches = append(matches, s)
			ids = append(ids, s.ID)
		}
	}
	switch len(matches) {
	case 0:
		return sandboxResource{}, fmt.Errorf("no sandbox with id or name %q: %w", ref, getErr)
	case 1:
		return matches[0], nil
	default:
		return sandboxResource{}, newValidationError("%d sandboxes are named %q, use an id: %s", len(matches), ref, strings.Join(ids, ", "))
	}
}

// finishSandboxWait polls until the sandbox is ready or dead, prints it once and returns the wait exit code.
func finishSandboxWait(prog string, client *Client, start sandboxResource, timeout time.Duration, stdout, stderr io.Writer, jsonOut bool, of outputFlags) int {
	final, code, err := waitForOperation(context.Background(), timeout, sandboxPollInterval, start,
		func(s sandboxResource) string {
			switch s.Status {
			case "ready":
				return "succeeded"
			case "expired":
				return "failed"
			}
			return s.Status
		},
		func(ctx context.Context) (sandboxResource, bool, error) {
			s, err := client.GetSandbox(ctx, start.ID)
			return s, err == nil, err
		})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("wait for sandbox %q: %w", start.ID, err))
	}
	if rc := writeSandboxResult(stdout, stderr, of, final, func() { printSandbox(stdout, final) }); rc != exitOK {
		return rc
	}
	switch {
	case code == exitDeployTimeout:
		_, _ = fmt.Fprintf(stderr, "timed out waiting for sandbox %s, check it with: %s sandboxes wait %s\n", final.ID, prog, final.ID)
	case final.Status == "expired":
		_, _ = fmt.Fprintf(stderr, "sandbox %s expired\n", final.ID)
	case code == exitDeployFailed:
		printSandboxFailure(context.Background(), stderr, prog, client, final)
	}
	return code
}

// printSandboxFailure shows each app's build error, or the command to find it when the lookup gives none.
func printSandboxFailure(ctx context.Context, w io.Writer, prog string, client *Client, sb sandboxResource) {
	_, _ = fmt.Fprintf(w, "sandbox %s failed\n", sanitizeServerText(sb.ID))
	for _, app := range sb.Apps {
		d, err := client.GetDeploy(ctx, app, "latest")
		name := sanitizeServerText(app)
		lines := strings.Split(d.Error, "\n")
		for i := range lines {
			lines[i] = sanitizeServerText(lines[i])
		}
		if msg := strings.TrimSpace(strings.Join(lines, "\n")); err == nil && msg != "" {
			_, _ = fmt.Fprintf(w, "%s: %s\n", name, strings.ReplaceAll(msg, "\n", "\n  "))
			continue
		}
		_, _ = fmt.Fprintf(w, "%s: see the build errors with: %s apps deploys list %s\n", name, prog, name)
	}
}

func sandboxURLColumn(urls []string) string {
	switch len(urls) {
	case 0:
		return "-"
	case 1:
		return urls[0]
	default:
		return fmt.Sprintf("%s +%d", urls[0], len(urls)-1)
	}
}

func sandboxTimeLeft(expiresAt string, now time.Time) string {
	t, err := time.Parse(time.RFC3339, expiresAt)
	if err != nil {
		return expiresAt
	}
	d := t.Sub(now)
	switch {
	case d <= 0:
		return "expired"
	case d < time.Minute:
		return fmt.Sprintf("%ds left", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm left", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh%dm left", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd%dh left", int(d.Hours())/24, int(d.Hours())%24)
	}
}
