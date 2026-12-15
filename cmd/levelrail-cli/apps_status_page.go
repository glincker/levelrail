package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsStatusPageUsage(prog string) string {
	// ref: 598a3ce7d1d2
	return fmt.Sprintf(`Usage:
  %[1]s apps status-page <name> [--enable | --disable] [--title PUBLIC_NAME] [flags]

Without --enable or --disable it shows whether the app is on the public status page.
--title is the only name shown publicly; it defaults to the app name.

%[2]s`, prog, commonFlagsHelp)
}

// runAppsStatusPage shows or toggles one app on the public status page.
func runAppsStatusPage(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var enable, disable bool
	var title string
	c, code, ok := parseCLICall(prog, "apps status-page", appsStatusPageUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&enable, "enable", false, "publish the app on the status page")
		fs.BoolVar(&disable, "disable", false, "remove the app from the status page")
		fs.StringVar(&title, "title", "", "public display name")
	})
	if !ok {
		return code
	}
	app, ok := requireOneArg(c.fs, stderr, prog, "apps status-page", "app name")
	if !ok {
		return exitUsage
	}
	if enable && disable {
		_, _ = fmt.Fprintf(stderr, "%s: apps status-page: use --enable or --disable, not both\n", prog)
		return exitUsage
	}
	ctx := context.Background()
	var res apiclient.AppStatusPage
	var err error
	if enable || disable {
		res, err = c.client.SetAppStatusPage(ctx, app, enable, title)
	} else {
		res, err = c.client.GetAppStatusPage(ctx, app)
	}
	if err != nil {
		return c.fail(fmt.Errorf("status page for %q: %w", app, err))
	}
	return c.render(res, func() {
		state := "not published"
		if res.Enabled {
			state = fmt.Sprintf("published as %q", res.Title)
		}
		_, _ = fmt.Fprintf(c.stdout, "%s: %s\n", res.App, state)
		if res.Enabled && !res.PageEnabled {
			_, _ = fmt.Fprintf(c.stdout, "the status page itself is off: run `%s status-page set --enable`\n", prog)
		}
	})
}
