package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const loadCheckPoll = time.Second

func appsLoadCheckUsage(prog string) string {
	// ref: 5124505bc3fa
	return fmt.Sprintf(`Usage:
  %[1]s apps load-check <app> [--domain D] [--confirm]   short capped capacity check of the app's own domain
  %[1]s apps load-check <app> --status                  the latest result
  %[1]s apps load-check <app> --cancel                  stop the running check
`, prog)
}

func printLoadCheck(w io.Writer, c apiclient.AppLoadCheck) {
	switch {
	case c.Result != nil:
		_, _ = fmt.Fprintln(w, sanitizeServerText(c.Result.Sentence))
		_, _ = fmt.Fprintf(w, "%s: median %d ms, slowest %d ms, %.1f s\n",
			sanitizeServerText(c.URL), c.Result.P50MS, c.Result.MaxMS, c.Result.Seconds)
	case c.State == "running":
		_, _ = fmt.Fprintf(w, "running against %s\n", sanitizeServerText(c.URL))
	default:
		_, _ = fmt.Fprintln(w, "no load check since the server started")
	}
}

// followLoadCheck waits for the result; an interrupt cancels the run on the server.
func followLoadCheck(ctx context.Context, c *Client, app string, run apiclient.AppLoadCheck) (apiclient.AppLoadCheck, error) {
	interrupted, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	deadline := time.Now().Add(time.Duration(run.DurationSeconds)*time.Second + 30*time.Second)
	for run.State == "running" {
		select {
		case <-interrupted.Done():
			if err := c.CancelAppLoadCheck(ctx, app); err != nil {
				return run, fmt.Errorf("cancel: %w", err)
			}
			return run, fmt.Errorf("cancelled")
		case <-time.After(loadCheckPoll):
		}
		next, err := c.AppLoadCheck(ctx, app)
		if err != nil {
			return run, err
		}
		run = next
		if time.Now().After(deadline) {
			return run, fmt.Errorf("still running, see apps load-check %s --status", app)
		}
	}
	return run, nil
}

// runAppsLoadCheck implements "apps load-check <app>".
func runAppsLoadCheck(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var domain string
	var confirm, status, cancel bool
	var failed bool
	cmd := apiCmd{
		label: "apps load-check", usage: appsLoadCheckUsage, args: 1,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&domain, "domain", "", "one of the app's domains (default the first)")
			fs.BoolVar(&confirm, "confirm", false, "check a protected app")
			fs.BoolVar(&status, "status", false, "show the latest result and start nothing")
			fs.BoolVar(&cancel, "cancel", false, "stop the running check")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			app := pos[0]
			if cancel {
				if err := c.CancelAppLoadCheck(ctx, app); err != nil {
					return nil, nil, err
				}
				return map[string]bool{"cancelled": true}, func(w io.Writer) { _, _ = fmt.Fprintln(w, "cancelled") }, nil
			}
			var run apiclient.AppLoadCheck
			var err error
			if status {
				run, err = c.AppLoadCheck(ctx, app)
			} else {
				run, err = c.StartAppLoadCheck(ctx, app, apiclient.AppLoadCheckRequest{Domain: domain, Confirm: confirm})
				if err == nil {
					run, err = followLoadCheck(ctx, c, app, run)
				}
			}
			if err != nil {
				return nil, nil, err
			}
			failed = !status && run.Result != nil && run.Result.Reason != "completed"
			return run, func(w io.Writer) { printLoadCheck(w, run) }, nil
		},
	}
	code := runAPICmd(prog, cmd, args, stdout, stderr, lookupEnv)
	if code == exitOK && failed {
		return exitCheckFailed
	}
	return code
}
