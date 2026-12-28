package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const appsCommandsUsage = `Usage:
  %[1]s apps commands list <app>
  %[1]s apps commands add <app> <name> --command "..." [--run-ability deploy] [--no-confirm]
  %[1]s apps commands rm <app> <name>
  %[1]s apps commands run <app> <name> [--yes]
  %[1]s apps commands runs <app> <name>
`

// runAppsCommands implements "apps commands": named commands run in an app's container.
func runAppsCommands(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 3378f7153426
	verbs := map[string]int{"list": 1, "add": 2, "rm": 2, "run": 2, "runs": 2}
	if len(args) == 0 || verbs[args[0]] == 0 {
		_, _ = fmt.Fprintf(stderr, appsCommandsUsage, prog)
		return exitUsage
	}
	verb, label := args[0], "apps commands "+args[0]
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, label, "print JSON to stdout and nothing else", stderr)
	var command, runAbility string
	var noConfirm, yes bool
	switch verb {
	case "add":
		fs.StringVar(&command, "command", "", "shell command to run in the app's container (required)")
		fs.StringVar(&runAbility, "run-ability", "", `who may run it: "root" (default) or "deploy"`)
		fs.BoolVar(&noConfirm, "no-confirm", false, "run without asking for confirmation")
	case "run":
		fs.BoolVar(&yes, "yes", false, "confirm a command that asks for confirmation")
	}
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, appsCommandsUsage, prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos, ok := requireArgs(fs, stderr, prog, label, "app and command name", verbs[verb])
	if !ok {
		return exitUsage
	}
	if verb == "add" && command == "" {
		_, _ = fmt.Fprintf(stderr, "%s: %s: --command is required\n", prog, label)
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	app := pos[0]
	switch verb {
	case "list":
		res, err := client.ListAppCommands(ctx, app)
		if err != nil {
			return fail(err)
		}
		return writeScheduledTaskResult(stdout, stderr, of, res, func() {
			for _, c := range res {
				_, _ = fmt.Fprintf(stdout, "%s\t%s\t%s\n", c.Name, c.RunAbility, sanitizeServerText(c.Command))
			}
		})
	case "add":
		confirm := !noConfirm
		res, err := client.SaveAppCommand(ctx, app, pos[1], apiclient.AppCommandRequest{Command: command, Confirm: &confirm, RunAbility: runAbility})
		if err != nil {
			return fail(err)
		}
		return writeScheduledTaskResult(stdout, stderr, of, res, func() { _, _ = fmt.Fprintf(stdout, "saved %s\n", res.Name) })
	case "rm":
		if err := client.DeleteAppCommand(ctx, app, pos[1]); err != nil {
			return fail(err)
		}
		return writeScheduledTaskResult(stdout, stderr, of, map[string]string{"deleted": pos[1]}, func() { _, _ = fmt.Fprintf(stdout, "removed %s\n", pos[1]) })
	case "runs":
		res, err := client.ListAppCommandRuns(ctx, app, pos[1])
		if err != nil {
			return fail(err)
		}
		return writeScheduledTaskResult(stdout, stderr, of, res, func() {
			for _, r := range res {
				_, _ = fmt.Fprintf(stdout, "%s\texit %d\t%s\n", r.StartedAt.Format(time.RFC3339), r.ExitCode, sanitizeServerText(r.Actor))
			}
		})
	default:
		confirm := ""
		if yes {
			confirm = pos[1]
		}
		res, err := client.RunAppCommand(ctx, app, pos[1], confirm)
		if err != nil {
			return fail(err)
		}
		code := writeScheduledTaskResult(stdout, stderr, of, res, func() {
			_, _ = fmt.Fprintln(stdout, sanitizeServerText(res.Output))
			if res.Error != "" {
				_, _ = fmt.Fprintln(stderr, sanitizeServerText(res.Error))
			}
		})
		if code == exitOK && res.ExitCode != 0 {
			return exitCheckFailed
		}
		return code
	}
}
