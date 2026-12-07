package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runDatabasesDrill implements "databases drill schedule|history".
func runDatabasesDrill(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: c02b8d8a2a13
	if len(args) > 0 {
		switch args[0] {
		case "schedule":
			return runDatabasesDrillSchedule(prog, args[1:], stdout, stderr, lookupEnv)
		case "history":
			return runDatabasesDrillHistory(prog, args[1:], stdout, stderr, lookupEnv)
		}
	}
	_, _ = fmt.Fprint(stderr, databasesDrillUsage(prog))
	return 2
}

func runDatabasesDrillSchedule(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newProtectionCmd(prog, "databases drill schedule", databasesDrillUsage(prog), stdout, stderr, lookupEnv)
	var every string
	c.fs.StringVar(&every, "every", "", "cadence: off, Nh, Nd or default (inherit the global interval); omit to show")
	rest, exit, ok := c.parse(args, 1)
	if !ok {
		return exit
	}
	ctx := context.Background()
	sc := rest[0]
	var (
		got apiclient.DatabaseDrillScheduleResource
		err error
	)
	if every != "" {
		got, err = c.client.SetDatabaseDrillSchedule(ctx, sc, every)
	} else {
		got, err = c.client.GetDatabaseDrillSchedule(ctx, sc)
	}
	if err != nil {
		return c.fail(fmt.Errorf("drill schedule %q: %w", sc, err))
	}
	return c.render(got, func() {
		note := ""
		if got.Inherited {
			note = " (global interval)"
		}
		_, _ = fmt.Fprintf(stdout, "%s: restore drill every %s%s\n", got.Database, got.Every, note)
	})
}

func runDatabasesDrillHistory(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newProtectionCmd(prog, "databases drill history", databasesDrillUsage(prog), stdout, stderr, lookupEnv)
	rest, exit, ok := c.parse(args, 1)
	if !ok {
		return exit
	}
	res, err := c.client.ListDatabaseDrills(context.Background(), rest[0])
	if err != nil {
		return c.fail(fmt.Errorf("drill history %q: %w", rest[0], err))
	}
	return c.render(res, func() {
		if len(res.Drills) == 0 {
			_, _ = fmt.Fprintf(stdout, "no restore drills have run for %s\n", res.Database)
			return
		}
		for _, d := range res.Drills {
			line := fmt.Sprintf("%s  %-7s %6d ms  %d bytes", d.StartedAt, d.Status, d.DurationMS, d.Bytes)
			if d.Error != "" {
				line += "  " + strings.TrimSpace(d.Error)
			}
			_, _ = fmt.Fprintln(stdout, line)
		}
	})
}

func databasesDrillUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s databases drill schedule <name> [--every 7d|12h|off|default] [flags]   show or set the unattended restore drill cadence
  %[1]s databases drill history <name> [flags]                                 pass and fail trend of the kept drills

A drill restores the newest backup into a scratch container, checks it against
the backup record and removes the container. "off" stops drills for this
database, "default" follows the global interval again.

Flags:
  --every string         cadence: off, Nh, Nd or default
  --token string         API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                 print the result as JSON to stdout, nothing else
  --output string        output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string         JMESPath expression to filter the result before printing
  -h, --help             show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
