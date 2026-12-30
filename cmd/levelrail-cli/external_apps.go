package main

import (
	"context"
	"fmt"
	"io"
	"os"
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
  %[1]s external-apps restart <name> --yes [flags]              stop and start its running containers
  %[1]s external-apps volumes <name> [flags]                    named volumes and their recent backups
  %[1]s external-apps backup <name> --volume V --target ID      copy one volume to a backup target
  %[1]s external-apps download <name> --volume V --backup ID --out FILE
  %[1]s external-apps set-project <name> [--project ID]         file it under a project, or under none
  %[1]s external-apps release <name> [flags]                    forget the app; its containers keep running

Domain and HTTPS, without touching the container:
  %[1]s domains standalone add <domain> --target container:NAME:PORT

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
	case "list", "claim", "get", "logs", "start", "stop", "restart", "volumes", "backup", "download", "set-project", "release":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown external-apps subcommand %q\n\n", prog, sub)
		_, _ = fmt.Fprint(stderr, externalAppsUsage(prog))
		return exitUsage
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "external-apps "+sub, "print JSON to stdout and nothing else", stderr)
	var container, project, volume, target, backupID, outPath string
	var lines int
	var yes bool
	switch sub {
	case "restart":
		fs.BoolVar(&yes, "yes", false, "confirm: the app is briefly down")
	case "logs":
		fs.StringVar(&container, "container", "", "container to read (default: the first one)")
		fs.IntVar(&lines, "lines", 0, "how many recent lines (default: the server's setting)")
	case "backup":
		fs.StringVar(&volume, "volume", "", "volume name, from the volumes subcommand")
		fs.StringVar(&target, "target", "", "backup target ID")
	case "download":
		fs.StringVar(&volume, "volume", "", "volume name, from the volumes subcommand")
		fs.StringVar(&backupID, "backup", "", "backup ID, from the volumes subcommand")
		fs.StringVar(&outPath, "out", "", "file to write")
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
	if (sub == "backup" && (volume == "" || target == "")) || (sub == "download" && (volume == "" || backupID == "" || outPath == "")) {
		return usageError(stderr, prog, fmt.Sprintf("external-apps %s: missing a required flag, see -h", sub))
	}
	if sub == "restart" && !yes {
		return usageError(stderr, prog, "external-apps restart interrupts the app; add --yes to confirm")
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	var data any
	var app apiclient.ExternalApp
	var err error
	show := func() {
		printExternalApp(stdout, app)
		printExternalNext(stdout, prog, []apiclient.ExternalApp{app})
	}
	switch sub {
	case "list":
		var apps []apiclient.ExternalApp
		apps, err = client.ListExternalApps(ctx)
		data, show = apps, func() {
			printExternalApps(stdout, apps)
			printExternalNext(stdout, prog, apps)
		}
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
		data, show = logs, func() { _, _ = fmt.Fprint(stdout, safeLogText(logs.Logs)) }
	case "volumes":
		var volumes []apiclient.ExternalAppVolume
		volumes, err = client.ExternalAppVolumes(ctx, name)
		data, show = volumes, func() { printExternalVolumes(stdout, volumes) }
	case "backup":
		var run apiclient.BackupHistoryResource
		run, err = client.BackupExternalAppVolume(ctx, name, volume, target)
		data, show = run, func() {
			_, _ = fmt.Fprintf(stdout, "backup %s started; check it with: %s external-apps volumes %s\n", run.ID, prog, name)
		}
	case "download":
		var body []byte
		if body, err = client.DownloadExternalAppBackup(ctx, name, volume, backupID); err == nil {
			err = os.WriteFile(outPath, body, 0o600)
		}
		data, show = map[string]any{"file": outPath, "bytes": len(body)}, func() {
			_, _ = fmt.Fprintf(stdout, "wrote %d bytes to %s\n", len(body), outPath)
		}
	case "release":
		err = client.ReleaseExternalApp(ctx, name)
		data, show = map[string]string{"released": name}, func() {
			_, _ = fmt.Fprintf(stdout, "released %s; its containers were left as they are\n", name)
		}
	default:
		app, err = externalAppCall(ctx, client, sub, name, project)
		data = app
		if sub == "get" {
			status := show
			show = func() {
				status()
				printExternalGetNext(stdout, prog, app)
			}
		}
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
	case "restart":
		return client.RestartExternalApp(ctx, name)
	case "set-project":
		return client.SetExternalAppProject(ctx, name, project)
	}
	return client.GetExternalApp(ctx, name)
}

func printExternalApps(out io.Writer, apps []apiclient.ExternalApp) {
	tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tSTATUS\tRUNNING\tPROJECT")
	for _, a := range apps {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d/%d\t%s\n", a.Name, a.Status, a.Running, len(a.Containers), a.ProjectID)
	}
	_ = tw.Flush()
}

func printExternalVolumes(out io.Writer, volumes []apiclient.ExternalAppVolume) {
	tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "VOLUME\tPATH\tBACKUP\tSTATUS\tSTARTED")
	var skipped []apiclient.ExternalAppVolume
	for _, v := range volumes {
		if v.Skipped {
			skipped = append(skipped, v)
			continue
		}
		if len(v.Backups) == 0 {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t-\tnever backed up\t-\n", v.Name, v.Path)
		}
		for _, b := range v.Backups {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", v.Name, v.Path, b.ID, b.Status, b.StartedAt)
		}
	}
	_ = tw.Flush()
	if len(skipped) > 0 {
		_, _ = fmt.Fprintln(out, "\nHost folders not backed up:")
		for _, v := range skipped {
			_, _ = fmt.Fprintf(out, "  %s -> %s\n", v.Source, v.Path)
		}
	}
}

// printExternalNext names the command to run for each app that is not up.
func printExternalNext(out io.Writer, prog string, apps []apiclient.ExternalApp) {
	for _, a := range apps {
		switch a.Status {
		case "stopped", "partial":
			_, _ = fmt.Fprintf(out, "\n%s is %s. Start it: %s external-apps start %s\n", a.Name, a.Status, prog, a.Name)
		case "missing":
			_, _ = fmt.Fprintf(out, "\n%s has no containers left. Recreate them in the tool that ran it, or forget it: %s external-apps release %s\n", a.Name, prog, a.Name)
		}
	}
}

// printExternalGetNext says what a claimed app still lacks: a domain and a backup.
func printExternalGetNext(out io.Writer, prog string, a apiclient.ExternalApp) {
	container := "NAME"
	if len(a.Containers) > 0 {
		container = a.Containers[0].Name
	}
	_, _ = fmt.Fprintf(out, "\nNext, add HTTPS: %s domains standalone add <domain> --target container:%s:PORT\n", prog, container)
	_, _ = fmt.Fprintf(out, "First backup: %s external-apps volumes %s, then external-apps backup %s\n", prog, a.Name, a.Name)
	_, _ = fmt.Fprintln(out, "Not done: this app is not built, deployed or updated from here; keep doing that where it runs now.")
}

func printExternalApp(out io.Writer, a apiclient.ExternalApp) {
	printExternalApps(out, []apiclient.ExternalApp{a})
	_, _ = fmt.Fprintln(out)
	tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "CONTAINER\tSTATE\tIMAGE")
	for _, c := range a.Containers {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", c.Name, c.State, c.Image)
	}
	_ = tw.Flush()
}
