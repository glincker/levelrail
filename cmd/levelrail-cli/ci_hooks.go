package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	envHookToken   = "APP_HOOK_TOKEN" //nolint:gosec // an env var name, not a credential
	envHookTimeout = "APP_HOOK_TIMEOUT"
	hookBodyLimit  = 1 << 20
)

// hookSpec is one token-in-the-path route a CI job calls without an API login.
type hookSpec struct {
	method, kind, idLabel string
	needsToken            bool
}

var hookSpecs = map[string]hookSpec{
	"deploy":       {http.MethodPost, "deploy", "build hook id", true},
	"pipeline":     {http.MethodPost, "pipeline", "pipeline id", true},
	"image-update": {http.MethodPost, "image-update", "app name", true},
	"pages":        {http.MethodPost, "pages", "site name", true},
	"status":       {http.MethodGet, "status", "status link token", false},
}

func hookUsage(prog string) string {
	// ref: ace06f8343b0
	return fmt.Sprintf(`Usage:
  %[1]s hook deploy <hook-id> [token]          start the deploy a build hook points at
  %[1]s hook pipeline <pipeline-id> [token]    start a pipeline run
  %[1]s hook image-update <app> [token]        tell an app a newer image was pushed
  %[1]s hook pages <site> [secret]             rebuild a static site
  %[1]s hook status <status-link-token>        read a shared pipeline run status
  %[1]s heartbeat <token> [--signal start|fail]   ping a cron or job monitor

These routes carry their own secret, so no API login is needed. The secret
comes from the last argument or the %[2]s environment variable (keeps it out
of shell history and process lists). Any HTTP error exits non-zero.

Flags:
  --api-url string   control plane base URL (default: the APP_API_URL env var, then the saved profile)
  --profile string   named credentials profile to read the URL from
  --json             print the response body as JSON and nothing else

The request timeout comes from %[3]s (default 30s).
`, prog, envHookToken, envHookTimeout)
}

// runHook dispatches "hook <kind> ...".
func runHook(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, hookUsage(prog))
		return exitUsage
	}
	if args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprint(stdout, hookUsage(prog))
		return exitOK
	}
	spec, ok := hookSpecs[args[0]]
	if !ok {
		_, _ = fmt.Fprintf(stderr, "%s: unknown hook %q\n\n%s", prog, args[0], hookUsage(prog))
		return exitUsage
	}
	return runHookCall(prog, "hook "+args[0], spec, args[1:], stdout, stderr, lookupEnv)
}

// runHeartbeat is "heartbeat <token> [--signal start|fail]": the token is the only secret.
func runHeartbeat(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runHookCall(prog, "heartbeat", hookSpec{http.MethodPost, "heartbeat", "monitor token", false}, args, stdout, stderr, lookupEnv)
}

func runHookCall(prog, label string, spec hookSpec, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs := flag.NewFlagSet(label, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	apiURL := fs.String("api-url", "", "")
	profile := fs.String("profile", "", "")
	jsonOut := fs.Bool("json", false, "")
	signal := fs.String("signal", "", "")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, hookUsage(prog)) }
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, _ = fmt.Fprint(stdout, hookUsage(prog))
			return exitOK
		}
		_, _ = fmt.Fprintf(stderr, "%s: %s: %v\n", prog, label, err)
		return exitUsage
	}
	path, err := hookPath(label, spec, fs.Args(), *signal, lookupEnv)
	if err != nil {
		return reportError(stdout, stderr, *jsonOut, err)
	}
	base := apiclient.ResolveAPIURLOrigin(*apiURL, lookupEnv, prog, resolveProfile(*profile, lookupEnv)).URL
	body, err := callHook(context.Background(), base, spec.method, path, hookTimeout(lookupEnv))
	if err != nil {
		return reportError(stdout, stderr, *jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	return printHookBody(stdout, *jsonOut, label, body)
}

// hookPath fills the route with escaped arguments; the secret may come from the environment.
func hookPath(label string, spec hookSpec, pos []string, signal string, lookupEnv func(string) (string, bool)) (string, error) {
	want := 1
	if spec.needsToken {
		want = 2
		if len(pos) == 1 {
			if v, ok := lookupEnv(envHookToken); ok && v != "" {
				pos = append(pos, v)
			}
		}
	}
	if len(pos) != want {
		return "", newValidationError("%s needs the %s%s (or set %s)", label, spec.idLabel, map[bool]string{true: " and its secret", false: ""}[spec.needsToken], envHookToken)
	}
	vals := make([]string, len(pos))
	for i, p := range pos {
		vals[i] = url.PathEscape(p)
	}
	if signal != "" && signal != "start" && signal != "fail" {
		return "", newValidationError("--signal must be start or fail")
	}
	var path string
	switch spec.kind {
	case "deploy":
		path = "/api/v1/hooks/deploy/" + vals[0] + "/" + vals[1]
	case "pipeline":
		path = "/api/v1/hooks/pipeline/" + vals[0] + "/" + vals[1]
	case "image-update":
		path = "/api/v1/hooks/image-update/" + vals[0] + "/" + vals[1]
	case "pages":
		path = "/api/v1/hooks/pages/" + vals[0] + "/" + vals[1]
	case "status":
		path = "/api/v1/hooks/pipeline-status/" + vals[0]
	default:
		path = "/api/v1/heartbeat/" + vals[0]
		if signal != "" {
			path = "/api/v1/heartbeat/" + vals[0] + "/" + signal
		}
	}
	return path, nil
}

func hookTimeout(lookupEnv func(string) (string, bool)) time.Duration {
	if v, ok := lookupEnv(envHookTimeout); ok {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return 30 * time.Second
}

// callHook sends one unauthenticated request; any status of 400 or more becomes an API error so CI exits non-zero.
func callHook(ctx context.Context, base, method, path string, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+path, nil)
	if err != nil {
		return nil, newValidationError("bad API URL: %v", err)
	}
	resp, err := (&http.Client{Timeout: timeout, Transport: apiclient.UserAgentTransport(nil, cliUserAgent())}).Do(req) //nolint:gosec // the operator names their own control plane
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, hookBodyLimit))
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, &apiError{StatusCode: resp.StatusCode, Message: hookErrorMessage(resp.StatusCode, data), Firewall: apiclient.FirewallBlockOf(resp, data)}
	}
	return data, nil
}

func hookErrorMessage(status int, data []byte) string {
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(data, &e) == nil && e.Error != "" {
		return e.Error
	}
	return http.StatusText(status)
}

func printHookBody(stdout io.Writer, jsonOut bool, label string, body []byte) int {
	text := strings.TrimSpace(string(body))
	switch {
	case jsonOut && json.Valid(body):
		_, _ = fmt.Fprintln(stdout, text)
	case jsonOut:
		_ = writeJSONValue(stdout, map[string]any{"ok": true})
	case text == "":
		_, _ = fmt.Fprintf(stdout, "%s: ok\n", label)
	default:
		_, _ = fmt.Fprintln(stdout, text)
	}
	return exitOK
}
