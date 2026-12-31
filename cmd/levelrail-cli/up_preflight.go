package main

import (
	"context"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// preflightBeforeBuild stops a build that would fail anyway. It needs the app to exist,
// and a report that cannot be read never blocks the deploy.
func preflightBeforeBuild(ctx context.Context, client *Client, prog, app, image string, say func(string, ...any)) error {
	// ref: 42a8d4a459e0
	report, err := client.PreflightApp(ctx, app, nil)
	if err != nil {
		return nil
	}
	checks := report.Checks
	// A git app holds a placeholder image until its first build, so there is nothing to look up yet.
	if strings.HasSuffix(image, pendingImageTag("")) {
		checks = slices.DeleteFunc(checks, func(c apiclient.PreflightCheck) bool { return c.ID == "image" })
	}
	failed, warnings := splitPreflight(checks)
	for _, w := range warnings {
		say("warning: %s", w)
	}
	if len(failed) == 0 {
		return nil
	}
	return newValidationError("app %q is set up but no build was started:\n  %s\nfix it, then re-run \"%s up\": it continues with this app. To build anyway: %s up --skip-preflight", app, strings.Join(failed, "\n  "), prog, prog)
}
