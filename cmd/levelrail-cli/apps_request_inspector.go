package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// requestInspectorVerbs take an app after them; "apps requests <name>" alone stays the traffic series.
var requestInspectorVerbs = []string{"start", "stop", "list", "show", "replay", "forward"}

func isRequestInspectorCall(args []string) bool {
	// ref: 4918a58acac1
	if len(args) < 2 || !slices.Contains(requestInspectorVerbs, args[0]) {
		return false
	}
	// An app named like a verb is followed only by flags and their values.
	return !strings.HasPrefix(args[1], "-") || slices.Contains(args[1:], "-h") || slices.Contains(args[1:], "--help")
}

func appsRequestInspectorUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps requests start <app> [--for 15m] [flags]   capture requests hitting the app for a limited time
  %[1]s apps requests stop <app> [flags]                stop and discard what was captured
  %[1]s apps requests list <app> [flags]                captured requests, newest first
  %[1]s apps requests show <app> <id> [flags]           headers and body of one request
  %[1]s apps requests replay <app> <id> [flags]         send one request to the app again
  %[1]s apps requests forward <app> --to localhost:PORT [flags]   send new requests on to this machine

Captures are off until started, held in memory only and lost on a control plane
restart. Secret looking values are masked in every view. Replay goes to the same
hostname of the same app without the visitor's Authorization and Cookie headers,
unless the request_inspector.replay_credentials setting is on.
%[2]s`, prog, commonFlagsHelp)
}

func runAppsRequestInspector(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if verb == "forward" {
		return runAppsRequestForward(prog, args, stdout, stderr, lookupEnv)
	}
	label := "apps requests " + verb
	var duration time.Duration
	c, code, ok := parseCLICall(prog, label, appsRequestInspectorUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		if verb == "start" {
			fs.DurationVar(&duration, "for", 0, "how long to capture")
		}
	})
	if !ok {
		return code
	}
	want := 1
	if verb == "show" || verb == "replay" {
		want = 2
	}
	if c.fs.NArg() != want {
		_, _ = fmt.Fprint(stderr, appsRequestInspectorUsage(prog))
		return exitUsage
	}
	app, id, ctx := c.fs.Arg(0), c.fs.Arg(1), context.Background()
	switch verb {
	case "show":
		res, err := c.client.GetCapturedRequest(ctx, app, id)
		if err != nil {
			return c.fail(fmt.Errorf("show request %s of app %q: %w", id, app, err))
		}
		return c.render(res, func() { printCapturedRequest(stdout, res) })
	case "replay":
		res, err := c.client.ReplayCapturedRequest(ctx, app, id)
		if err != nil {
			return c.fail(fmt.Errorf("replay request %s of app %q: %w", id, app, err))
		}
		return c.render(res, func() {
			_, _ = fmt.Fprintf(stdout, "status: %d  took: %.0fms\n", res.Status, res.DurationMs)
			if len(res.OmittedHeaders) > 0 {
				_, _ = fmt.Fprintf(stdout, "left out of the replay: %s\n", safeTerminalText(strings.Join(res.OmittedHeaders, ", ")))
			}
			printHeadersAndBody(stdout, res.Headers, res.Body, res.BodyNote)
		})
	}
	var res apiclient.RequestCapture
	var err error
	switch verb {
	case "start":
		res, err = c.client.StartRequestCapture(ctx, app, duration)
	case "stop":
		res, err = c.client.StopRequestCapture(ctx, app)
	default:
		res, err = c.client.GetRequestCapture(ctx, app)
	}
	if err != nil {
		return c.fail(fmt.Errorf("%s for app %q: %w", label, app, err))
	}
	return c.render(res, func() { printRequestCapture(stdout, res) })
}

func printRequestCapture(out io.Writer, res apiclient.RequestCapture) {
	switch {
	case res.Capture.Active:
		_, _ = fmt.Fprintf(out, "app: %s\ncapturing until %s\n", res.App, res.Capture.ExpiresAt.Format(time.RFC3339))
	case res.Capture.StartedAt.IsZero():
		_, _ = fmt.Fprintf(out, "app: %s\nnot capturing\n", res.App)
		return
	default:
		_, _ = fmt.Fprintf(out, "app: %s\ncapture ended %s\n", res.App, res.Capture.ExpiresAt.Format(time.RFC3339))
	}
	if res.Capture.Dropped > 0 {
		_, _ = fmt.Fprintf(out, "dropped by the limits: %d\n", res.Capture.Dropped)
	}
	if len(res.Requests) == 0 {
		_, _ = fmt.Fprintln(out, "no requests captured")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tTIME\tMETHOD\tHOST\tPATH\tSTATUS\tMS\tBODY")
	for _, r := range res.Requests {
		path := r.Path
		if r.Query != "" {
			path += "?" + r.Query
		}
		body := fmt.Sprintf("%d", r.BodyBytes)
		if r.Truncated {
			body += " (truncated)"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%d\t%.0f\t%s\n",
			r.ID, r.At.Format(time.RFC3339), safeTerminalText(r.Method), safeTerminalText(r.Host), safeTerminalText(path), r.Status, r.DurationMs, body)
	}
	_ = tw.Flush()
}

func printCapturedRequest(out io.Writer, r apiclient.CapturedRequest) {
	path := r.Path
	if r.Query != "" {
		path += "?" + r.Query
	}
	_, _ = fmt.Fprintf(out, "%s %s\nhost: %s\nstatus: %d  took: %.0fms  replayable: %t\n",
		safeTerminalText(r.Method), safeTerminalText(path), safeTerminalText(r.Host), r.Status, r.DurationMs, r.Replayable)
	printHeadersAndBody(out, r.Headers, r.Body, r.BodyNote)
}

func printHeadersAndBody(out io.Writer, headers map[string][]string, body, note string) {
	_, _ = fmt.Fprintln(out, "headers:")
	for _, name := range slices.Sorted(maps.Keys(headers)) {
		for _, v := range headers[name] {
			_, _ = fmt.Fprintf(out, "  %s: %s\n", safeTerminalText(name), safeTerminalText(v))
		}
	}
	if note != "" {
		_, _ = fmt.Fprintf(out, "note: %s\n", safeTerminalText(note))
	}
	if body != "" {
		_, _ = fmt.Fprintf(out, "body:\n%s\n", safeTerminalLines(body))
	}
}

// safeTerminalLines keeps line breaks of a body while neutralizing everything else.
func safeTerminalLines(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\t", "    "), "\n")
	for i, l := range lines {
		lines[i] = safeTerminalText(l)
	}
	return strings.Join(lines, "\n")
}
