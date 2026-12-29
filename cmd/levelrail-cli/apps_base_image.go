package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsBaseImageUsage(prog string) string {
	// ref: ae7a784647d4
	return fmt.Sprintf(`Usage:
  %[1]s apps base-image show <app>      base images of the running build and whether their tags moved
  %[1]s apps base-image check <app>     ask the registry now
  %[1]s apps base-image rebuild <app>   build the running commit again on the current base images
        [--override-freeze --override-reason TEXT] [--wait --timeout 10m]
  %[1]s apps base-image auto-rebuild enable <app>    rebuild on its own when a base image gets a security fix
        [--window-cron '0 3 * * *' --window-minutes 120 | --clear-window]
  %[1]s apps base-image auto-rebuild disable <app>   opt back out
  %[1]s apps base-image auto-rebuild status <app>    what it waits for and how the last one ended

Base images are recorded by Dockerfile builds. Nothing is rebuilt automatically
unless you turn auto-rebuild on for the app. It needs vulnerability scanning,
keeps to the app's update window (UTC, shared with apps auto-update), deploy
freezes and approvals, and restores the previous release if the new one is unhealthy.
"security fix" is shown only when scans find fewer vulnerabilities in the new base.
%[2]s`, prog, commonFlagsHelp)
}

func runAppsBaseImage(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	usage := appsBaseImageUsage(prog)
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	verb := args[0]
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, usage)
		return exitOK
	case "auto-rebuild":
		return runAppsBaseImageAuto(prog, args[1:], stdout, stderr, lookupEnv)
	case "show", "check", "rebuild":
	default:
		_, _ = fmt.Fprintf(stderr, "unknown apps base-image verb %q\n%s", verb, usage)
		return exitUsage
	}
	var req apiclient.BaseImageRebuildRequest
	var follow deployFollowFlags
	c, code, ok := parseCLICall(prog, "apps base-image "+verb, usage, args[1:], stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		if verb == "rebuild" {
			fs.BoolVar(&req.OverrideFreeze, "override-freeze", false, "rebuild even though a deploy freeze window is active")
			fs.StringVar(&req.OverrideReason, "override-reason", "", "why the freeze is overridden, recorded on the deploy")
			follow.register(fs)
		}
	})
	if !ok {
		return code
	}
	rest := c.fs.Args()
	if len(rest) != 1 {
		return c.invalid("expected exactly one app name")
	}
	ctx := context.Background()
	app := rest[0]
	if verb == "rebuild" {
		timeout, err := follow.window(lookupEnv)
		if err != nil {
			return c.fail(err)
		}
		queued, err := c.client.RebuildBaseImage(ctx, app, req)
		if err != nil {
			return c.fail(fmt.Errorf("rebuild %q on its current base images: %w", app, err))
		}
		if follow.wait {
			_, _ = fmt.Fprintf(stderr, "queued deploy %s for %s\n", queued.DeployID, queued.App)
			return followDeploy(c.client, prog, app, queued.DeployID, timeout, c.of, stdout, stderr, c.jsonOut)
		}
		return c.render(queued, func() {
			_, _ = fmt.Fprintf(stdout, "queued deploy %s for %s\n", queued.DeployID, queued.App)
		})
	}
	get := c.client.GetBaseImage
	if verb == "check" {
		get = c.client.CheckBaseImage
	}
	status, err := get(ctx, app)
	if err != nil {
		return c.fail(fmt.Errorf("%s base images of %q: %w", verb, app, err))
	}
	return c.render(status, func() { printBaseImageHuman(stdout, prog, app, status) })
}

func printBaseImageHuman(out io.Writer, prog, app string, s apiclient.BaseImageStatus) {
	if !s.Recorded {
		_, _ = fmt.Fprintln(out, "no base images recorded for the running build (recorded by the next Dockerfile build)")
		return
	}
	for _, img := range s.Images {
		state := "up to date"
		switch {
		case img.Error != "":
			state = "check failed: " + img.Error
		case img.CheckedAt == nil:
			state = "not checked yet"
		case img.SecurityFix:
			state = "security fix available"
		case img.Updated:
			state = "base image updated"
		}
		_, _ = fmt.Fprintf(out, "%s: %s\n", img.Ref, state)
		if img.CurrentFindings != nil && img.NewFindings != nil {
			a, b := img.CurrentFindings, img.NewFindings
			_, _ = fmt.Fprintf(out, "  findings: critical %d -> %d, high %d -> %d, medium %d -> %d, low %d -> %d\n",
				a.Critical, b.Critical, a.High, b.High, a.Medium, b.Medium, a.Low, b.Low)
		}
	}
	if !s.CheckEnabled {
		_, _ = fmt.Fprintln(out, "scheduled checks are off (setting base_images.check_hours)")
	}
	switch {
	case s.Rebuild.Available:
		_, _ = fmt.Fprintf(out, "rebuild: %s apps base-image rebuild %s\n", prog, app)
	case s.UpdateAvailable:
		_, _ = fmt.Fprintf(out, "rebuild not offered: %s\n", s.Rebuild.Reason)
	}
}
