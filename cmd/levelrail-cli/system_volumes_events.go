package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runSystemEvents implements "system events": a live tail of docker daemon events.
func runSystemEvents(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 932e0fc9f939
	fs, tokenP, apiP, profileP, jsonP, outP, queryP := apiFlagSet(prog, "system events", "print each event as one JSON line", stderr)
	var app, node string
	fs.StringVar(&app, "app", "", "only events of this app")
	fs.StringVar(&node, "node", "", "node ID (default: the control plane's own node)")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s system events [--app NAME] [--node ID] [flags]\n\nTails docker container events until interrupted.\n\nFlags:\n", prog))
	token, apiURL, profile, jsonOut, _, code, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiP, profileP, jsonP, outP, queryP}, prog, stderr)
	if !ok {
		return code
	}
	client := apiClientFromFlags(prog, apiURL, token, profile, lookupEnv)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := client.StreamDockerEvents(ctx, node, app, func(e apiclient.DockerEventResource) error {
		if jsonOut {
			return writeJSONLine(stdout, e)
		}
		_, werr := fmt.Fprintf(stdout, "%s  %-8s %-10s %s  app=%s\n", e.Time, e.Type, e.Action, e.Name, e.App)
		return werr
	})
	if err != nil && ctx.Err() == nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("docker events: %w", err))
	}
	return exitOK
}

// runVolumesSystem implements "volumes list|inspect|rm" for named volumes of the whole instance.
func runVolumesSystem(prog, sub string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "volumes " + sub
	fs, tokenP, apiP, profileP, jsonP, outP, queryP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var force, yes bool
	if sub == "rm" {
		fs.BoolVar(&yes, "yes", false, "skip the confirmation prompt")
		fs.BoolVar(&force, "force", false, "also remove a volume an app or database owns (it must not be attached)")
	}
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %[1]s volumes list [flags]\n  %[1]s volumes inspect NAME [flags]\n  %[1]s volumes rm NAME [--force] [--yes] [flags]\n\nrm destroys the volume data, so it asks first; without a terminal, pass --yes.\nIt refuses an attached or protected volume and an owned one without --force.\n\nFlags:\n", prog))
	token, apiURL, profile, jsonOut, of, code, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiP, profileP, jsonP, outP, queryP}, prog, stderr)
	if !ok {
		return code
	}
	client := apiClientFromFlags(prog, apiURL, token, profile, lookupEnv)
	ctx := context.Background()
	switch sub {
	case "list":
		vols, err := client.ListSystemVolumes(ctx)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list volumes: %w", err))
		}
		return renderVolumes(stdout, stderr, of, vols, func() { printSystemVolumes(stdout, vols) })
	case "inspect":
		rest, ok := requireArgs(fs, stderr, prog, label, "a volume name", 1)
		if !ok {
			return exitUsage
		}
		v, err := client.GetSystemVolume(ctx, rest[0])
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("inspect volume: %w", err))
		}
		return renderVolumes(stdout, stderr, of, v, func() { printSystemVolumes(stdout, []apiclient.SystemVolumeResource{v}) })
	}
	rest, ok := requireArgs(fs, stderr, prog, label, "a volume name", 1)
	if !ok {
		return exitUsage
	}
	if err := confirmAction(stdinSource, stderr, fmt.Sprintf("Remove volume %s and its data for good", rest[0]), yes, "--yes"); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if err := client.DeleteSystemVolume(ctx, rest[0], force); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("remove volume: %w", err))
	}
	return writeResult(stdout, stderr, of, map[string]any{"name": rest[0], "removed": true}, func() {
		_, _ = fmt.Fprintf(stdout, "removed %s\n", rest[0])
	})
}

func renderVolumes(stdout, stderr io.Writer, of outputFlags, data any, table func()) int {
	if err := renderResult(stdout, of.Format, of.Query, data, table); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printSystemVolumes(out io.Writer, vols []apiclient.SystemVolumeResource) {
	if len(vols) == 0 {
		_, _ = fmt.Fprintln(out, "no volumes")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tOWNER\tMOUNTED\tSIZE_BYTES\tCREATED_AT")
	for _, v := range vols {
		size := "unknown"
		if v.SizeBytes != nil {
			size = fmt.Sprintf("%d", *v.SizeBytes)
		}
		owner := v.Owner
		if owner == "" {
			owner = "-"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%t\t%s\t%s\n", v.Name, owner, v.Mounted, size, v.CreatedAt)
	}
	_ = tw.Flush()
}
