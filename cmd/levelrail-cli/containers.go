package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// Stop, remove, and claim only act on orphaned containers; use apps stop/start/delete for managed ones.
// No verb, or a flag-like first argument, falls back to list for older invocations.
func runContainers(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	sub := "list"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = args[0]
		rest = args[1:]
	}

	switch sub {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, containersUsage(prog))
		return exitOK
	case "list":
		return runContainersList(prog, rest, stdout, stderr, lookupEnv)
	case "stop":
		return runContainersStop(prog, rest, stdout, stderr, lookupEnv)
	case "remove":
		return runContainersRemove(prog, rest, stdout, stderr, lookupEnv)
	case "orphans":
		return runContainersOrphans(prog, rest, stdout, stderr, lookupEnv)
	case "reap":
		return runContainersReap(prog, rest, stdout, stderr, lookupEnv)
	case "after-restore":
		return runContainersAfterRestore(prog, rest, stdout, stderr, lookupEnv)
	case "claim":
		return runContainersClaim(prog, rest, stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown containers subcommand %q\n\n", prog, sub)
		_, _ = fmt.Fprint(stderr, containersUsage(prog))
		return exitUsage
	}
}

// runContainersList implements "containers list": GET
// /api/v1/system/containers, every container on this node whether or
// not Levelrail manages it.
func runContainersList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "containers list", "print containers as a JSON array to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, containersUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	containers, err := client.ListContainers(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list containers: %w", err))
	}

	if err := renderResult(stdout, of.Format, of.Query, containers, func() { printContainersHuman(stdout, prog, containers) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// runContainersStop implements "containers stop <name>": POST
// /api/v1/system/containers/{name}/stop. 409 if the container is
// Levelrail-managed; use "apps stop" instead for those.
func runContainersStop(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "containers stop", "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s containers stop <name> [flags]\n\nStops an orphaned (not Levelrail-managed) container by its Docker name.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "containers stop", "container name"}, lookupEnv)
	if !ok {
		return exitCode
	}

	if err := client.StopOrphanedContainer(context.Background(), name); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("stop container %q: %w", name, err))
	}

	result := map[string]string{"status": "stopped", "container": name}
	return writeScheduledTaskResult(stdout, stderr, of, result, func() {
		_, _ = fmt.Fprintf(stdout, "container %q stopped\n", name)
	})
}

// No confirmation step: the server's orphan check (409 on managed containers) is the only guard.
func runContainersRemove(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "containers remove", "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s containers remove <name> [flags]\n\nRemoves an orphaned (not Levelrail-managed) container by its Docker\nname, stopping it first if still running. Irreversible.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "containers remove", "container name"}, lookupEnv)
	if !ok {
		return exitCode
	}

	if err := client.RemoveOrphanedContainer(context.Background(), name); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("remove container %q: %w", name, err))
	}

	result := map[string]string{"status": "removed", "container": name}
	return writeScheduledTaskResult(stdout, stderr, of, result, func() {
		_, _ = fmt.Fprintf(stdout, "container %q removed\n", name)
	})
}

func runContainersClaim(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "containers claim", "print the claim result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s containers claim <name> [flags]\n\nShows the running container and its data here as an external app.\nNothing is created, copied or restarted.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "containers claim", "container name"}, lookupEnv)
	if !ok {
		return exitCode
	}

	res, err := client.ClaimOrphanedContainer(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("claim container %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		for _, r := range res.Plan.Records {
			_, _ = fmt.Fprintf(stdout, "%s is now an external app. Nothing was copied or restarted.\n", r.Name)
		}
	})
}

func printContainersHuman(out io.Writer, prog string, containers []containerResource) {
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "STATUS\tNAME\tMANAGED\tIMAGE\tPORTS")
	var unmanaged []string
	for _, c := range containers {
		status := "stopped"
		if c.Running {
			status = "running"
		}
		managed := "yes"
		if !c.Managed {
			managed = "no"
			unmanaged = append(unmanaged, c.Name)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", status, c.Name, managed, c.Image, formatContainerPorts(c.Ports))
	}
	_ = tw.Flush()
	if len(unmanaged) == 0 {
		return
	}
	_, _ = fmt.Fprintln(out, "\nNot managed by Levelrail. Keep one as an external app:")
	for _, name := range unmanaged {
		_, _ = fmt.Fprintf(out, "  %s containers claim %s\n", prog, name)
	}
}

func formatContainerPorts(ports []containerPortResource) string {
	if len(ports) == 0 {
		return "-"
	}
	parts := make([]string, 0, len(ports))
	for _, p := range ports {
		parts = append(parts, fmt.Sprintf("%d->%d/%s", p.HostPort, p.ContainerPort, p.Protocol))
	}
	return strings.Join(parts, ", ")
}

func containersUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s containers [list] [flags]                       list every container on this node, managed or not
  %[1]s containers stop <name> [flags]                   stop an orphaned container
  %[1]s containers remove <name> [flags]                 remove an orphaned container
  %[1]s containers claim <name> [flags]                  keep the container as it is, as an external app
  %[1]s containers orphans [flags]                       leftover containers and volumes, with grace status
  %[1]s containers reap [--dry-run] [flags]              remove due leftovers now (the reaper also runs on a schedule)
  %[1]s containers after-restore <list|keep|remove|done> [flags]  decide on containers a restored backup does not know

stop/remove/claim only ever act on a container Levelrail does not
already manage (409 otherwise); for a %[1]s-managed app, use
"%[1]s apps stop/start/restart/delete <name>" instead, which update
desired state correctly rather than fighting the reconciler.

Run "%[1]s containers <subcommand> -h" for a subcommand's own flags.

Flags:
  --token string       API token (default: %[2]s env var, then the credentials file)
  --api-url string    control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string    named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                  print the result as JSON to stdout, nothing else
  --output string        output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string         JMESPath expression to filter the result before printing
  -h, --help            show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
