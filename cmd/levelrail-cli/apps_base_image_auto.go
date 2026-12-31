package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsBaseImageAuto serves "apps base-image auto-rebuild enable|disable|status <app>".
func runAppsBaseImageAuto(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 86c352ae6dd4
	usage := appsBaseImageUsage(prog)
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	verb := args[0]
	switch verb {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, usage)
		return exitOK
	case "enable", "disable", "status":
	default:
		_, _ = fmt.Fprintf(stderr, "unknown apps base-image auto-rebuild verb %q\n%s", verb, usage)
		return exitUsage
	}
	var cron string
	var minutes int
	var clearWindow bool
	c, code, ok := parseCLICall(prog, "apps base-image auto-rebuild "+verb, usage, args[1:], stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		if verb == "enable" {
			fs.StringVar(&cron, "window-cron", "", "cron expression (UTC) when the update window opens, e.g. '0 3 * * *'"+scheduleWordsHelp)
			fs.IntVar(&minutes, "window-minutes", 0, "how many minutes the window stays open")
			fs.BoolVar(&clearWindow, "clear-window", false, "remove the update window so a fix may be applied at any time")
		}
	})
	if !ok {
		return code
	}
	if c.fs.NArg() != 1 {
		return c.invalid("expected exactly one app name")
	}
	if clearWindow && cron != "" {
		return c.invalid("use --window-cron or --clear-window, not both")
	}
	if (cron == "") != (minutes == 0) {
		return c.invalid("--window-cron and --window-minutes go together")
	}
	words, werr := scheduleFromWords("window-cron", &cron)
	if werr != nil {
		return c.fail(werr)
	}
	ctx, app := context.Background(), c.fs.Arg(0)
	var out apiclient.BaseImageAutoRebuild
	var err error
	if verb == "status" {
		out, err = c.client.GetBaseImageAutoRebuild(ctx, app)
	} else {
		on := verb == "enable"
		req := apiclient.SetBaseImageAutoRebuildRequest{Enabled: &on}
		if cron != "" || clearWindow {
			req.WindowCron, req.WindowMinutes = &cron, &minutes
		}
		out, err = c.client.SetBaseImageAutoRebuild(ctx, app, req)
	}
	if err != nil {
		return c.fail(fmt.Errorf("base image auto-rebuild %s for %q: %w", verb, app, err))
	}
	words.print(stderr, "")
	return c.render(out, func() { printBaseImageAuto(stdout, out) })
}

func printBaseImageAuto(out io.Writer, s apiclient.BaseImageAutoRebuild) {
	_, _ = fmt.Fprintf(out, "auto-rebuild: %t\n", s.Enabled)
	if s.WindowCron == "" {
		_, _ = fmt.Fprintln(out, "window:       any time")
	} else {
		_, _ = fmt.Fprintf(out, "window:       %s for %d min (UTC)\n", s.WindowCron, s.WindowMinutes)
	}
	if s.Blocked != "" {
		_, _ = fmt.Fprintf(out, "now:          %s\n", s.BlockedMessage)
	}
	if s.NextAllowedAt != nil {
		_, _ = fmt.Fprintf(out, "next allowed: %s\n", s.NextAllowedAt.Format(time.RFC3339))
	}
	r := s.LastRun
	if r == nil {
		return
	}
	_, _ = fmt.Fprintf(out, "last run:     %s, started %s", r.Status, r.StartedAt.Format(time.RFC3339))
	if r.DeployID != "" {
		_, _ = fmt.Fprintf(out, ", deploy %s", r.DeployID)
	}
	_, _ = fmt.Fprintln(out)
	if r.Message != "" {
		_, _ = fmt.Fprintf(out, "  %s\n", r.Message)
	}
	if r.RollbackDeployID != "" {
		_, _ = fmt.Fprintf(out, "  restored deploy %s\n", r.RollbackDeployID)
	}
}
