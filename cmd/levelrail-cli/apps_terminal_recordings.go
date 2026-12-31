package main

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/glincker/levelrail/internal/apiclient"
)

var recordedEscape = regexp.MustCompile("\x1b(?:\\][^\x07\x1b]*(?:\x07|\x1b\\\\)?|\\[[0-?]*[ -/]*[@-~]|[PX^_][^\x1b]*(?:\x1b\\\\)?|[ -/]*[0-~])")

// recordedText keeps a recording from driving the reader's terminal: escape sequences and controls go.
func recordedText(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r == '\r':
			return -1
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			return '?'
		}
		return r
	}, recordedEscape.ReplaceAllString(s, ""))
}

// runAppsTerminalRecordings implements "apps terminal-recordings <list|show|list-all|delete>".
func runAppsTerminalRecordings(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	usage := fmt.Sprintf("Usage:\n  %[1]s apps terminal-recordings list <name> [flags]\n  %[1]s apps terminal-recordings show <name> <id> [flags]\n  %[1]s apps terminal-recordings list-all [flags]\n  %[1]s apps terminal-recordings delete <id> [flags]\n\nRecorded terminal sessions. Replay needs app admin; list-all and delete need server admin.\nTyped input the shell echoes is part of the output, and hiding secrets is best effort. Commands run with apps exec without a terminal are not recorded.\n", prog)
	if len(args) == 0 || (args[0] != "list" && args[0] != "show" && args[0] != "list-all" && args[0] != "delete") {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	verb := args[0]
	label := "apps terminal-recordings " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	want, wantLabel := 1, "an app name"
	switch verb {
	case "show":
		want, wantLabel = 2, "an app name and a recording id"
	case "list-all":
		want, wantLabel = 0, "no arguments"
	case "delete":
		want, wantLabel = 1, "a recording id"
	}
	setUsage(fs, stderr, usage+"\nFlags:\n")

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest := fs.Args()
	if len(rest) != want {
		_, _ = fmt.Fprintf(stderr, "%s: %s requires %s\n\n", prog, label, wantLabel)
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	switch verb {
	case "delete":
		if err := client.DeleteTerminalRecording(ctx, rest[0]); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("delete terminal recording %q: %w", rest[0], err))
		}
		return writeResult(stdout, stderr, of, map[string]string{"deleted": rest[0]}, func() {
			_, _ = fmt.Fprintf(stdout, "deleted terminal recording %s\n", safeTerminalText(rest[0]))
		})
	case "show":
		replay, err := fetchTerminalReplay(ctx, client, rest[0], rest[1])
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("show terminal recording %q of app %q: %w", rest[1], rest[0], err))
		}
		return writeResult(stdout, stderr, of, replay, func() {
			if replay.Damaged {
				_, _ = fmt.Fprintf(stderr, "%s: this recording is damaged, parts are missing\n", prog)
			}
			var all strings.Builder
			for _, c := range replay.Chunks {
				all.WriteString(c.Data)
			}
			_, _ = fmt.Fprint(stdout, recordedText(all.String()))
		})
	default:
		var res apiclient.TerminalRecordingsResource
		var err error
		if verb == "list-all" {
			res, err = client.ListTerminalRecordings(ctx)
		} else {
			res, err = client.ListAppTerminalRecordings(ctx, rest[0])
		}
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list terminal recordings: %w", err))
		}
		return writeResult(stdout, stderr, of, res, func() {
			if len(res.Recordings) == 0 {
				_, _ = fmt.Fprintln(stdout, "no terminal recordings")
				return
			}
			for _, r := range res.Recordings {
				command := ""
				if r.Command != "" {
					command = "  " + safeTerminalText(r.Command)
				}
				_, _ = fmt.Fprintf(stdout, "%s  %s  %s  %s  %s  %d bytes%s\n", r.ID, r.StartedAt.Format(time.RFC3339),
					safeTerminalText(r.App), safeTerminalText(r.Actor), r.State, r.Bytes, command)
			}
		})
	}
}

// fetchTerminalReplay joins every page of a replay.
func fetchTerminalReplay(ctx context.Context, client *apiclient.Client, app, id string) (apiclient.TerminalRecordingReplayResource, error) {
	out, err := client.GetTerminalRecording(ctx, app, id, -1)
	for err == nil && out.NextAfter != nil {
		var next apiclient.TerminalRecordingReplayResource
		next, err = client.GetTerminalRecording(ctx, app, id, *out.NextAfter)
		out.Chunks = append(out.Chunks, next.Chunks...)
		out.Damaged = out.Damaged || next.Damaged
		out.NextAfter = next.NextAfter
	}
	return out, err
}
