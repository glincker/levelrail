package main

import (
	"context"
	"fmt"
	"io"
)

// runAppsFollow handles apps follow, unfollow and follows.
func runAppsFollow(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: a8f029f047d8
	want, usage := 1, "apps "+verb+" <app>"
	if verb == "follows" {
		want, usage = 0, "apps follows"
	}
	cmd, code, ok := parseComposeCmd(prog, "apps "+verb, usage, args, want, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	ctx := context.Background()
	if verb == "follows" {
		res, err := cmd.client.ListFollowedApps(ctx)
		if err != nil {
			return reportError(stdout, stderr, cmd.json, fmt.Errorf("list followed apps: %w", err))
		}
		return renderOrFail(stdout, stderr, cmd.of, res, func() {
			for _, a := range res.Apps {
				_, _ = fmt.Fprintln(stdout, a)
			}
		})
	}
	res, err := cmd.client.SetAppFollow(ctx, cmd.args[0], verb == "follow")
	if err != nil {
		return reportError(stdout, stderr, cmd.json, fmt.Errorf("%s %q: %w", verb, cmd.args[0], err))
	}
	return renderOrFail(stdout, stderr, cmd.of, res, func() {
		_, _ = fmt.Fprintf(stdout, "%s: following=%t\n", res.App, res.Following)
		if res.Following && !res.PushReady {
			_, _ = fmt.Fprintln(stdout, "Turn on browser push in the dashboard (Settings, Notification channels) to get the notices.")
		}
	})
}
