package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"path"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runControlPlaneStandby(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 02edb077263c
	if len(args) > 0 {
		switch args[0] {
		case "show":
			return runStandbyShow(prog, args[1:], stdout, stderr, lookupEnv)
		case "set":
			return runStandbySet(prog, args[1:], stdout, stderr, lookupEnv)
		}
	}
	_, _ = fmt.Fprintf(stderr, `Usage:
  %[1]s control-plane-backups standby show [flags]                     status of the standby copy
  %[1]s control-plane-backups standby set --target ID [flags]          keep a standby copy on that backup target
  %[1]s control-plane-backups standby set --off                        turn it off

The copy is encrypted to the disaster recovery recipients and never holds the master key.
`, prog)
	return exitUsage
}

func runStandbyShow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, urlP, profileP, jsonP, outP, queryP := apiFlagSet(prog, "control-plane-backups standby show", "print the status as JSON to stdout and nothing else", stderr)
	client, jsonOut, of, code, ok := drClient(prog, fs, args, apiFlagPtrs{tokenP, urlP, profileP, jsonP, outP, queryP}, stderr, lookupEnv)
	if !ok {
		return code
	}
	st, err := client.GetControlPlaneStandby(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get standby copy: %w", err))
	}
	return writeResult(stdout, stderr, of, st, func() {
		printStandby(stdout, st)
		printStandbyRestore(context.Background(), stdout, client, st)
	})
}

func runStandbySet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, urlP, profileP, jsonP, outP, queryP := apiFlagSet(prog, "control-plane-backups standby set", "print the status as JSON to stdout and nothing else", stderr)
	target := fs.String("target", "", "backup target id that keeps the copy")
	off := fs.Bool("off", false, "turn the standby copy off")
	interval := fs.Duration("interval", 0, "how often the copy is brought up to date, for example 5m")
	staleAfter := fs.Duration("stale-after", 0, "report the copy stale after this long, for example 30m")
	client, jsonOut, of, code, ok := drClient(prog, fs, args, apiFlagPtrs{tokenP, urlP, profileP, jsonP, outP, queryP}, stderr, lookupEnv)
	if !ok {
		return code
	}
	var req apiclient.ControlPlaneStandbyRequest
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "target":
			req.TargetID = target
		case "interval":
			v := interval.String()
			req.Interval = &v
		case "stale-after":
			v := staleAfter.String()
			req.StaleAfter = &v
		}
	})
	if *off {
		empty := ""
		req.TargetID = &empty
	}
	if req.TargetID == nil && req.Interval == nil && req.StaleAfter == nil {
		_, _ = fmt.Fprintln(stderr, "nothing to change: pass --target, --off, --interval or --stale-after")
		return exitUsage
	}
	st, err := client.SetControlPlaneStandby(context.Background(), req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set standby copy: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, st, func() { printStandby(stdout, st) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if req.TargetID != nil {
		_, _ = fmt.Fprintln(stderr, "note: copies already written to a previous target are not deleted")
	}
	return exitOK
}

func printStandby(out io.Writer, st apiclient.ControlPlaneStandby) {
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	row := func(k, v string) { _, _ = fmt.Fprintf(tw, "%s\t%s\n", k, v) }
	row("State", st.State)
	row("Destination", orNone(st.TargetID))
	if st.TargetID != "" {
		row("Interval", (time.Duration(st.IntervalSeconds) * time.Second).String())
		row("Stale after", (time.Duration(st.StaleAfterSeconds) * time.Second).String())
		row("Last confirmed", orNone(st.LastSyncAt))
		row("Last upload", orNone(st.LastShipAt))
		if st.ObjectKey != "" {
			row("Object", st.ObjectKey)
			row("Size", fmt.Sprintf("%d KB", st.SizeBytes/1024))
		}
		if st.Error != "" {
			row("Error", st.Error)
		}
	}
	_ = tw.Flush()
}

type backupTargetGetter interface {
	GetBackupTarget(ctx context.Context, id string) (apiclient.BackupTargetResource, error)
}

// printStandbyRestore prints the command that works once this server is gone.
func printStandbyRestore(ctx context.Context, out io.Writer, client backupTargetGetter, st apiclient.ControlPlaneStandby) {
	if !strings.HasPrefix(st.ObjectKey, "cp-standby/") {
		return
	}
	bucket, flags := "<bucket>", ""
	if t, err := client.GetBackupTarget(ctx, st.TargetID); err == nil {
		if t.Provider == "local" || t.Provider == "sftp" || t.Provider == "share" {
			_, _ = fmt.Fprintf(out, "\nRestore: fetch %s and its .json from that target, then levelrail restore --from <file> --identity <file>\n", st.ObjectKey)
			return
		}
		bucket = t.Bucket
		if t.Endpoint != "" {
			flags += " --endpoint " + shellQuote(t.Endpoint)
		}
		if t.Region != "" {
			flags += " --region " + shellQuote(t.Region)
		}
	}
	_, _ = fmt.Fprintf(out, "\nRestore command (keep it off this server, with the age identity):\n  levelrail restore --from s3://%s/%s/ --identity <file>%s\n", bucket, path.Dir(st.ObjectKey), flags)
}
