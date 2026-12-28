package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
	"time"
)

// runAppsVolumes dispatches get/attach/detach for an existing app's volumes. The mount applies at the next container create.
func runAppsVolumes(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsVolumesUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsVolumesUsage(prog))
		return exitOK
	case "get":
		return runAppsVolumesGet(prog, args[1:], stdout, stderr, lookupEnv)
	case "usage":
		return runAppsVolumesUsage(prog, args[1:], stdout, stderr, lookupEnv)
	case "attach":
		return runAppsVolumesAttach(prog, args[1:], stdout, stderr, lookupEnv)
	case "detach":
		return runAppsVolumesDetach(prog, args[1:], stdout, stderr, lookupEnv)
	case "ls":
		return runAppsVolumesLs(prog, args[1:], stdout, stderr, lookupEnv)
	case "cp":
		return runAppsVolumesCp(prog, args[1:], stdout, stderr, lookupEnv)
	case "rm":
		return runAppsVolumesRm(prog, args[1:], stdout, stderr, lookupEnv)
	case "export":
		return runAppsVolumesExport(prog, args[1:], stdout, stderr, lookupEnv)
	case "import":
		return runAppsVolumesImport(prog, args[1:], stdout, stderr, lookupEnv)
	case "wipe":
		return runAppsVolumesWipe(prog, args[1:], stdout, stderr, lookupEnv)
	case "growth-check":
		return runAppsVolumesGrow(prog, args[1:], stdout, stderr, lookupEnv)
	case "chown":
		return runAppsVolumesChown(prog, args[1:], stdout, stderr, lookupEnv)
	case "sqlite":
		return runAppsVolumesSqlite(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps volumes subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsVolumesUsage(prog))
		return exitUsage
	}
}

func appsVolumesUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps volumes get <name> [flags]                                          list an app's named Docker volumes
  %[1]s apps volumes usage [app] [flags]                               size, growth and days until full of app volumes
  %[1]s apps volumes attach <name> --name NAME --path PATH [flags]   attach a new named volume
  %[1]s apps volumes detach <name> --name NAME [flags]                remove an attached volume
  %[1]s apps volumes sqlite <app> <volume> [--use PATH [--preview]]   find SQLite databases and back one up safely
  %[1]s apps volumes ls <app> <volume> [path] [flags]                  list files in a volume
  %[1]s apps volumes cp <app> <volume> <src> <dst> [flags]             download or upload one file (remote side starts with ':')
  %[1]s apps volumes cp -r <app> <volume> <src> <dst> [flags]          download or upload a whole folder
  %[1]s apps volumes rm <app> <volume> <path> [flags]                  delete one file
  %[1]s apps volumes wipe <app> <volume> --yes [flags]                  delete all data in a stopped app's volume
  %[1]s apps volumes chown <app> <volume> [--yes] [flags]              fix who owns a volume's files
  %[1]s apps volumes export <app> <volume> --out FILE.tar.gz [flags]   save a whole volume as a tar.gz (also: volumes export)
  %[1]s apps volumes import <app> <volume> --in FILE.tar.gz [--force]   fill a volume of a stopped app from a tar.gz
  %[1]s apps volumes growth-check <app> <volume> --size 20G [--dry-run]         check free disk on the node for a bigger volume

NAME is the volume's logical name (lowercase letters, numbers, and
hyphens, starting with a letter), scoped to this service; PATH is the
absolute path it mounts at inside the container. The same volume can
also be declared in app.yaml's own volumes: block, which takes over on
the next redeploy.

Run "%[1]s apps volumes <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runAppsVolumesGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps volumes get", "print the app's volumes as JSON to stdout and nothing else", stderr)
	var history, from, to string
	fs.StringVar(&history, "size-history", "", "print used-byte samples for this volume instead of the list")
	fs.StringVar(&from, "from", "", "size history start (RFC3339, default 24h ago)")
	fs.StringVar(&to, "to", "", "size history end (RFC3339, default now)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps volumes get <name> [--size-history VOLUME [--from T] [--to T]] [flags]\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps volumes get", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}

	if history != "" {
		pts, err := client.VolumeSizeHistory(context.Background(), name, history, from, to)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("size history of volume %q on app %q: %w", history, name, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, pts, func() {
			if len(pts) == 0 {
				_, _ = fmt.Fprintln(stdout, "no size samples in this range")
			}
			for _, p := range pts {
				_, _ = fmt.Fprintf(stdout, "%s  %.0f bytes\n", p.At.Format(time.RFC3339), p.UsedBytes)
			}
		})
	}
	app, err := client.GetApp(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get volumes for app %q: %w", name, err))
	}

	return writeScheduledTaskResult(stdout, stderr, of, app.Volumes, func() { printAppVolumesHuman(stdout, app.Volumes) })
}

func runAppsVolumesAttach(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps volumes attach", "print the resulting volume list as JSON to stdout and nothing else", stderr)
	var volName, path string
	fs.StringVar(&volName, "name", "", "logical name for the new volume (required)")
	fs.StringVar(&path, "path", "", "absolute mount path inside the container (required)")
	var apply bool
	fs.BoolVar(&apply, "apply", false, "restart the app now so the new mount reaches the running container")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps volumes attach <name> --name NAME --path PATH [flags]\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "apps volumes attach", "app name")
	if !ok {
		return exitUsage
	}
	if volName == "" || path == "" {
		_, _ = fmt.Fprintf(stderr, "%s: apps volumes attach requires --name and --path\n\n", prog)
		fs.Usage()
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	app, err := client.GetApp(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get volumes for app %q: %w", name, err))
	}
	for _, v := range app.Volumes {
		if v.Name == volName {
			return reportError(stdout, stderr, jsonOut, newValidationError("volume %q already exists on app %q", volName, name))
		}
	}
	volumes := append(app.Volumes, appVolumeResource{Name: volName, ContainerPath: path}) //nolint:gocritic // append onto app.Volumes is intentional: this request's own copy, not reused afterward

	result, err := client.SetAppVolumes(context.Background(), name, setAppVolumesRequest{Volumes: volumes})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("attach volume %q to app %q: %w", volName, name, err))
	}
	ctx := context.Background()
	applied, code := false, exitOK
	if apply {
		var msg string
		if msg, applied, code = restartAfterWrite(ctx, client, prog, name, "attach volume "+volName, stderr); msg != "" {
			_, _ = fmt.Fprintln(stderr, msg)
		}
	}
	out := struct {
		apiclient.SetAppVolumesResponse
		Applied bool `json:"applied"`
	}{result, applied}
	if rc := writeScheduledTaskResult(stdout, stderr, of, out, func() {
		printAppVolumesHuman(stdout, result.Volumes)
		if !apply {
			_, _ = fmt.Fprintf(stdout, "the new mount applies at the next container create: run %s\n", applyCommand(ctx, client, prog, name))
		}
	}); rc != exitOK {
		return rc
	}
	return code
}

func runAppsVolumesDetach(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps volumes detach", "print the resulting volume list as JSON to stdout and nothing else", stderr)
	var volName string
	fs.StringVar(&volName, "name", "", "logical name of the volume to detach (required)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps volumes detach <name> --name NAME [flags]\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "apps volumes detach", "app name")
	if !ok {
		return exitUsage
	}
	if volName == "" {
		_, _ = fmt.Fprintf(stderr, "%s: apps volumes detach requires --name\n\n", prog)
		fs.Usage()
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	app, err := client.GetApp(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get volumes for app %q: %w", name, err))
	}
	volumes := make([]appVolumeResource, 0, len(app.Volumes))
	found := false
	for _, v := range app.Volumes {
		if v.Name == volName {
			found = true
			continue
		}
		volumes = append(volumes, v)
	}
	if !found {
		return reportError(stdout, stderr, jsonOut, newValidationError("volume %q not found on app %q", volName, name))
	}

	result, err := client.SetAppVolumes(context.Background(), name, setAppVolumesRequest{Volumes: volumes})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("detach volume %q from app %q: %w", volName, name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, result, func() {
		printAppVolumesHuman(stdout, result.Volumes)
		_, _ = fmt.Fprintf(stdout, "the change applies at the next container create: run %s apps apply %s\n", prog, name)
	})
}

func printAppVolumesHuman(out io.Writer, volumes []appVolumeResource) {
	if len(volumes) == 0 {
		_, _ = fmt.Fprintln(out, "volumes: none")
		return
	}
	_, _ = fmt.Fprintln(out, "volumes:")
	for _, v := range volumes {
		_, _ = fmt.Fprintf(out, "  - %s -> %s\n", v.Name, v.ContainerPath)
	}
}

func runAppsVolumesGrow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps volumes growth-check", "print the check as JSON to stdout and nothing else", stderr)
	var size string
	var dryRun bool
	fs.StringVar(&size, "size", "", "requested volume size such as 20G (required)")
	fs.BoolVar(&dryRun, "dry-run", false, "only report the check (volumes have no size limit, so this is always the case)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps volumes growth-check <app> <volume> --size 20G [--dry-run] [flags]\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "apps volumes growth-check", "an app and a volume", 2)
	if !ok {
		return exitUsage
	}
	if size == "" {
		_, _ = fmt.Fprintf(stderr, "%s: apps volumes growth-check requires --size\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.CheckVolumeGrow(context.Background(), rest[0], rest[1], size, dryRun)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("growth check for %s/%s: %w", rest[0], rest[1], err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		verdict := "yes"
		if !res.CanGrow {
			verdict = "no: " + res.Reason
		}
		_, _ = fmt.Fprintf(stdout, "can grow to %s: %s\n", size, verdict)
		if res.UsedBytes != nil {
			_, _ = fmt.Fprintf(stdout, "used: %d bytes\n", *res.UsedBytes)
		}
		if res.NodeFreeBytes != nil {
			_, _ = fmt.Fprintf(stdout, "node free disk: %d bytes\n", *res.NodeFreeBytes)
		}
		_, _ = fmt.Fprintf(stdout, "%s\n%s\n", res.Note, res.TransferPointer)
	})
}
