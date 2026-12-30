package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runComposeUpdates lists, applies (--apply) or schedules (--auto) image updates for a stack.
func runComposeUpdates(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: ff35f00a1598
	var apply, auto, window string
	var minutes int
	cmd, code, ok := parseComposeCmd(prog, "compose updates", "compose updates <app> [--apply web,db|all] [--auto on|off [--window-cron C --window-minutes N]]", args, 1, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&apply, "apply", "", "comma separated services to update now, or all")
		fs.StringVar(&auto, "auto", "", "on or off: update this stack unattended")
		fs.StringVar(&window, "window-cron", "", "with --auto on, when the update window opens (cron, UTC)"+scheduleWordsHelp)
		fs.IntVar(&minutes, "window-minutes", 0, "with --window-cron, how long the window stays open")
	})
	if !ok {
		return code
	}
	words, werr := scheduleFromWords("window-cron", &window)
	if werr != nil {
		return reportError(stdout, stderr, cmd.json, werr)
	}
	ctx, app := context.Background(), cmd.args[0]
	if auto != "" {
		if apply != "" || (auto != "on" && auto != "off") {
			return usageError(stderr, prog, "--auto takes on or off and cannot be combined with --apply")
		}
		p, err := cmd.client.SetComposeUpdatePolicy(ctx, app, apiclient.ComposeUpdatePolicy{Auto: auto == "on", WindowCron: window, WindowMinutes: minutes})
		if err != nil {
			return reportError(stdout, stderr, cmd.json, fmt.Errorf("set update policy: %w", err))
		}
		words.print(stderr, "")
		return renderOrFail(stdout, stderr, cmd.of, p, func() {
			_, _ = fmt.Fprintf(stdout, "unattended updates for %s: %s\n", app, auto)
		})
	}
	found, err := cmd.client.ComposeUpdatesFor(ctx, app)
	if err != nil {
		return reportError(stdout, stderr, cmd.json, fmt.Errorf("check stack updates: %w", err))
	}
	if apply == "" {
		return renderOrFail(stdout, stderr, cmd.of, found, func() { printComposeUpdates(stdout, found) })
	}
	var services []string
	if apply == "all" {
		for _, s := range found.Services {
			if s.Available {
				services = append(services, s.Service)
			}
		}
		if len(services) == 0 {
			return renderOrFail(stdout, stderr, cmd.of, apiclient.ComposeUpdatesApplied{AppID: app}, func() {
				_, _ = fmt.Fprintln(stdout, "everything is up to date")
			})
		}
	} else {
		services = strings.Split(apply, ",")
	}
	res, err := cmd.client.ApplyComposeUpdates(ctx, app, services, found.Revision)
	if err != nil {
		return reportError(stdout, stderr, cmd.json, fmt.Errorf("apply stack updates: %w", err))
	}
	return renderOrFail(stdout, stderr, cmd.of, res, func() {
		if res.Status == "held" {
			_, _ = fmt.Fprintln(stdout, res.Message)
			return
		}
		for _, s := range res.Applied {
			_, _ = fmt.Fprintf(stdout, "%s: %s\n", s.Service, s.TargetImage)
		}
		_, _ = fmt.Fprintf(stdout, "undo with: compose rollback %s\n", app)
	})
}

func printComposeUpdates(w io.Writer, u apiclient.ComposeUpdates) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "SERVICE\tIMAGE\tUPDATE\tCHANGELOG")
	for _, s := range u.Services {
		state := "up to date"
		switch {
		case s.Skipped != "":
			state = "not checked: " + s.Skipped
		case s.LatestTag != "":
			state = s.LatestTag
		case s.DigestMoved:
			state = "same tag, new image"
		}
		if s.NextMajorTag != "" {
			state += " (major " + s.NextMajorTag + " exists)"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", s.Service, s.Image, state, orDash(s.ChangelogURL))
	}
	_ = tw.Flush()
	if u.GitManaged {
		_, _ = fmt.Fprintln(w, "this stack deploys from git: the next push replaces an applied update")
	}
}
