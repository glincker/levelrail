package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func externalAppsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s external-apps list [flags]                              list stacks another tool runs, with their state
  %[1]s external-apps claim <stack or container> [flags]        show a stack here as it is; nothing is copied or restarted
  %[1]s external-apps get <name> [flags]                        show one app and its containers
  %[1]s external-apps logs <name> [--container C] [--lines N]   print recent output of one container
  %[1]s external-apps start <name> [flags]                      start its stopped containers
  %[1]s external-apps stop <name> [flags]                       stop its running containers
  %[1]s external-apps set-project <name> [--project ID]         file it under a project, or under none
  %[1]s external-apps release <name> [flags]                    forget the app; its containers keep running

Run "%[1]s external-apps <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runExternalApps(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, externalAppsUsage(prog))
		return exitUsage
	}
	sub := args[0]
	switch sub {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, externalAppsUsage(prog))
		return exitOK
	case "list", "claim", "get", "logs", "start", "stop", "set-project", "release":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown external-apps subcommand %q\n\n", prog, sub)
		_, _ = fmt.Fprint(stderr, externalAppsUsage(prog))
		return exitUsage
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "external-apps "+sub, "print JSON to stdout and nothing else", stderr)
	var container, project string
	var lines int
	switch sub {
	case "logs":
		fs.StringVar(&container, "container", "", "container to read (default: the first one)")
		fs.IntVar(&lines, "lines", 0, "how many recent lines (default: the server's setting)")
	case "set-project":
		fs.StringVar(&project, "project", "", "project ID; leave empty to take the app out of its project")
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, code, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return code
	}
	var name string
	if sub != "list" {
		if name, ok = requireOneArg(fs, stderr, prog, "external-apps "+sub, "name"); !ok {
			return exitUsage
		}
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	var data any
	var app apiclient.ExternalApp
	var err error
	show := func() { printExternalApp(stdout, app) }
	switch sub {
	case "list":
		var apps []apiclient.ExternalApp
		apps, err = client.ListExternalApps(ctx)
		data, show = apps, func() { printExternalApps(stdout, apps) }
	case "claim":
		var res apiclient.AdoptInPlace
		res, err = client.ClaimExternalApp(ctx, name)
		data, show = res, func() {
			for _, r := range res.Plan.Records {
				_, _ = fmt.Fprintf(stdout, "%s is now an external app with %d containers. Nothing was changed.\n", r.Name, len(r.Containers))
			}
		}
	case "logs":
		var logs apiclient.ExternalAppLogs
		logs, err = client.ExternalAppLogs(ctx, name, container, lines)
		data, show = logs, func() { _, _ = fmt.Fprint(stdout, logs.Logs) }
	case "release":
		err = client.ReleaseExternalApp(ctx, name)
		data, show = map[string]string{"released": name}, func() {
			_, _ = fmt.Fprintf(stdout, "released %s; its containers were left as they are\n", name)
		}
	default:
		app, err = externalAppCall(ctx, client, sub, name, project)
		data = app
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("external-apps %s: %w", sub, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, data, show); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func externalAppCall(ctx context.Context, client *apiclient.Client, sub, name, project string) (apiclient.ExternalApp, error) {
	switch sub {
	case "start":
		return client.StartExternalApp(ctx, name)
	case "stop":
		return client.StopExternalApp(ctx, name)
	case "set-project":
		return client.SetExternalAppProject(ctx, name, project)
	}
	return client.GetExternalApp(ctx, name)
}

func printExternalApps(out io.Writer, apps []apiclient.ExternalApp) {
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tSTATUS\tRUNNING\tPROJECT")
	for _, a := range apps {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d/%d\t%s\n", a.Name, a.Status, a.Running, len(a.Containers), a.ProjectID)
	}
	_ = tw.Flush()
}

func printExternalApp(out io.Writer, a apiclient.ExternalApp) {
	printExternalApps(out, []apiclient.ExternalApp{a})
	_, _ = fmt.Fprintln(out)
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "CONTAINER\tSTATE\tIMAGE")
	for _, c := range a.Containers {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", c.Name, c.State, c.Image)
	}
	_ = tw.Flush()
}
