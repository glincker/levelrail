package main

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/glincker/levelrail/internal/apiclient"
)

// debugStopTimeout bounds the cleanup call after a session; the server removes the copy anyway at its time limit.
const debugStopTimeout = 15 * time.Second

// runAppsDebug implements "apps debug <app>": start a copy of an app version that waits
// instead of running the app, open a shell in it and remove it when the shell ends.
func runAppsDebug(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps debug", "print the result as JSON to stdout and nothing else", stderr)
	var service, deployID, attach, stop string
	var ttl time.Duration
	var keep, list bool
	fs.StringVar(&service, "service", "", "service key of a multi-service app (uses <app>-<service>)")
	fs.StringVar(&deployID, "deploy", "", "deploy ID whose version to open (default: the app's current version)")
	fs.DurationVar(&ttl, "ttl", 0, "how long the copy may live, e.g. 30m (default and maximum: the server's settings)")
	fs.BoolVar(&keep, "keep", false, "keep the copy after the shell ends, until its time limit; without a terminal, only start it")
	fs.BoolVar(&list, "list", false, "list the app's debug copies")
	fs.StringVar(&attach, "attach", "", "open a shell in this existing copy, and keep it afterwards")
	fs.StringVar(&stop, "stop", "", "remove this copy")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsDebugUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, err) }
	name, ok := requireOneArg(fs, stderr, prog, "apps debug", "app name")
	if !ok {
		return exitUsage
	}
	modes := 0
	for _, on := range []bool{list, attach != "", stop != ""} {
		if on {
			modes++
		}
	}
	if modes > 1 || (modes == 1 && (deployID != "" || ttl != 0 || keep)) {
		return fail(newValidationError("--list, --attach and --stop work alone, without each other or --deploy, --ttl and --keep"))
	}
	if ttl < 0 || (ttl > 0 && ttl < time.Second) {
		return fail(newValidationError("--ttl must be at least 1s"))
	}

	app := serviceAppName(name, service)
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	profile := resolveProfile(profileFlag, lookupEnv)
	creds := terminalCredentials{
		APIURL: resolveAPIURL(apiURLFlag, lookupEnv, prog, profile),
		Token:  resolveToken(tokenFlag, lookupEnv, prog, profile),
	}
	ctx := context.Background()
	switch {
	case list:
		copies, err := client.ListDebugCopies(ctx, app)
		if err != nil {
			return fail(fmt.Errorf("list debug copies of %q: %w", app, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, copies, func() {
			if len(copies) == 0 {
				_, _ = fmt.Fprintf(stdout, "no debug copies of %q\n", app)
			}
			for _, c := range copies {
				_, _ = fmt.Fprintf(stdout, "%s  %s  removed at %s\n", c.ID, c.Image, c.ExpiresAt.Local().Format(time.RFC3339))
			}
		})
	case stop != "":
		if err := client.DeleteDebugCopy(ctx, app, stop); err != nil {
			return fail(fmt.Errorf("remove debug copy %q: %w", stop, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, map[string]string{"id": stop, "status": "removed"}, func() {
			_, _ = fmt.Fprintf(stdout, "removed debug copy %s\n", stop)
		})
	case attach != "":
		return openDebugShell(prog, app, attach, creds, stdout, stderr)
	}

	interactive := term.IsTerminal(int(os.Stdin.Fd())) && !jsonOut && of.Format != outputJSON && of.Query == ""
	if !interactive && !keep {
		return fail(newValidationError("a shell needs a terminal on stdin and text output; add --keep to only start the copy, then open it with --attach ID"))
	}
	dc, err := client.CreateDebugCopy(ctx, app, apiclient.DebugCopyRequest{DeployID: deployID, TTLSeconds: int(ttl.Seconds())})
	if err != nil {
		return fail(fmt.Errorf("start debug copy of %q: %w", app, err))
	}
	if !interactive {
		return writeScheduledTaskResult(stdout, stderr, of, dc, func() {
			_, _ = fmt.Fprintf(stdout, "started debug copy %s of %s, removed at %s\nopen a shell: %s apps debug %s --attach %s\n",
				dc.ID, dc.Image, dc.ExpiresAt.Local().Format(time.RFC3339), prog, app, dc.ID)
		})
	}
	_, _ = fmt.Fprintf(stderr, "debug copy %s of %s, removed at %s\nvolumes are not mounted, no traffic reaches it\n", dc.ID, dc.Image, dc.ExpiresAt.Local().Format(time.RFC3339))
	if len(dc.OriginalCommand) > 0 {
		_, _ = fmt.Fprintf(stderr, "the app starts with: %s\n", quoteArgv(dc.OriginalCommand))
	}
	code := openDebugShell(prog, app, dc.ID, creds, stdout, stderr)
	if keep {
		_, _ = fmt.Fprintf(stderr, "kept; open it again: %s apps debug %s --attach %s\n", prog, app, dc.ID)
		return code
	}
	stopCtx, cancel := context.WithTimeout(ctx, debugStopTimeout)
	defer cancel()
	if err := client.DeleteDebugCopy(stopCtx, app, dc.ID); err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: could not remove the copy now, the server removes it at its time limit: %v\n", prog, err)
	}
	return code
}

func openDebugShell(prog, app, copyID string, creds terminalCredentials, stdout, stderr io.Writer) int {
	return runInteractiveTerminal(prog, creds, func(rows, cols int) (string, error) {
		return debugTerminalURL(creds.APIURL, app, copyID, rows, cols)
	}, stdout, stderr)
}

func debugTerminalURL(apiURL, app, copyID string, rows, cols int) (string, error) {
	target, err := terminalURL(apiURL, app, nil, rows, cols)
	if err != nil {
		return "", err
	}
	return target + "&debug_copy=" + url.QueryEscape(copyID), nil
}

// quoteArgv quotes argv so it can be pasted into a POSIX shell.
func quoteArgv(argv []string) string {
	out := make([]string, len(argv))
	for i, a := range argv {
		if a != "" && strings.Trim(a, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_@%+=:,./-") == "" {
			out[i] = a
			continue
		}
		out[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(out, " ")
}

func appsDebugUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps debug <app-name> [--deploy ID] [--ttl 30m] [--keep] [flags]
  %[1]s apps debug <app-name> --list | --attach ID | --stop ID [flags]

Opens a shell in a copy of an app that will not start. The copy has the
app's image, variables and network, but waits instead of running the app,
so you can look at files and run the start command by hand. It gets no
domain, no ports and no volumes, and is removed when the shell ends or at
its time limit.

Needs the same access as "apps exec": the root ability, and exec access
on for the app.

Flags:
  --service string         service key of a multi-service app (uses <app>-<service>)
  --deploy string          deploy ID whose version to open (default: the current version)
  --ttl duration           how long the copy may live (default and maximum: the server's settings)
  --keep                   keep the copy after the shell ends, until its time limit
  --list                   list the app's debug copies
  --attach string          open a shell in this existing copy
  --stop string            remove this copy
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string         control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string         named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                   print the result as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
