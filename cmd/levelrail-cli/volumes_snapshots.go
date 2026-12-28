package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
)

// runVolumesSnapshots implements "volumes snapshots".
func runVolumesSnapshots(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 75d3f7687a26
	const label = "volumes snapshots"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	create := fs.Bool("create", false, "take a snapshot now")
	rollback := fs.String("rollback", "", "snapshot to roll back to, previews without --confirm")
	confirm := fs.String("confirm", "", "type the volume name to roll back")
	destroys := fs.String("destroys", "", "newer snapshots the preview says will be destroyed, comma separated")
	keep := fs.Int("prune-keep", 0, "delete all but the newest N snapshots, previews without --confirm")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s volumes snapshots <volume> [--create | --rollback SNAPSHOT [--confirm VOLUME [--destroys NAMES]] | --prune-keep N [--confirm VOLUME]] [flags]\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	if len(args) == 0 || args[0] == "" || args[0][0] == '-' {
		fs.Usage()
		return exitUsage
	}
	name := args[0]
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	var res any
	var human func()
	switch {
	case *keep > 0:
		p, err := client.PreviewVolumePrune(ctx, name, *keep)
		if err != nil {
			return fail(err)
		}
		if *confirm != "" {
			if err := client.PruneVolumeSnapshots(ctx, name, *keep, *confirm, p); err != nil {
				return fail(err)
			}
		}
		res, human = p, func() {
			verb := "would delete"
			if *confirm != "" {
				verb = "deleted"
			}
			_, _ = fmt.Fprintf(stdout, "%s %d snapshot(s) and %d replaced data folder(s)\n", verb, len(p.Snapshots), len(p.Replaced))
			for _, n := range append(append([]string{}, p.Snapshots...), p.Replaced...) {
				_, _ = fmt.Fprintln(stdout, "  "+n)
			}
		}
	case *rollback != "" && *confirm == "":
		p, err := client.PreviewVolumeRollback(ctx, name, *rollback)
		if err != nil {
			return fail(err)
		}
		res, human = p, func() {
			if len(p.UsedBy) > 0 {
				_, _ = fmt.Fprintf(stdout, "stop these first: %s\n", strings.Join(p.UsedBy, ", "))
			}
			if len(p.Destroys) > 0 {
				_, _ = fmt.Fprintf(stdout, "newer snapshots that will be destroyed: %s\n", strings.Join(p.Destroys, ", "))
			}
			again := "--confirm " + name
			if len(p.Destroys) > 0 {
				again += " --destroys " + strings.Join(p.Destroys, ",")
			}
			_, _ = fmt.Fprintf(stdout, "run again with %s to roll back\n", again)
		}
	case *rollback != "":
		if err := client.RollbackVolume(ctx, name, *rollback, *confirm, strings.FieldsFunc(*destroys, func(r rune) bool { return r == ',' || r == ' ' })); err != nil {
			return fail(err)
		}
		res, human = map[string]string{"status": "rolled back"}, func() { _, _ = fmt.Fprintln(stdout, "rolled back") }
	default:
		if *create {
			if _, err := client.CreateVolumeSnapshot(ctx, name); err != nil {
				return fail(err)
			}
		}
		list, err := client.ListVolumeSnapshots(ctx, name)
		if err != nil {
			return fail(err)
		}
		res, human = list, func() {
			if !list.Supported {
				_, _ = fmt.Fprintln(stdout, list.Reason)
				return
			}
			for _, s := range list.Snapshots {
				_, _ = fmt.Fprintf(stdout, "%s  %s\n", s.Name, s.At.Format(time.RFC3339))
			}
		}
	}
	if err := renderResult(stdout, of.Format, of.Query, res, human); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
