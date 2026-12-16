package main

import (
	"context"
	"flag"
	"fmt"
	"io"
)

func appsUpdateUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps update <name> --icon <icon>

Changes app settings that are not part of a deploy. --icon sets the brand icon
name shown for the app in lists (for example redis or nextjs); --icon "" clears it.
%[2]s`, prog, commonFlagsHelp)
}

func runAppsUpdate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var icon string
	c, code, ok := parseCLICall(prog, "apps update", appsUpdateUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&icon, "icon", "", "brand icon name for the app, empty to clear")
	})
	if !ok {
		return code
	}
	rest := c.fs.Args()
	if len(rest) != 1 {
		return c.invalid("expected one app name")
	}
	iconSet := false
	c.fs.Visit(func(f *flag.Flag) { iconSet = iconSet || f.Name == "icon" })
	if !iconSet {
		return c.invalid("nothing to update: pass --icon")
	}
	name := rest[0]
	ctx := context.Background()
	app, err := c.client.GetApp(ctx, name)
	if err != nil {
		return c.fail(fmt.Errorf("get app %q: %w", name, err))
	}
	app.Icon = &icon
	updated, err := c.client.UpdateApp(ctx, name, app)
	if err != nil {
		return c.fail(fmt.Errorf("update app %q: %w", name, err))
	}
	return c.render(updated, func() {
		if icon == "" {
			_, _ = fmt.Fprintf(stdout, "app %q icon cleared\n", name)
			return
		}
		_, _ = fmt.Fprintf(stdout, "app %q icon set to %s\n", name, icon)
	})
}
