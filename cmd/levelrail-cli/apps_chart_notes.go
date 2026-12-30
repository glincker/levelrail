package main

import (
	"context"
	"fmt"
	"io"
	"time"
)

// runAppsChartNotes implements "apps chart-notes <list|add|delete>".
func runAppsChartNotes(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: ea5c11380c3a
	usage := fmt.Sprintf("Usage:\n  %[1]s apps chart-notes list <name> [flags]\n  %[1]s apps chart-notes add <name> <text> [--at RFC3339] [flags]\n  %[1]s apps chart-notes delete <name> <note-id> [flags]\n\nNotes drawn on every chart of an app, for example \"sale started\".\n", prog)
	if len(args) == 0 || (args[0] != "list" && args[0] != "add" && args[0] != "delete") {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	verb := args[0]
	label := "apps chart-notes " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	atFlag := ""
	want, wantLabel := 1, "an app name"
	switch verb {
	case "add":
		fs.StringVar(&atFlag, "at", "", "time the note marks, RFC 3339 (default now)")
		want, wantLabel = 2, "an app name and the note text"
	case "delete":
		want, wantLabel = 2, "an app name and a note id"
	}
	setUsage(fs, stderr, usage+"\nFlags:\n")

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, label, wantLabel, want)
	if !ok {
		return exitUsage
	}
	name := rest[0]
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	switch verb {
	case "add":
		var at *time.Time
		if atFlag != "" {
			t, err := time.Parse(time.RFC3339, atFlag)
			if err != nil {
				_, _ = fmt.Fprintf(stderr, "%s: --at must be RFC 3339, for example 2026-01-02T15:04:05Z\n", label)
				return exitUsage
			}
			at = &t
		}
		note, err := client.CreateChartNote(ctx, name, rest[1], at)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("add chart note to app %q: %w", name, err))
		}
		return writeResult(stdout, stderr, of, note, func() {
			_, _ = fmt.Fprintf(stdout, "added chart note %s at %s\n", note.ID, note.At.Format(time.RFC3339))
		})
	case "delete":
		if err := client.DeleteChartNote(ctx, name, rest[1]); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("delete chart note %q of app %q: %w", rest[1], name, err))
		}
		return writeResult(stdout, stderr, of, map[string]string{"deleted": rest[1]}, func() {
			_, _ = fmt.Fprintf(stdout, "deleted chart note %s\n", rest[1])
		})
	default:
		res, err := client.ListChartNotes(ctx, name)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list chart notes of app %q: %w", name, err))
		}
		return writeResult(stdout, stderr, of, res, func() {
			if len(res.Notes) == 0 {
				_, _ = fmt.Fprintf(stdout, "app %q has no chart notes\n", name)
				return
			}
			for _, n := range res.Notes {
				_, _ = fmt.Fprintf(stdout, "%s  %s  %s  %s\n", n.ID, n.At.Format(time.RFC3339), safeTerminalText(n.Author), safeTerminalText(n.Text))
			}
		})
	}
}
