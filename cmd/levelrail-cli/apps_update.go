package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsUpdateUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps update <name> [--icon ICON] [--registry-credential NAME] [--user USER] [--working-dir DIR]

Changes app settings that are not part of a deploy. --icon sets the brand icon
name shown for the app in lists (for example redis or nextjs); --icon "" clears it.
--registry-credential sets the saved registry login the app pulls its image with,
by name (see "%[1]s registry-credentials list"); --registry-credential "" clears it.
--user (name or uid, optionally :group) and --working-dir (absolute path) override
the image's own values and redeploy the app; "" returns to the image default.
%[2]s`, prog, commonFlagsHelp)
}

func runAppsUpdate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var icon, credential, user, workingDir string
	c, code, ok := parseCLICall(prog, "apps update", appsUpdateUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&icon, "icon", "", "brand icon name for the app, empty to clear")
		fs.StringVar(&credential, "registry-credential", "", "name of the saved registry login to pull the image with, empty to clear")
		fs.StringVar(&user, "user", "", "user the container runs as, empty for the image default")
		fs.StringVar(&workingDir, "working-dir", "", "working directory in the container, empty for the image default")
	})
	if !ok {
		return code
	}
	rest := c.fs.Args()
	if len(rest) != 1 {
		return c.invalid("expected one app name")
	}
	// Only a flag that was given is sent, so an empty value clears and an absent one keeps.
	var fields apiclient.AppFieldsUpdate
	c.fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "icon":
			fields.Icon = &icon
		case "registry-credential":
			fields.RegistryCredential = &credential
		case "user":
			fields.User = &user
		case "working-dir":
			fields.WorkingDir = &workingDir
		}
	})
	if fields == (apiclient.AppFieldsUpdate{}) {
		return c.invalid("nothing to update: pass --icon, --registry-credential, --user or --working-dir")
	}
	name := rest[0]
	updated, err := c.client.UpdateAppFields(context.Background(), name, fields)
	if err != nil {
		return c.fail(fmt.Errorf("update app %q: %w", name, err))
	}
	return c.render(updated, func() {
		if fields.Icon != nil {
			printAppSetting(stdout, name, "icon", icon)
		}
		if fields.RegistryCredential != nil {
			printAppSetting(stdout, name, "registry credential", credential)
		}
		if fields.User != nil {
			printAppSetting(stdout, name, "user", user)
		}
		if fields.WorkingDir != nil {
			printAppSetting(stdout, name, "working directory", workingDir)
		}
	})
}

func printAppSetting(w io.Writer, app, label, value string) {
	if value == "" {
		_, _ = fmt.Fprintf(w, "app %q %s cleared\n", app, label)
		return
	}
	_, _ = fmt.Fprintf(w, "app %q %s set to %s\n", app, label, value)
}
